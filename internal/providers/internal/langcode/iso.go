package langcode

import "sotto/internal/languages"

// ISO builds a provider's explicit list so new menu entries never enable
// protocol directions implicitly.
func ISO(codes ...string) map[string]string {
	m := make(map[string]string, len(codes))
	for _, code := range codes {
		m[code] = code
		if code == "zh-HANS" {
			m[code] = "zh"
		}
	}
	return m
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
