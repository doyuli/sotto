// Package plugin owns local JavaScript packages and their execution boundary.
package plugin

import (
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unique"

	"sotto/internal/plugin/spec"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

const Provider = "plugin"
const prefixLength = len("plugin-") + 32 + 1

type Source = spec.Source

const (
	SourceSotto = spec.SourceSotto
	SourceBob   = spec.SourceBob
)

type Manifest = spec.Manifest
type Field = spec.Field
type Choice = spec.Choice

// Most launches never inspect a plugin manifest or account.
func lazyRegexp(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

var identifier = lazyRegexp(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var fieldName = lazyRegexp(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)
var sensitive = lazyRegexp(`(?i)(api[ _-]?keys?|access[ _-]?key|secret|password|token\b|authorization|cookie|密钥|密码|令牌|^key$)`)
var versionPattern = lazyRegexp(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:[-+].*)?$`)

func version(v string) ([]int, bool) {
	parts := versionPattern().FindStringSubmatch(v)
	if parts == nil {
		return nil, false
	}
	var numbers []int
	for _, p := range parts[1:] {
		n, e := strconv.Atoi(p)
		if e != nil {
			return nil, false
		}
		numbers = append(numbers, n)
	}
	return numbers, true
}

func validateManifest(m Manifest, app string) error {
	if m.APIVersion != 1 {
		return usermessage.New("不支持此插件的 API 版本，请升级 Sotto")
	}
	if m.MinSottoVersion != "" {
		min, ok := version(m.MinSottoVersion)
		if !ok {
			return usermessage.New("插件的最低版本格式无效")
		}
		if current, known := version(app); known && slices.Compare(current, min) < 0 {
			return usermessage.New("请升级 Sotto 后再安装此插件")
		}
	}
	if !identifier().MatchString(m.ID) || strings.TrimSpace(m.Name) == "" || len(m.Name) > 160 || !identifier().MatchString(m.Version) || len(m.Settings) > 64 || len(m.Permissions.Network) > maxOrigins {
		return usermessage.New("插件信息不完整或标识无效")
	}
	if len(m.Capabilities) == 0 || len(m.Capabilities) > 3 {
		return usermessage.New("插件未声明有效的能力")
	}
	if limit := m.Limits.TTS.MaxChars; limit != nil {
		if !m.Has("tts") {
			return usermessage.New("仅语音合成插件可设置 limits.tts.maxChars")
		}
		if *limit < 1 || *limit > synthesis.MaxChars {
			return usermessage.New(fmt.Sprintf("limits.tts.maxChars 须为 1 至 %d 的整数", synthesis.MaxChars))
		}
	}
	for i, c := range m.Capabilities {
		if (c != "translate" && c != "ocr" && c != "tts") || slices.Contains(m.Capabilities[:i], c) {
			return usermessage.New("仅支持翻译、文字识别和语音合成插件")
		}
	}
	for _, origin := range m.Permissions.Network {
		if _, err := singleOrigin(origin); err != nil || strings.Contains(origin, "*") {
			return usermessage.New("插件网络地址无效")
		}
	}
	invalid := usermessage.New("插件配置项无效，请检查类型、默认值和选项")
	for k, f := range m.Settings {
		if !fieldName().MatchString(k) || f.Label == "" || k == "constructor" || k == "prototype" {
			return invalid
		}
		if f.Type == "boolean" {
			if f.Default == nil {
				f.Default = false
			}
			if _, ok := f.Default.(bool); !ok {
				return invalid
			}
		} else {
			if f.Default == nil {
				f.Default = ""
			}
			value, ok := f.Default.(string)
			if !ok {
				return invalid
			}
			switch f.Type {
			case "text", "multiline":
				if sensitive().MatchString(k) || sensitive().MatchString(f.Label) {
					f.Type = "secret"
					f.Default = ""
				}
			case "secret":
				if value != "" {
					return usermessage.New("密钥不能设置默认值")
				}
			case "select":
				if len(f.Options) == 0 || len(f.Options) > 200 {
					return invalid
				}
				if value == "" {
					f.Default = f.Options[0].Value
				}
				if !f.Accepts(f.Default.(string)) {
					return invalid
				}
			default:
				return invalid
			}
		}
		m.Settings[k] = f
	}
	return nil
}

// Binding costs one pointer on built-in services. Intern the immutable
// snapshot so equality survives independent loads of the same account.
type Binding struct {
	data unique.Handle[bindingRecord]
}

type bindingRecord struct {
	BindingData
	prefix string
	valid  bool
}

// Metadata pins an account to an exact archive and keeps it identifiable
// after a restore, even when the package is absent on this device.
type Metadata struct {
	ID      string `json:"id"`
	Source  Source `json:"source"`
	Digest  string `json:"digest"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

func (m Metadata) Prefix() string { return spec.Prefix(m.Source, m.ID) }
func (m Metadata) validIdentity() bool {
	return m.Source.Valid() && identifier().MatchString(m.ID) && validDigest(m.Digest)
}

// The host must know the limit before it starts the first script invocation.
func (p *Package) SpeechLimit() int {
	if limit := p.Limits.TTS.MaxChars; limit != nil {
		return *limit
	}
	return synthesis.MaxChars
}

func (p *Package) Metadata() Metadata {
	return Metadata{ID: p.ID, Source: p.Source, Digest: p.Digest, Name: p.Name, Version: p.Version}
}

// BindingData is the portable account. Only the names of secret fields
// survive a restore without the package, never the credentials themselves.
type BindingData struct {
	Metadata
	Secrets string `json:"-"`
	Values  Values `json:"values,omitempty"`
}

type Values string

func (v Values) Map() map[string]string {
	out := map[string]string{}
	if v != "" {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

func (v Values) MarshalJSON() ([]byte, error) { return json.Marshal(v.Map()) }
func (v *Values) UnmarshalJSON(data []byte) error {
	var values map[string]string
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	*v = Encode(values)
	return nil
}

func Encode(values map[string]string) Values {
	if len(values) == 0 {
		return ""
	}
	b, _ := json.Marshal(values)
	return Values(b)
}

func newBinding(d BindingData) Binding {
	if d == (BindingData{}) {
		return Binding{}
	}
	return Binding{unique.Make(bindingRecord{d, d.Prefix(), d.valid()})}
}

func (b Binding) IsZero() bool { return b == (Binding{}) }

func (b Binding) record() bindingRecord {
	if b.IsZero() {
		return bindingRecord{}
	}
	return b.data.Value()
}

func (b Binding) Data() BindingData { return b.record().BindingData }
func (b Binding) Prefix() string    { return b.record().prefix }

func (b Binding) WithValues(values Values) Binding {
	d := b.Data()
	d.Values = values
	return newBinding(d)
}

// Keep the interned snapshot comparable while preserving field boundaries on disk.
type bindingJSON struct {
	Metadata
	Secrets []string `json:"secrets,omitempty"`
	Values  Values   `json:"values,omitempty"`
}

func (b Binding) MarshalJSON() ([]byte, error) {
	d := b.Data()
	return jsonv2.Marshal(bindingJSON{Metadata: d.Metadata, Secrets: strings.Fields(d.Secrets), Values: d.Values})
}

func (b *Binding) UnmarshalJSON(data []byte) error {
	var d bindingJSON
	if err := jsonv2.Unmarshal(data, &d); err != nil {
		return err
	}
	for _, name := range d.Secrets {
		if !fieldName().MatchString(name) {
			return usermessage.New("插件凭证字段名无效")
		}
	}
	*b = newBinding(BindingData{Metadata: d.Metadata, Secrets: strings.Join(d.Secrets, " "), Values: d.Values})
	return nil
}

func (b Binding) Valid(id string) bool {
	r := b.record()
	suffix, ok := strings.CutPrefix(id, r.prefix)
	return r.valid && ok && len(suffix) == 26 && strings.Trim(suffix, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (b BindingData) valid() bool {
	if !b.validIdentity() {
		return false
	}
	fields := strings.Fields(b.Secrets)
	if len(fields) > 64 || len(b.Values) > 256<<10 {
		return false
	}
	for i, k := range fields {
		if !fieldName().MatchString(k) || slices.Contains(fields[:i], k) {
			return false
		}
	}
	for k := range b.Values.Map() {
		if !fieldName().MatchString(k) || slices.Contains(fields, k) {
			return false
		}
	}
	return true
}

func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// The manifest is immutable. Checking an account against its package is
// frequent during rendering, so compute its credential schema only once.
func (p *Package) secretNames() string {
	p.secretOnce.Do(func() {
		var names []string
		for _, k := range p.Fields() {
			if p.Settings[k].Type == "secret" {
				names = append(names, k)
			}
		}
		p.secrets = strings.Join(names, " ")
	})
	return p.secrets
}

func (p *Package) SecretFields() []string { return strings.Fields(p.secretNames()) }

func (p *Package) Bind(old Values) Binding {
	values := old.Map()
	for k, v := range values {
		if !p.Settings[k].Accepts(v) {
			delete(values, k)
		}
	}
	return newBinding(BindingData{Metadata: p.Metadata(), Secrets: p.secretNames(), Values: Encode(values)})
}

func (b Binding) Package(capability string) *Package {
	if i := b.installation(capability); i != nil {
		return i.pkg
	}
	return nil
}

func (b Binding) installation(capability string) *catalogEntry {
	r := b.record()
	if !r.valid {
		return nil
	}
	i := lookup(r.prefix)
	if i == nil || i.pkg.Digest != r.Digest || !i.pkg.Has(capability) || i.pkg.secretNames() != r.Secrets {
		return nil
	}
	return i
}

func (p *Package) Validate(values Values) error {
	return p.validateValues(values.Map())
}

func (p *Package) validateValues(v map[string]string) error {
	for k, x := range v {
		if !p.Settings[k].Accepts(x) {
			return usermessage.New("插件配置已更改，请重新配置")
		}
	}
	for k, f := range p.Settings {
		if f.Required && f.Type != "secret" && strings.TrimSpace(f.Value(v, k)) == "" {
			return usermessage.New("请填写" + f.Label)
		}
	}
	return nil
}
