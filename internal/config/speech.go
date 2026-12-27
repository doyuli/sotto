package config

import (
	"crypto/rand"
	"maps"
	"slices"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/providers/openai"
	"sotto/internal/providers/youdao"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

const SystemSpeech = "system"

type SpeechSettings struct {
	Engine   string          `json:"engine"`
	Rate     float64         `json:"rate"`
	Fallback bool            `json:"fallback"`
	System   VoiceSettings   `json:"system,omitzero"`
	Services []SpeechService `json:"services,omitempty"`
}

type VoiceSettings struct {
	Voice     string            `json:"voice,omitempty"`
	Languages map[string]string `json:"languages,omitempty"`
}

func SpeechLanguage(lang string) string {
	primary, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-")
	if primary == "zh" {
		primary = "zh-HANS"
	}
	return primary
}

func (v VoiceSettings) For(lang string) string {
	if id := v.Languages[SpeechLanguage(lang)]; id != "" {
		return id
	}
	return v.Voice
}

type SpeechService struct {
	Provider string         `json:"provider,omitempty"`
	Region   string         `json:"region,omitempty"`
	Plugin   plugin.Binding `json:"plugin,omitzero"`
	ID       string         `json:"id"`
	Name     string         `json:"name,omitempty"`
	BaseURL  string         `json:"baseURL,omitempty"`
	Model    string         `json:"model,omitempty"`
	VoiceSettings
}

func NewSpeechService() SpeechService { return NewProviderSpeech(SpeechOpenAI) }

func NewProviderSpeech(provider string) SpeechService {
	s := SpeechService{ID: "tts-" + provider + "-" + rand.Text(), Provider: provider}
	switch provider {
	case SpeechSiliconFlow:
		s.Model = CosyVoice
		s.Voice = CosyVoice + ":anna"
	case SpeechVolcengine:
		s.Model = "seed-tts-2.0"
		s.Voice = "zh_female_vv_uranus_bigtts"
	}
	return s
}

func NewPluginSpeech(p *plugin.Package) SpeechService {
	return SpeechService{ID: "tts-" + p.Prefix() + rand.Text(), Provider: plugin.Provider, Plugin: p.Bind("")}
}

// Earlier speech accounts only stored the OpenAI instance prefix.
func (s SpeechService) Kind() string {
	if s.Provider == "" {
		return SpeechOpenAI
	}
	return s.Provider
}

func (s SpeechService) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	return s.ProviderName()
}

func (s SpeechService) CredentialFields() CredentialFields {
	switch s.Kind() {
	case plugin.Provider:
		if p := s.Plugin.Package("tts"); p != nil {
			return PluginCredentials(p)
		}
		return nil
	case SpeechYoudao:
		return (youdao.Provider{}).Definition().Credentials
	default:
		return CredentialFields{{Name: "key", Label: "API Key", Optional: s.Local()}}
	}
}

func (s SpeechService) CredentialName(field string) string {
	return service.CredentialName(s.ID, field)
}

func (s SpeechService) KeyName() string { return s.CredentialName("key") }

func (s SpeechService) PluginKeys() []string {
	if id, ok := strings.CutPrefix(s.ID, "tts-"); ok && s.Provider == plugin.Provider && s.Plugin.Valid(id) {
		return pluginKeys(s.ID, s.Plugin)
	}
	return nil
}

func (s SpeechService) Local() bool {
	return s.Kind() == SpeechOpenAI && openai.LocalEndpoint(s.BaseURL)
}

func (s SpeechService) SameEndpoint(other SpeechService) bool {
	return s.ID == other.ID && s.Kind() == other.Kind() && s.Region == other.Region && s.Plugin == other.Plugin && strings.TrimRight(s.BaseURL, "/") == strings.TrimRight(other.BaseURL, "/")
}

func (s SpeechService) Equal(other SpeechService) bool {
	return s.Name == other.Name && s.SameSynthesis(other)
}

// Renaming a service does not change the audio or interrupt a reading.
func (s SpeechService) SameSynthesis(other SpeechService) bool {
	return s.SameEndpoint(other) && s.Model == other.Model && s.Voice == other.Voice && maps.Equal(s.Languages, other.Languages)
}

func (s SpeechService) Validate() error {
	if err := s.validateStored(); err != nil {
		return err
	}
	if s.Provider == plugin.Provider {
		p := s.Plugin.Package("tts")
		if p == nil {
			return errPlugin
		}
		return p.Validate(s.Plugin.Data().Values)
	}
	return nil
}

// Keep detached plugin instances recoverable before the catalog has loaded.
func (s SpeechService) validateStored() error {
	invalid := usermessage.New("语音服务配置无效")
	if s.Provider == plugin.Provider {
		id, ok := strings.CutPrefix(s.ID, "tts-")
		if !ok || !s.Plugin.Valid(id) || s.BaseURL != "" || s.Region != "" || s.Model != "" {
			return invalid
		}
		return nil
	}
	kind := s.Kind()
	suffix, ok := strings.CutPrefix(s.ID, "tts-"+kind+"-")
	if !ok || len(suffix) < 16 || len(suffix) > 64 || strings.Trim(suffix, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || !s.Plugin.IsZero() {
		return invalid
	}
	if (kind != SpeechOpenAI && s.BaseURL != "") || (kind != SpeechAzure && s.Region != "") || (kind == SpeechAzure || kind == SpeechYoudao) && s.Model != "" {
		return invalid
	}
	switch kind {
	case SpeechAzure:
		if s.Region == "" || len(s.Region) > 63 || strings.Trim(s.Region, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
			return usermessage.New("请填写 Azure 语音资源区域，例如 eastasia")
		}
		return nil
	case SpeechYoudao:
		return nil
	case SpeechOpenAI:
		if strings.TrimSpace(s.BaseURL) == "" {
			return usermessage.New("请填写语音服务地址")
		}
		if err := openai.ValidateBaseURL(s.BaseURL); err != nil {
			return err
		}
	case SpeechSiliconFlow, SpeechVolcengine:
	default:
		return invalid
	}
	if strings.TrimSpace(s.Model) == "" {
		return usermessage.New("请填写语音模型或资源 ID")
	}
	if strings.TrimSpace(s.Voice) == "" {
		return usermessage.New("请填写默认音色")
	}
	return nil
}

func (s SpeechService) AccountStatus(get func(string) string) AccountStatus {
	if s.Provider == plugin.Provider && s.Plugin.Package("tts") == nil {
		return AccountPluginMissing
	}
	if s.Validate() != nil {
		return AccountIncomplete
	}
	return credentialStatus(s.ID, s.CredentialFields(), get)
}

func (c SpeechSettings) Find(id string) (SpeechService, bool) {
	for _, s := range c.Services {
		if s.ID == id {
			return s, true
		}
	}
	return SpeechService{}, false
}

func (c SpeechSettings) Clone() SpeechSettings {
	c.System.Languages = maps.Clone(c.System.Languages)
	c.Services = slices.Clone(c.Services)
	for i := range c.Services {
		c.Services[i].Languages = maps.Clone(c.Services[i].Languages)
	}
	return c
}

func (c SpeechSettings) validate() error {
	seen := make(map[string]bool)
	for _, s := range c.Services {
		if err := s.validateStored(); err != nil {
			return err
		}
		if seen[s.ID] {
			return usermessage.New("设置包含重复的语音服务")
		}
		seen[s.ID] = true
	}
	return nil
}

func (c *SpeechSettings) normalize() {
	if _, ok := c.Find(c.Engine); !ok {
		c.Engine = SystemSpeech
	}
	if c.Rate < 0.5 || c.Rate > 2 {
		c.Rate = 1
	}
}
