package langcode

// DeepL source languages use the same non-regional codes as DeepLX targets.
func DeepLBase(code string) (string, bool) {
	v, ok := deepLSource[code]
	return v, ok
}

func Youdao(code string) (string, bool) {
	v, ok := youdaoCodes[code]
	return v, ok
}

func YoudaoDetected(code string) string { return youdaoDetected[code] }

var deepLSource = map[string]string{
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

var youdaoCodes = map[string]string{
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
}

var youdaoDetected = map[string]string{
	"zh-CHS": "zh-HANS", "zh": "zh-HANS", "en": "en", "ja": "ja",
	"ko": "ko", "fr": "fr", "de": "de", "ru": "ru",
	"es": "es", "pt": "pt", "it": "it",
}
