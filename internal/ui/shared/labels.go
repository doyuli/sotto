package shared

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/langdetect"
	"sotto/internal/languages"
)

var serviceDisplayNames = map[string]string{
	"deepl":           "DeepL",
	"deeplx":          "DeepLX",
	"openai":          "OpenAI",
	"magpie":          "Magpie",
	"siliconflow":     "硅基流动",
	"zhipu":           "智谱",
	"baidu":           "百度翻译",
	"volcengine":      "火山引擎",
	"tencent":         "腾讯云",
	"youdao":          "有道",
	"youdaoweb":       "有道查词与翻译",
	"azure":           "微软翻译",
	"google":          "Google",
	"index-translate": "Bilibili",
	"dictionary":      "词典",
}

func ServiceName(service string) string {
	if name, ok := serviceDisplayNames[service]; ok {
		return name
	}
	if config.IsOpenAICompatibleID(service) {
		return "OpenAI 兼容"
	}
	return service
}

// ServiceDisplayName resolves a custom OpenAI-compatible display name before falling back to ServiceName.
func ServiceDisplayName(services config.ServiceSettings, service string) string {
	if name := services.OpenAIName(service); name != "" {
		return name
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

var ChevronDown = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m6 9 6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var ChevronLeftIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m15 18-6-6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var CloseIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M18 6 6 18M6 6l12 12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var PlusIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 5v14M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var MinusIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var CopyIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="14" height="14" x="8" y="8" rx="2" ry="2" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var SpeakIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M11 5 6 9H2v6h4l5 4V5z" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>`))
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
	script, _ := langdetect.Detect(text)
	if script == "latin" {
		if source == "fr" || source == "de" || source == "es" || source == "pt" || source == "it" {
			return source
		}
		return "en"
	}
	if script == "unknown" {
		return "auto"
	}
	return script
}
