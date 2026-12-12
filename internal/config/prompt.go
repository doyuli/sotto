package config

import (
	"strings"

	"sotto/internal/usermessage"
)

// The zero value is translation, including for services without a prompt editor.
type PromptMode string

const (
	Translate PromptMode = ""
	Polish    PromptMode = "polish"
	Summarize PromptMode = "summarize"
	Custom    PromptMode = "custom"
)

type PromptSettings struct {
	Mode      PromptMode `json:"mode,omitempty"`
	Translate string     `json:"translate,omitempty"`
	Polish    string     `json:"polish,omitempty"`
	Summarize string     `json:"summarize,omitempty"`
	Custom    string     `json:"custom,omitempty"`
}

func (p *PromptSettings) ActiveText() *string {
	switch p.Mode {
	case Polish:
		return &p.Polish
	case Summarize:
		return &p.Summarize
	case Custom:
		return &p.Custom
	default:
		return &p.Translate
	}
}

func (p *PromptSettings) normalize() {
	if p.Mode == "translate" {
		p.Mode = Translate
	}
	p.Translate = strings.TrimSpace(p.Translate)
	p.Polish = strings.TrimSpace(p.Polish)
	p.Summarize = strings.TrimSpace(p.Summarize)
	p.Custom = strings.TrimSpace(p.Custom)
}

func (s ServiceSettings) PromptFor(id string) PromptSettings {
	if item := s.Find(id); item != nil && SupportsTranslationInstructions(id) {
		return item.Prompt
	}
	return PromptSettings{}
}

func SupportsPromptModes(id, model string) bool {
	if !SupportsTranslationInstructions(id) || id == "index-translate" {
		return false
	}
	if id == "siliconflow" {
		model = strings.TrimSpace(model)
		return model != "" && strings.TrimPrefix(model, "Pro/") != DefaultSiliconFlowModel
	}
	return true
}

var ErrEmptyCustomPrompt = usermessage.New("请填写自定义提示词")

// A bad local prompt should only block its own request, not reset the settings file.
func (s Service) ValidatePrompt() error {
	if s.Prompt.Mode == Translate {
		return nil
	}
	if !SupportsPromptModes(s.ID, s.Model) {
		return usermessage.New("当前模型仅支持翻译，请切换处理模式或模型")
	}
	switch s.Prompt.Mode {
	case Custom:
		if strings.TrimSpace(s.Prompt.Custom) == "" {
			return ErrEmptyCustomPrompt
		}
	case Polish, Summarize:
	default:
		return usermessage.New("未知的处理模式，请重新选择")
	}
	return nil
}
