package tencent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestTencentTranslate(t *testing.T) {
	now := time.Unix(1700000000, 0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-TC-Action"); got != "TextTranslate" {
			t.Errorf("action = %q", got)
		}
		if got := r.Header.Get("X-TC-Version"); got != tencentVersion {
			t.Errorf("version = %q", got)
		}
		if got := r.Header.Get("X-TC-Timestamp"); got != "1700000000" {
			t.Errorf("timestamp = %q", got)
		}
		// The signature must be the one this very request produces.
		body, _ := io.ReadAll(r.Body)
		want := cloudsign.TC3Authorization("id-1", "secret-1", tencentService,
			r.Host, "TextTranslate", body, now)
		if got := r.Header.Get("Authorization"); got != want {
			t.Errorf("authorization = %q, want %q", got, want)
		}
		var in struct {
			Source string `json:"Source"`
			Target string `json:"Target"`
			Text   string `json:"Text"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			t.Errorf("bad payload: %v", err)
		}
		if in.Source != "auto" || in.Target != "zh" || in.Text != "hello" {
			t.Errorf("payload = %+v", in)
		}
		fmt.Fprint(w, `{"Response":{"Translation":"你好","Source":"en","Target":"zh","RequestId":"r"}}`)
	}))
	t.Cleanup(srv.Close)
	tn := Provider{Client: srv.Client(), Endpoint: srv.URL, Now: func() time.Time { return now }}
	res, err := tn.Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"},
		service.Connection{Credentials: service.Credentials{"secretid": "id-1", "secretkey": "secret-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好" || res.Service != "tencent" || res.DetectedLang != "en" {
		t.Errorf("res = %+v", res)
	}
}

func TestTencentErrors(t *testing.T) {
	tests := []struct {
		code    string
		wantErr error
	}{
		{"AuthFailure.SignatureFailure", service.ErrAuth},
		{"UnauthorizedOperation", service.ErrAuth},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"Response":{"Error":{"Code":%q,"Message":"x"}}}`, tt.code)
		}))
		tn := Provider{Client: srv.Client(), Endpoint: srv.URL}
		_, err := tn.Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"},
			service.Connection{Credentials: service.Credentials{"secretid": "i", "secretkey": "s"}})
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("code %s: err = %v, want %v", tt.code, err, tt.wantErr)
		}
		srv.Close()
	}
}

func TestTencentHTTPStatusFallback(t *testing.T) {
	// HTTP failures used to surface as parse errors or accept the body as a successful translation.
	for _, tc := range []struct {
		name, want string
		status     int
		body       io.Reader
	}{
		{"gateway HTML", "腾讯云：服务暂时不可用，请稍后重试", 502, strings.NewReader("<html>Bad Gateway</html>")},
		{"truncated body", "腾讯云：服务暂时不可用，请稍后重试", 502, iotest.ErrReader(io.ErrUnexpectedEOF)},
		{"empty quota response", "腾讯云：请求过于频繁，请稍后重试", 429, strings.NewReader(`{}`)},
		{"translation on failure", "腾讯云：服务暂时不可用，请稍后重试", 503, strings.NewReader(`{"Response":{"Translation":"你好"}}`)},
		{"unknown business code on failure", "腾讯云：服务暂时不可用，请稍后重试", 503, strings.NewReader(`{"Response":{"Error":{"Code":"FailedOperation.Other"}}}`)},
		{"known business code takes priority", "凭证无效，请检查设置", 403, strings.NewReader(`{"Response":{"Error":{"Code":"AuthFailure.SignatureFailure"}}}`)},
		{"business failure on HTTP success", "腾讯云：翻译失败（错误码 FailedOperation.Other）", 200, strings.NewReader(`{"Response":{"Error":{"Code":"FailedOperation.Other"}}}`)},
		// The fallback sanitizer used to cut an already validated code at Token.
		{"validated code contains a credential word", "腾讯云：翻译失败（错误码 FailedOperation.Token）", 200, strings.NewReader(`{"Response":{"Error":{"Code":"FailedOperation.Token"}}}`)},
		{"invalid code is omitted", "腾讯云：翻译失败，请稍后重试", 200, strings.NewReader(`{"Response":{"Error":{"Code":"Token=fixture secret"}}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(tc.body)}, nil
			})}
			res, err := (Provider{Client: client}).Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"},
				service.Connection{Credentials: service.Credentials{"secretid": "fixture-id", "secretkey": "fixture-key"}})
			if got := service.UserMessage(err); got != tc.want || res.Text != "" {
				t.Fatalf("translation = %q, message = %q, want %q", res.Text, got, tc.want)
			}
		})
	}
}

// TestTencentHostIsSigned checks the host extraction the signature
// covers: the endpoint's authority, port included.
func TestTencentHostIsSigned(t *testing.T) {
	if got := tencentHost("https://tmt.tencentcloudapi.com"); got != "tmt.tencentcloudapi.com" {
		t.Errorf("host = %q", got)
	}
	if got := tencentHost("http://127.0.0.1:12345"); got != "127.0.0.1:12345" {
		t.Errorf("host = %q", got)
	}
}
