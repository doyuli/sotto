package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"

	"sotto/internal/plugin/bob"
	"sotto/internal/usermessage"
)

const maxArchive = 8 << 20

// Installation binds a local archive to the permissions granted on this device.
// Portable accounts carry only Metadata and their own settings.
type Installation struct {
	Metadata
	Network string `json:"-"`
}

// Installation stays comparable so a stale OCR selection can detect permission changes.
type installationJSON struct {
	Metadata
	Network []string `json:"network,omitempty"`
}

func (inst Installation) MarshalJSON() ([]byte, error) {
	origins, err := Origins(inst.Network)
	if err != nil {
		return nil, err
	}
	return json.Marshal(installationJSON{Metadata: inst.Metadata, Network: origins})
}

func (inst *Installation) UnmarshalJSON(data []byte) error {
	var d installationJSON
	// Never silently ignore a restriction on a local installation.
	if err := json.Unmarshal(data, &d, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if !d.validIdentity() {
		return usermessage.New("插件标识或权限无效")
	}
	for i, raw := range d.Network {
		origin, err := singleOrigin(raw)
		if err != nil {
			return err
		}
		d.Network[i] = origin
	}
	network, err := formatOrigins(d.Network)
	if err != nil {
		return err
	}
	*inst = Installation{Metadata: d.Metadata, Network: network}
	return nil
}

type Package struct {
	Manifest
	Digest     string
	archive    []byte
	reload     func() (*Package, error)
	files      map[string]*zip.File
	once       sync.Once
	module     *moejs.Module
	bobProgram *bob.Program
	compileErr error
	secretOnce sync.Once
	secrets    string
}

func Read(filename, app string) (*Package, error) {
	var source Source
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".sottoplugin":
		source = SourceSotto
	case bob.Extension:
		source = SourceBob
	default:
		return nil, usermessage.New("请选择 .sottoplugin 或 .bobplugin 文件")
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, usermessage.Explain(err, "无法打开插件文件")
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxArchive {
		return nil, usermessage.New("请选择不超过 8 MB 的插件文件")
	}
	p, err := readArchive(f, stat.Size(), source, app)
	if err != nil {
		return nil, err
	}
	if err = p.compile(); err != nil {
		return nil, err
	}
	return p, nil
}

// Compile and store only a bounded snapshot, never a mutable file.
func readArchive(f *os.File, size int64, source Source, app string) (*Package, error) {
	// The extra byte detects a file that grew since Stat. A stable file
	// ends exactly one byte short of filling the buffer.
	raw := make([]byte, size+1)
	n, err := io.ReadFull(f, raw)
	if int64(n) != size || err != io.ErrUnexpectedEOF {
		return nil, usermessage.New("无法读取插件包")
	}
	return parse(raw[:n], source, app)
}

func parse(raw []byte, source Source, app string) (*Package, error) {
	p, err := parseManifest(bytes.NewReader(raw), int64(len(raw)), source, app)
	if err != nil {
		return nil, err
	}
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	p.archive = raw
	return p, nil
}

func parseManifest(r io.ReaderAt, size int64, source Source, app string) (*Package, error) {
	invalid := usermessage.New("插件包损坏、文件路径无效或超过大小限制")
	z, err := zip.NewReader(r, size)
	if err != nil || len(z.File) > 256 || size > maxArchive {
		return nil, invalid
	}
	if !source.Valid() {
		return nil, usermessage.New("不支持此插件来源")
	}
	p := &Package{Manifest: Manifest{Source: source}, files: map[string]*zip.File{}}
	seen := map[string]bool{}
	total := uint64(0)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if !safePath(name) || seen[key] || (!f.Mode().IsRegular() && !f.Mode().IsDir()) || f.UncompressedSize64 > 4<<20 {
			return nil, invalid
		}
		seen[key] = true
		total += f.UncompressedSize64
		if total > 16<<20 || strings.HasSuffix(key, ".js") && f.UncompressedSize64 > 2<<20 {
			return nil, invalid
		}
		if f.Mode().IsRegular() {
			p.files[name] = f
		}
	}
	meta, entry := "manifest.json", "index.js"
	if source == SourceBob {
		meta, entry = bob.Metadata, bob.Entry
	}
	if p.files[entry] == nil || p.files[meta] == nil || p.files[meta].UncompressedSize64 > 128<<10 {
		return nil, usermessage.New("插件根目录缺少 " + meta + " 或 " + entry + "，或描述文件过大")
	}
	data, err := p.read(meta)
	if err != nil {
		return nil, err
	}
	if source == SourceBob {
		p.Manifest, err = bob.Convert(data)
	} else {
		err = json.Unmarshal(data, &p.Manifest, json.RejectUnknownMembers(true))
		if field, ok := errors.AsType[*json.SemanticError](err); ok && field.Err == json.ErrUnknownName {
			return nil, usermessage.New(fmt.Sprintf("manifest.json 中的字段 %.64q 无法识别，请检查拼写和大小写", field.JSONPointer.LastToken()))
		}
	}
	if err != nil {
		return nil, usermessage.New(usermessage.Explicit(err, "无法解析插件信息，请检查 "+meta))
	}
	if err = validateManifest(p.Manifest, app); err != nil {
		return nil, err
	}
	return p, nil
}

func safePath(name string) bool {
	if name == "." || !fs.ValidPath(name) || len(name) > 512 || strings.ContainsAny(name, "\\:\x00<>|\"?*") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, ". ") != part {
			return false
		}
		base, _, _ := strings.Cut(strings.ToUpper(part), ".")
		switch base {
		case "NUL", "CON", "PRN", "AUX":
			return false
		}
		if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
			return false
		}
	}
	return true
}

func (p *Package) read(name string) ([]byte, error) {
	invalid := usermessage.New("插件文件缺失或损坏")
	f := p.files[name]
	if f == nil {
		return nil, invalid
	}
	r, err := f.Open()
	if err != nil {
		return nil, invalid
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
	if err != nil || uint64(len(data)) != f.UncompressedSize64 || !utf8.Valid(data) {
		return nil, invalid
	}
	return data, nil
}

func resolve(ref, spec string) (string, error) {
	name := path.Join(path.Dir(ref), spec)
	if !(strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")) || !safePath(name) {
		return "", usermessage.New("仅支持插件包内的相对路径")
	}
	return name, nil
}

func (p *Package) compile() error {
	p.once.Do(func() {
		p.compileErr = usermessage.New("插件脚本编译失败")
		defer func() { _ = recover() }()
		source, err := p.source()
		if err != nil {
			p.compileErr = err
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := p.link(ctx, source); err != nil {
			p.compileErr = usermessage.New("插件编译失败，请检查入口、导出函数和模块路径")
			return
		}
		p.compileErr = nil
	})
	return p.compileErr
}

func (p *Package) source() (*Package, error) {
	if p.reload != nil {
		return p.reload()
	}
	return p, nil
}

func (p *Package) link(ctx context.Context, source *Package) error {
	if p.Source == SourceBob {
		var err error
		p.bobProgram, err = bob.Compile(ctx, p.Manifest, maps.Keys(source.files), source.read)
		return err
	}
	opts := moejs.CompileOptions{Context: ctx}
	modules := map[string]*moejs.Module{}
	load := func(name string) (*moejs.Module, error) {
		if m := modules[name]; m != nil {
			return m, nil
		}
		if !strings.HasSuffix(name, ".js") {
			return nil, usermessage.New("仅支持 JS 模块")
		}
		data, err := source.read(name)
		if err != nil {
			return nil, err
		}
		m, err := moejs.CompileWith(name, string(data), opts)
		modules[name] = m
		return m, err
	}
	entry, err := load("index.js")
	if err != nil {
		return err
	}
	p.module, err = moejs.Link(entry, func(ref moejs.Referrer, spec string) (*moejs.Module, error) {
		name, err := resolve(ref.Name(), spec)
		if err != nil {
			return nil, err
		}
		return load(name)
	})
	if err != nil {
		return err
	}
	for _, cap := range p.Capabilities.Names() {
		if !slices.Contains(p.module.Exports(), cap) {
			return moejs.ErrHookNotFound
		}
	}
	return nil
}

// Store the exact verified archive. The atomic settings write selects its
// digest, so a failed update cannot replace the previous installation.
func (p *Package) Store(dir string) error {
	source, err := p.source()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create plugin directory: %w", err)
	}
	f, err := os.CreateTemp(dir, ".install-*")
	if err != nil {
		return fmt.Errorf("stage plugin: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(source.archive)
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("write plugin: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("close plugin: %w", closeErr)
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, archiveName(p.Digest, p.Source))); err != nil {
		return fmt.Errorf("install plugin: %w", err)
	}
	return nil
}

func archiveName(digest string, source Source) string {
	if source == SourceBob {
		return digest + bob.Extension
	}
	return digest + ".sottoplugin"
}

func (inst Installation) Remove(dir string) error {
	if !inst.validIdentity() {
		return nil
	}
	err := os.Remove(filepath.Join(dir, archiveName(inst.Digest, inst.Source)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// At startup retain just the manifest. The first invocation reopens and
// verifies the snapshot under the package's compile-once guard.
func (inst Installation) Load(dir, app string) (*Package, error) {
	return inst.load(dir, app, true)
}

func (inst Installation) load(dir, app string, metadataOnly bool) (*Package, error) {
	invalid := usermessage.New("插件缺失或内容已更改，请重新导入")
	if !inst.validIdentity() {
		return nil, invalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, invalid
	}
	defer root.Close()
	info, err := root.Lstat(archiveName(inst.Digest, inst.Source))
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxArchive {
		return nil, invalid
	}
	f, err := root.Open(archiveName(inst.Digest, inst.Source))
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	if metadataOnly {
		hash := sha256.New()
		n, err := io.Copy(hash, io.LimitReader(f, maxArchive+1))
		if err != nil || n != info.Size() || fmt.Sprintf("%x", hash.Sum(nil)) != inst.Digest {
			return nil, invalid
		}
		p, err := parseManifest(f, n, inst.Source, app)
		if err != nil {
			return nil, err
		}
		if p.ID != inst.ID || p.Source != inst.Source {
			return nil, invalid
		}
		p.Digest = inst.Digest
		p.files = nil
		p.reload = func() (*Package, error) { return inst.load(dir, app, false) }
		return p, nil
	}
	p, err := readArchive(f, info.Size(), inst.Source, app)
	if err != nil {
		return nil, err
	}
	if p.Digest != inst.Digest || p.ID != inst.ID || p.Source != inst.Source {
		return nil, invalid
	}
	return p, nil
}
