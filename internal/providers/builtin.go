// Package providers assembles the same ordered catalog for settings and dispatch.
package providers

import (
	"sotto/internal/dictionary/mdict"
	"sotto/internal/providers/aliyun"
	"sotto/internal/providers/azure"
	"sotto/internal/providers/baidu"
	"sotto/internal/providers/caiyun"
	"sotto/internal/providers/deepl"
	"sotto/internal/providers/deeplx"
	"sotto/internal/providers/dictionary"
	"sotto/internal/providers/google"
	"sotto/internal/providers/indextranslate"
	"sotto/internal/providers/magpie"
	"sotto/internal/providers/niutrans"
	"sotto/internal/providers/openai"
	"sotto/internal/providers/siliconflow"
	"sotto/internal/providers/tencent"
	"sotto/internal/providers/volcengine"
	"sotto/internal/providers/youdao"
	"sotto/internal/providers/youdaoweb"
	"sotto/internal/providers/zhipu"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

// The configured dictionary joins the same service list used by settings.
// Baidu's free tier allows one query a second, so all runs share its limiter.
func Translations(library *mdict.Library) []service.Translator {
	return []service.Translator{
		indextranslate.Provider{},
		google.Provider{},
		siliconflow.Provider{},
		zhipu.Provider{},
		baidu.New(),
		volcengine.Provider{},
		deepl.Provider{},
		deeplx.Provider{},
		openai.Provider{},
		tencent.Provider{},
		youdao.Provider{},
		youdaoweb.Provider{},
		aliyun.Provider{},
		caiyun.Provider{},
		niutrans.Provider{},
		azure.Provider{},
		dictionary.Provider{MDict: library},
		magpie.Provider{},
	}
}

func OCRProviders() []recognition.Provider {
	return []recognition.Provider{openai.Vision(), baidu.OCR(), tencent.OCR(), volcengine.OCR()}
}
