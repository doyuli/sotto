package langcode

import "sotto/internal/service"

// DeepL omits an automatic source, while DeepLX sends "auto" explicitly.
func DeepLBase(auto string) map[string]string {
	return map[string]string{
		"auto":    auto,
		"zh-HANS": "ZH",
		"en":      "EN",
		"ja":      "JA",
		"ko":      "KO",
		"fr":      "FR",
		"de":      "DE",
		"ru":      "RU",
		"es":      "ES",
		"pt":      "PT",
		"it":      "IT",
	}
}

// Youdao's translation APIs use the same source and target codes.
var Youdao = service.LanguageCodes{
	Source: map[string]string{
		"auto":    "auto",
		"zh-HANS": "zh-CHS",
		"en":      "en",
		"ja":      "ja",
		"ko":      "ko",
		"fr":      "fr",
		"de":      "de",
		"ru":      "ru",
		"es":      "es",
		"pt":      "pt",
		"it":      "it",
	},
}

func YoudaoDetected(code string) string { return youdaoDetected[code] }

var youdaoDetected = map[string]string{
	"zh-CHS": "zh-HANS", "zh": "zh-HANS", "en": "en", "ja": "ja",
	"ko": "ko", "fr": "fr", "de": "de", "ru": "ru",
	"es": "es", "pt": "pt", "it": "it",
}
