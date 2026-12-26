// Package plugin owns local JavaScript packages and their execution boundary.
package plugin

import (
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sotto/internal/plugin/spec"
	"sotto/internal/usermessage"
)

const Provider = "plugin"
const prefixLength = len("plugin-") + 32 + 1

type Manifest = spec.Manifest
type Field = spec.Field
type Choice = spec.Choice

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var fieldName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)
var sensitive = regexp.MustCompile(`(?i)(api[ _-]?keys?|access[ _-]?key|secret|password|token\b|authorization|cookie|密钥|密码|令牌|^key$)`)
var versionPattern = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:[-+].*)?$`)

func version(v string) ([]int, bool) {
	parts := versionPattern.FindStringSubmatch(v)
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
	if !identifier.MatchString(m.ID) || strings.TrimSpace(m.Name) == "" || len(m.Name) > 160 || !identifier.MatchString(m.Version) || len(m.Settings) > 64 || len(m.Permissions.Network) > 32 {
		return usermessage.New("插件信息不完整或标识无效")
	}
	if len(m.Capabilities) == 0 || len(m.Capabilities) > 2 {
		return usermessage.New("插件未声明有效的能力")
	}
	for i, c := range m.Capabilities {
		if (c != "translate" && c != "ocr") || slices.Contains(m.Capabilities[:i], c) {
			return usermessage.New("仅支持翻译和文字识别插件")
		}
	}
	for _, origin := range m.Permissions.Network {
		if list, err := Origins(origin); err != nil || len(list) != 1 || strings.ContainsAny(origin, ",， \r\n\t") {
			return usermessage.New("插件网络地址无效")
		}
	}
	invalid := usermessage.New("插件配置项无效，请检查类型、默认值和选项")
	for k, f := range m.Settings {
		if !fieldName.MatchString(k) || f.Label == "" || k == "constructor" || k == "prototype" {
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
				if sensitive.MatchString(k) || sensitive.MatchString(f.Label) {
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

// Binding remains comparable across service snapshots. Only non-secret values
// are serialized. Secret field names survive a restore without the package.
type Binding struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Secrets string `json:"secrets,omitempty"`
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

func Prefix(source, id string) string { return spec.Prefix(source, id) }
func (b Binding) Prefix() string      { return Prefix(b.Source, b.ID) }
func (b Binding) Valid(id string) bool {
	suffix, ok := strings.CutPrefix(id, b.Prefix())
	if !ok || len(suffix) != 26 || strings.Trim(suffix, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || !identifier.MatchString(b.ID) || (b.Source != "Bob" && b.Source != "Sotto") || !validDigest(b.Digest) {
		return false
	}
	fields := strings.Fields(b.Secrets)
	if len(fields) > 64 || len(b.Values) > 256<<10 {
		return false
	}
	for i, k := range fields {
		if !fieldName.MatchString(k) || slices.Contains(fields[:i], k) {
			return false
		}
	}
	for k := range b.Values.Map() {
		if !fieldName.MatchString(k) || slices.Contains(fields, k) {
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
	return Binding{ID: p.ID, Source: p.Source(), Name: p.Name, Version: p.Version, Digest: p.Digest, Secrets: p.secretNames(), Values: Encode(values)}
}

func (b Binding) Package(capability string) *Package {
	if i := b.installation(capability); i != nil {
		return i.pkg
	}
	return nil
}

func (b Binding) installation(capability string) *installation {
	if b.ID == "" {
		return nil
	}
	i := lookup(b.Prefix())
	if i == nil || i.pkg.Digest != b.Digest || !i.pkg.Has(capability) || i.pkg.secretNames() != b.Secrets {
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
