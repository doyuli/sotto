package caiyun

import (
	"testing"

	"sotto/internal/service"
)

func TestDirection(t *testing.T) {
	// Kanji alone used to make Japanese look eligible for Chinese-only directions.
	for _, tc := range []struct {
		from, to, text string
		want           service.DirectionSupport
	}{
		{"zh-HANS", "ja", "Sotto", service.DirectionSupported},
		{"ja", "zh-HANS", "こんにちは", service.DirectionSupported},
		{"en", "ja", "Hello", service.DirectionUnsupported},
		{"auto", "fr", "你好", service.DirectionUnsupported},
		{"auto", "en", "Hello world", service.DirectionUnknown},
		{"auto", "en", "今日はいい天気です", service.DirectionUnsupported},
		{"auto", "en", "かなです", service.DirectionUnsupported},
		{"auto", "ja", "Bonjour", service.DirectionUnsupported},
		{"auto", "en", "안녕하세요", service.DirectionUnsupported},
		{"auto", "en", "你好 Sotto", service.DirectionUnknown},
		{"auto", "en", "这是中文。今日はいい天気です", service.DirectionUnknown},
		{"auto", "en", "東京", service.DirectionUnknown},
		{"auto", "en", "123", service.DirectionUnknown},
		{"auto", "zh-HANS", "Hello", service.DirectionUnknown},
	} {
		req := service.Request{Text: tc.text, SourceLang: tc.from, TargetLang: tc.to}
		if got := direction(req); got != tc.want {
			t.Errorf("%+v: got %v, want %v", req, got, tc.want)
		}
	}
}
