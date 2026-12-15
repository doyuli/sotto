package config

import (
	jsonv2 "encoding/json/v2"
	"net"
	"net/url"
	"strings"

	"sotto/internal/usermessage"
)

const (
	OCROpenAI     = compatibleProvider
	OCRBaidu      = "baidu"
	OCRTencent    = "tencent"
	OCRVolcengine = "volcengine"
)

type OCRSettings struct {
	Engine   string       `json:"engine"`
	Services []OCRService `json:"services,omitempty"`
}

// OCR services have their own identities and credentials, even when a
// translation service uses the same cloud provider.
type OCRService struct {
	ID                string            `json:"id"`
	Provider          string            `json:"provider"`
	Name              string            `json:"name,omitempty"`
	Prompt            OCRPromptSettings `json:"prompt,omitzero"`
	OCRServiceOptions `json:"options,omitempty"`
}

// Keep provider options separate from prompt overrides, as in Service.
type OCRServiceOptions struct {
	BaseURL string `json:"baseURL,omitempty"`
	Model   string `json:"model,omitempty"`
}

type OCRPromptSettings struct {
	Recognize string `json:"recognize,omitempty"`
}

// Future providers may use different option and prompt types. Keep their
// identity visible without copying opaque fields into settings-only backups.
func (s *OCRService) UnmarshalJSON(data []byte) error {
	var identity struct {
		ID       string `json:"id"`
		Provider string `json:"provider"`
		Name     string `json:"name"`
	}
	if err := jsonv2.Unmarshal(data, &identity); err != nil {
		return err
	}
	item := OCRService{ID: identity.ID, Provider: identity.Provider, Name: identity.Name}
	if item.Supported() {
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
	if provider == OCROpenAI {
		s.ID = "ocr-" + NewOpenAICompatibleID()
		s.BaseURL = defaultService("openai").BaseURL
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

var ocrProviders = map[string]string{
	OCROpenAI:     "OpenAI 兼容视觉模型",
	OCRBaidu:      "百度 OCR",
	OCRTencent:    "腾讯云 OCR",
	OCRVolcengine: "火山引擎 OCR",
}

func (s OCRService) Supported() bool {
	_, ok := ocrProviders[s.Provider]
	return ok
}

func (s OCRService) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	if name := ocrProviders[s.Provider]; name != "" {
		return name
	}
	return s.Provider
}

func (s OCRService) LocalEndpoint() bool {
	u, err := url.Parse(s.BaseURL)
	return err == nil && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback())
}

// The chat request appends its path after removing any trailing slashes.
func (s OCRService) SameEndpoint(other OCRService) bool {
	return s.Provider == other.Provider && strings.TrimRight(s.BaseURL, "/") == strings.TrimRight(other.BaseURL, "/")
}

func (s OCRService) Validate() error {
	invalid := usermessage.New("文字识别服务配置无效")
	switch s.Provider {
	case OCRBaidu, OCRTencent, OCRVolcengine:
		if s.ID != "ocr-"+s.Provider || s.Name != "" || s.OCRServiceOptions != (OCRServiceOptions{}) || s.Prompt != (OCRPromptSettings{}) {
			return invalid
		}
	case OCROpenAI:
		suffix, ok := strings.CutPrefix(s.ID, "ocr-"+openAICompatiblePrefix)
		if !ok || len(suffix) < 16 || len(suffix) > 64 || strings.Trim(suffix, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
			return invalid
		}
		if strings.TrimSpace(s.Name) == "" || strings.TrimSpace(s.Model) == "" {
			return usermessage.New("请填写服务名称和视觉模型")
		}
		u, err := url.Parse(s.BaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && s.LocalEndpoint())) {
			return usermessage.New("请填写不带凭证和查询参数的 HTTPS 地址，本机服务可用 HTTP")
		}
	default:
		return invalid
	}
	return nil
}

func (o OCRSettings) validate() error {
	seen := map[string]bool{}
	for _, s := range o.Services {
		id, ok := strings.CutPrefix(s.ID, "ocr-")
		if !ok || id == "" || strings.TrimSpace(id) != id || strings.TrimSpace(s.Provider) == "" || seen[s.ID] {
			return usermessage.New("设置包含无效或重复的文字识别服务")
		}
		seen[s.ID] = true
		if s.Supported() {
			if err := s.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}
