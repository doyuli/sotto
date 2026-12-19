package config

import (
	"strings"

	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type PromptMode = service.PromptMode
type PromptSettings = service.PromptSettings

const (
	Translate = service.Translate
	Polish    = service.Polish
	Summarize = service.Summarize
	Custom    = service.Custom
)

func normalizePrompt(p *PromptSettings) {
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
	d := translationDefinition(id)
	return d.Modes && (d.ModeFilter == nil || d.ModeFilter(model))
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
