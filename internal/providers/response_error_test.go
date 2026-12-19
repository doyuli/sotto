package providers

import (
	"context"
	"io"
	"net/http"
	"testing"

	"sotto/internal/providers/azure"
	"sotto/internal/providers/baidu"
	"sotto/internal/providers/deepl"
	"sotto/internal/providers/google"
	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/providers/youdao"
	"sotto/internal/service"
)

type unreadableResponseBody struct {
	read bool
}

func (b *unreadableResponseBody) Read([]byte) (int, error) {
	b.read = true
	return 0, io.ErrUnexpectedEOF
}

func TestHTTPStatusOnlyFailuresSkipBody(t *testing.T) {
	// A failed body read used to replace the error already known from the headers.
	var body unreadableResponseBody
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(&body)}, nil
	})}
	conn := service.Connection{Credentials: service.Credentials{"appid": "fixture", "key": "fixture", "appkey": "fixture", "secret": "fixture"}}
	for _, tc := range []struct {
		service string
		engine  service.Translator
	}{
		{"微软翻译", azure.Provider{Client: client}},
		{"百度", baidu.Provider{Client: client}},
		{"DeepL", deepl.Provider{Client: client}},
		{"Google", google.Provider{Client: client}},
		{"有道", youdao.Provider{Client: client}},
	} {
		t.Run(tc.service, func(t *testing.T) {
			body.read = false
			_, err := tc.engine.Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, conn)
			want := tc.service + "：服务暂时不可用，请稍后重试"
			if got := service.UserMessage(err); body.read || got != want {
				t.Fatalf("body read = %t, message = %q, want %q", body.read, got, want)
			}
		})
	}
}
