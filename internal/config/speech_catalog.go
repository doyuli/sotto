package config

import (
	"net/url"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/service/synthesis"
)

const (
	SpeechAzure       = "azure"
	SpeechYoudao      = "youdao"
	SpeechSiliconFlow = "siliconflow"
	SpeechVolcengine  = "volcengine"
	SpeechOpenAI      = "openai"
	CosyVoice         = "FunAudioLLM/CosyVoice2-0.5B"
	SiliconSpeechURL  = "https://api.siliconflow.cn/v1"
)

func (s SpeechService) ProviderName() string {
	switch s.Provider {
	case plugin.Provider:
		return s.Plugin.Data().Name
	case SpeechYoudao:
		return "有道智云"
	case SpeechSiliconFlow:
		return "硅基流动"
	case SpeechVolcengine:
		return "火山引擎（豆包语音）"
	case SpeechAzure:
		return "微软 Azure"
	case SpeechOpenAI:
		return "OpenAI 兼容"
	default:
		return s.Provider
	}
}

func (s SpeechService) Destination() string {
	switch s.Provider {
	case SpeechOpenAI:
		if u, err := url.Parse(s.BaseURL); err == nil {
			return u.Host
		}
	case SpeechAzure:
		return s.Region + ".tts.speech.microsoft.com"
	case SpeechSiliconFlow:
		return "api.siliconflow.cn"
	case SpeechVolcengine:
		return "openspeech.bytedance.com"
	case SpeechYoudao:
		return "openapi.youdao.com"
	case plugin.Provider:
		return "插件「" + s.ProviderName() + "」"
	}
	return ""
}

// The first voice for each language is the implicit choice. Keep overrides
// sparse so selecting a default explicitly can replace automatic matching.
func (s SpeechService) For(lang string) string {
	if voice := s.VoiceSettings.For(lang); voice != "" {
		return voice
	}
	lang = SpeechLanguage(lang)
	for _, v := range s.Voices() {
		if v.Lang == lang {
			return v.ID
		}
	}
	if s.Provider == SpeechAzure {
		return "zh-CN-XiaoxiaoNeural"
	}
	if s.Provider == SpeechYoudao {
		return "youxiaoshao"
	}
	return ""
}

func (s SpeechService) Voices() []synthesis.Voice {
	switch s.Provider {
	case SpeechAzure:
		return []synthesis.Voice{
			{ID: "zh-CN-XiaoxiaoNeural", Name: "晓晓 · 中文", Lang: "zh-HANS"},
			{ID: "zh-CN-YunxiNeural", Name: "云希 · 中文", Lang: "zh-HANS"},
			{ID: "en-US-JennyNeural", Name: "Jenny · 美式英语", Lang: "en"},
			{ID: "en-GB-SoniaNeural", Name: "Sonia · 英式英语", Lang: "en"},
			{ID: "ja-JP-NanamiNeural", Name: "七海 · 日语", Lang: "ja"},
			{ID: "ko-KR-SunHiNeural", Name: "SunHi · 韩语", Lang: "ko"},
			{ID: "fr-FR-DeniseNeural", Name: "Denise · 法语", Lang: "fr"},
			{ID: "de-DE-KatjaNeural", Name: "Katja · 德语", Lang: "de"},
			{ID: "ru-RU-SvetlanaNeural", Name: "Svetlana · 俄语", Lang: "ru"},
			{ID: "es-ES-ElviraNeural", Name: "Elvira · 西班牙语", Lang: "es"},
			{ID: "pt-BR-FranciscaNeural", Name: "Francisca · 葡萄牙语", Lang: "pt"},
			{ID: "it-IT-ElsaNeural", Name: "Elsa · 意大利语", Lang: "it"},
		}
	case SpeechYoudao:
		return []synthesis.Voice{
			{ID: "youxiaoqin", Name: "有小沁 · 中文", Lang: "zh-HANS"},
			{ID: "youxiaoshao", Name: "有小绍 · 中英混读"},
			{ID: "youxiaomei", Name: "有小美 · 美式英语", Lang: "en"},
			{ID: "youxiaoying", Name: "有小英 · 英式英语", Lang: "en"},
			{ID: "youmeimei", Name: "有梅梅 · 词典美音", Lang: "en"},
			{ID: "youyingying", Name: "有莹莹 · 词典英音", Lang: "en"},
			{ID: "youkejiang", Name: "有可酱 · 日语", Lang: "ja"},
			{ID: "piaozhiyou", Name: "朴智幼 · 韩语", Lang: "ko"},
			{ID: "faxiaomei", Name: "法小美 · 法语", Lang: "fr"},
			{ID: "dexiaomei", Name: "德小美 · 德语", Lang: "de"},
			{ID: "exiaomei", Name: "俄小美 · 俄语", Lang: "ru"},
			{ID: "xixiaomei", Name: "西小美 · 西班牙语", Lang: "es"},
			{ID: "anna", Name: "安娜 · 葡萄牙语", Lang: "pt"},
			{ID: "yixiaomei", Name: "意小美 · 意大利语", Lang: "it"},
		}
	case SpeechVolcengine:
		if s.Model != "seed-tts-2.0" {
			return nil
		}
		return []synthesis.Voice{
			{ID: "zh_female_vv_uranus_bigtts", Name: "Vivi 2.0"},
			{ID: "zh_female_xiaohe_uranus_bigtts", Name: "小何 2.0"},
			{ID: "zh_male_m191_uranus_bigtts", Name: "云舟 2.0"},
			{ID: "zh_male_taocheng_uranus_bigtts", Name: "小天 2.0"},
		}
	case SpeechSiliconFlow:
		if s.Model != CosyVoice {
			return nil
		}
		var list []synthesis.Voice
		for _, name := range []string{"anna · 沉稳女声", "bella · 激情女声", "claire · 温柔女声", "diana · 欢快女声", "alex · 沉稳男声", "benjamin · 低沉男声", "charles · 磁性男声", "david · 欢快男声"} {
			id, _, _ := strings.Cut(name, " ")
			list = append(list, synthesis.Voice{ID: s.Model + ":" + id, Name: name})
		}
		return list
	}
	return nil
}
