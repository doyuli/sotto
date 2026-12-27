package shared

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/langdetect"
	"sotto/internal/languages"
)

func ServiceName(service string) string {
	if name := config.TranslationDefinition(service).Name; name != "" {
		return name
	}
	return service
}

func ServiceDisplayName(services config.ServiceSettings, service string) string {
	if item := services.Find(service); item != nil {
		return item.DisplayName()
	}
	return ServiceName(service)
}

func LanguageName(code string) string {
	if code == "auto" {
		return "自动检测"
	}
	if name, ok := languages.Names[code]; ok {
		return name
	}
	return code
}

func strokeIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="` + path + `" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
}

var ChevronDown = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m6 9 6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var ChevronLeftIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m15 18-6-6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var CloseIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M18 6 6 18M6 6l12 12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var PlusIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 5v14M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var MinusIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var CopyIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="14" height="14" x="8" y="8" rx="2" ry="2" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var CheckIcon = strokeIcon("M20 6 9 17l-5-5")
var PlayIcon = strokeIcon("M7 4.5a1 1 0 0 1 1.5-.87l12 7.5a1 1 0 0 1 0 1.74l-12 7.5a1 1 0 0 1-1.5-.87z")
var SpeakIcon = strokeIcon("M11 3 5.5 8H2v8h3.5l5.5 5zM15 8a6 6 0 0 1 0 8M18.5 4.5a11 11 0 0 1 0 15")
var WaitingIcon = strokeIcon("M12 3a9 9 0 1 0 9 9 9 9 0 0 0-9-9M12 7v5l3 2")
var StopIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect x="5" y="5" width="14" height="14" rx="2" fill="none" stroke="currentColor" stroke-width="2"/></svg>`))

func PromptLabel(mode config.PromptMode) string {
	switch mode {
	case config.Polish:
		return "润色"
	case config.Summarize:
		return "总结"
	case config.Custom:
		return "自定义"
	case config.Translate:
		return "翻译"
	default:
		return "未知模式"
	}
}

func ResultTitle(name string, mode config.PromptMode) string {
	if mode == config.Translate {
		return name
	}
	return name + " · " + PromptLabel(mode)
}

// Generated text may not use the translation target. Prefer an explicit source
// for Latin-language polishing, where script detection alone is ambiguous.
func ResultLanguage(mode config.PromptMode, source, target, text string) string {
	if mode == config.Translate {
		return target
	}
	return langdetect.SpeechLanguage(text, source)
}
