package config

import (
	"crypto/rand"
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/providers"
	"sotto/internal/providers/baidu"
	"sotto/internal/providers/openai"
	"sotto/internal/providers/tencent"
	"sotto/internal/providers/volcengine"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
	"sotto/internal/usermessage"
)

const (
	OCROpenAI     = openai.OCRID
	OCRBaidu      = baidu.OCRID
	OCRTencent    = tencent.OCRID
	OCRVolcengine = volcengine.OCRID
)

type OCRSettings struct {
	// Engine identifies a built-in engine or a configured service.
	Engine   string       `json:"engine"`
	Services []OCRService `json:"services,omitempty"`
}

// OCR services have their own identities and credentials, even when a
// translation service uses the same cloud recognition.
type OCRService struct {
	ID                string            `json:"id"`
	Provider          string            `json:"provider"`
	Name              string            `json:"name,omitempty"`
	Prompt            OCRPromptSettings `json:"prompt,omitzero"`
	OCRServiceOptions `json:"options,omitempty"`
}

// Keep provider options separate from prompt overrides, as in Service.
type OCRServiceOptions struct {
	Plugin  plugin.Binding `json:"plugin,omitzero"`
	BaseURL string         `json:"baseURL,omitempty"`
	Model   string         `json:"model,omitempty"`
}

type OCRPromptSettings struct {
	Recognize string `json:"recognize,omitempty"`
}

func (s *OCRService) UnmarshalJSON(data []byte) error {
	var identity serviceIdentity
	if err := jsonv2.Unmarshal(data, &identity); err != nil {
		return err
	}
	item := OCRService{ID: identity.ID, Provider: identity.Provider, Name: identity.Name}
	if identity.Provider == plugin.Provider || item.Supported() {
		type document OCRService
		if err := jsonv2.Unmarshal(data, (*document)(&item)); err != nil {
			return err
		}
	}
	*s = item
	return nil
}

func NewOCRService(provider string) OCRService {
	s := OCRService{ID: "ocr-" + provider, Provider: provider}
	if d := s.definition(); d.Vision {
		s.ID = "ocr-" + d.InstancePrefix + rand.Text()
		s.BaseURL = d.DefaultBaseURL
	}
	return s
}

func (o OCRSettings) Find(id string) (OCRService, bool) {
	for _, s := range o.Services {
		if s.ID == id {
			return s, true
		}
	}
	return OCRService{}, false
}

const (
	OCRSecret = recognition.OCRSecret
	OCRAccess = recognition.OCRAccess
)

type OCRDefinition = recognition.Definition

var ocrDefinitions = func() []OCRDefinition {
	var defs []OCRDefinition
	for _, p := range providers.OCRProviders() {
		defs = append(defs, p.Definition)
	}
	return defs
}()

func OCRProviders() []OCRDefinition {
	defs := slices.Clone(ocrDefinitions)
	for i := range defs {
		defs[i].Credentials = slices.Clone(defs[i].Credentials)
	}
	return defs
}

func (s OCRService) Definition() OCRDefinition {
	d := s.definition()
	d.Credentials = slices.Clone(d.Credentials)
	return d
}

func (s OCRService) definition() OCRDefinition {
	if s.Provider == plugin.Provider {
		if p := s.Plugin.Package("ocr"); p != nil {
			return OCRDefinition{Provider: plugin.Provider, Name: p.Name, Summary: "插件 · " + p.Name + " " + p.Version, InstancePrefix: p.Prefix(), Credentials: PluginCredentials(p), ImageLimit: 12 << 20}
		}
		return OCRDefinition{Name: s.Plugin.Data().Name}
	}
	for _, d := range ocrDefinitions {
		if d.Provider == s.Provider {
			return d
		}
	}
	return OCRDefinition{}
}

func (s OCRService) Supported() bool {
	if s.Provider == plugin.Provider {
		id, ok := strings.CutPrefix(s.ID, "ocr-")
		return ok && s.Plugin.Valid(id) && s.Plugin.Package("ocr") != nil
	}
	d := s.definition()
	id, ok := strings.CutPrefix(s.ID, "ocr-")
	if !ok || d.Provider == "" {
		return false
	}
	if !d.Vision {
		return id == d.Provider
	}
	suffix, ok := strings.CutPrefix(id, d.InstancePrefix)
	return ok && len(suffix) >= 16 && len(suffix) <= 64 && strings.Trim(suffix, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (s OCRService) CredentialFields() CredentialFields {
	if !s.Supported() {
		return nil
	}
	d := s.Definition()
	fields := d.Credentials
	if d.LocalOptional != "" && s.LocalEndpoint() {
		for i := range fields {
			if fields[i].Name == d.LocalOptional {
				fields[i].Optional = true
			}
		}
	}
	return fields
}

func (s OCRService) CredentialName(field string) string { return service.CredentialName(s.ID, field) }

func (s OCRService) AccountStatus(get func(string) string) AccountStatus {
	if s.Validate() != nil {
		if s.Provider == plugin.Provider && !s.Supported() {
			return AccountPluginMissing
		}
		return AccountIncomplete
	}
	return credentialStatus(s.ID, s.CredentialFields(), get)
}

func (s OCRService) Complete(get func(string) string) bool {
	return s.AccountStatus(get) == AccountComplete
}

func (s OCRService) DisplayName() string {
	if name := strings.TrimSpace(s.Name); name != "" {
		return name
	}
	if name := s.definition().Name; name != "" {
		return name
	}
	return s.Provider
}

func (s OCRService) LocalEndpoint() bool { return openai.LocalEndpoint(s.BaseURL) }

// Explicit edits can reuse this account's credentials across option changes.
// Backup merges still compare the entire binding with SameEndpoint.
func (s OCRService) CanReuseCredentials(other OCRService) bool {
	if s.Provider == plugin.Provider && other.Provider == plugin.Provider {
		a, b := s.Plugin.Data(), other.Plugin.Data()
		a.Values, b.Values = "", ""
		return s.ID == other.ID && a == b
	}
	return s.SameEndpoint(other)
}

func (s OCRService) ServiceID() string { return s.ID }

func (s OCRService) Equal(other OCRService) bool { return s == other }

// The chat request appends its path after removing any trailing slashes.
func (s OCRService) SameEndpoint(other OCRService) bool {
	return s.Plugin == other.Plugin && s.Provider == other.Provider && strings.TrimRight(s.BaseURL, "/") == strings.TrimRight(other.BaseURL, "/")
}

func (s OCRService) Validate() error {
	if s.Provider == plugin.Provider {
		p := s.Plugin.Package("ocr")
		id, ok := strings.CutPrefix(s.ID, "ocr-")
		if p == nil || !ok || !s.Plugin.Valid(id) {
			return errPlugin
		}
		return p.Validate(s.Plugin.Data().Values)
	}
	if !s.Supported() {
		return usermessage.New("当前版本不支持此识别服务")
	}
	if err := s.validateStored(); err != nil {
		return err
	}
	return s.validateOptions()
}

// Backups can retain unsupported providers without allowing them to run.
func (s OCRService) validateOptions() error {
	if s.definition().Vision {
		if strings.TrimSpace(s.Model) == "" {
			return usermessage.New("请填写视觉模型")
		}
		if strings.TrimSpace(s.BaseURL) == "" {
			return usermessage.New("请填写文字识别服务地址")
		}
	}
	return nil
}

func (s OCRService) validateStored() error {
	invalid := usermessage.New("文字识别服务配置无效")
	id, ok := strings.CutPrefix(s.ID, "ocr-")
	if !ok || id == "" || strings.TrimSpace(id) != id || strings.TrimSpace(s.Provider) == "" {
		return invalid
	}
	if s.Provider == plugin.Provider {
		if !s.Plugin.Valid(id) {
			return invalid
		}
		return nil
	}
	if strings.HasPrefix(id, "plugin-") || !s.Plugin.IsZero() {
		return invalid
	}
	d := s.definition()
	switch {
	case d.Provider != "" && !s.Supported():
		return invalid
	case d.Provider != "" && !d.Vision:
		if s.Name != "" || s.OCRServiceOptions != (OCRServiceOptions{}) || s.Prompt != (OCRPromptSettings{}) {
			return invalid
		}
	case d.Vision:
		return openai.ValidateBaseURL(s.BaseURL)
	default:
		for _, def := range ocrDefinitions {
			if id == def.Provider || (def.InstancePrefix != "" && strings.HasPrefix(id, def.InstancePrefix)) {
				return invalid
			}
		}
	}
	return nil
}
