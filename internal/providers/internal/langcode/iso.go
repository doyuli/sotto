package langcode

import (
	"sotto/internal/languages"
	"sotto/internal/service"
)

// ISO maps providers using two-letter language codes and automatic detection.
func ISO(name string, req service.Request) (string, string, error) {
	if !languages.Valid(req.TargetLang) {
		return "", "", service.UnsupportedLanguage(name, req.TargetLang)
	}
	code := func(s string) string {
		if s == "zh-HANS" {
			return "zh"
		}
		if !languages.Valid(s) {
			return "auto"
		}
		return s
	}
	return code(req.SourceLang), code(req.TargetLang), nil
}

func DetectedISO(s string) string {
	if s == "zh" {
		return "zh-HANS"
	}
	if languages.Valid(s) {
		return s
	}
	return ""
}
