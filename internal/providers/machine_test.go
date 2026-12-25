package providers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"sotto/internal/providers/aliyun"
	"sotto/internal/providers/azure"
	"sotto/internal/providers/baidu"
	"sotto/internal/providers/caiyun"
	"sotto/internal/providers/deepl"
	"sotto/internal/providers/deeplx"
	"sotto/internal/providers/google"
	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/providers/niutrans"
	"sotto/internal/providers/tencent"
	"sotto/internal/providers/volcengine"
	"sotto/internal/providers/youdao"
	"sotto/internal/providers/youdaoweb"
	"sotto/internal/service"
)

func TestMachineTranslationRequests(t *testing.T) {
	const source = "hello & +\nworld"
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.RawQuery != "" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		switch r.URL.String() {
		case "https://mt.aliyuncs.com/":
			if r.PostFormValue("SourceText") != source || r.PostFormValue("SourceLanguage") != "auto" || r.PostFormValue("TargetLanguage") != "zh" || !strings.Contains(r.Header.Get("Authorization"), "Credential=id,") {
				t.Fatal("invalid TranslateGeneral request")
			}
			return testhttp.Response(200, `{"Code":200,"Data":{"Translated":"你好","DetectedLanguage":"en"}}`), nil
		case "https://api.niutrans.com/NiuTransServer/translation":
			if r.PostFormValue("apikey") != "key" || r.PostFormValue("src_text") != source || r.PostFormValue("from") != "zh" || r.PostFormValue("to") != "ja" {
				t.Fatal("invalid NiuTrans request")
			}
			return testhttp.Response(200, `{"from":"zh","tgt_text":"こんにちは"}`), nil
		case "https://api.interpreter.caiyunai.com/v1/translator":
			var in struct {
				Source    []string
				Direction string `json:"trans_type"`
				Detect    bool
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Fatal(err)
			}
			if len(in.Source) != 1 || in.Source[0] != source || in.Direction != "auto2zh" || !in.Detect || r.Header.Get("X-Authorization") != "token token" {
				t.Fatalf("invalid Caiyun request %+v", in)
			}
			return testhttp.Response(200, `{"target":["你好"]}`), nil
		default:
			t.Fatalf("unknown URL %s", r.URL)
			return nil, nil
		}
	})}
	for _, tc := range []struct {
		p                        service.Translator
		from, to, text, detected string
	}{
		{aliyun.Provider{Client: client}, "auto", "zh-HANS", "你好", "en"},
		{niutrans.Provider{Client: client}, "zh-HANS", "ja", "こんにちは", "zh-HANS"},
		{caiyun.Provider{Client: client}, "", "zh-HANS", "你好", ""},
	} {
		d := tc.p.Definition()
		t.Run(d.ID, func(t *testing.T) {
			req := service.Request{Text: source, SourceLang: tc.from, TargetLang: tc.to}
			if _, err := tc.p.Translate(t.Context(), req, service.Connection{}); !errors.Is(err, service.ErrNotConfigured) {
				t.Fatalf("missing credentials: %v", err)
			}
			conn := service.Connection{Credentials: d.Credentials.Scope(func(name string) string { return name })}
			got, err := tc.p.Translate(t.Context(), req, conn)
			if err != nil || got.Text != tc.text || got.DetectedLang != tc.detected || got.Service != d.ID {
				t.Fatalf("result %+v, err %v", got, err)
			}
		})
	}
}

func TestMachineTranslationRejectsUnsupportedDirections(t *testing.T) {
	// Providers used to send unmapped explicit sources as auto or omit them.
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unsupported pair reached %s", r.URL.Host)
		return nil, nil
	})}
	for _, p := range []service.Translator{
		aliyun.Provider{Client: client}, azure.Provider{Client: client},
		baidu.Provider{Client: client}, caiyun.Provider{Client: client},
		deepl.Provider{Client: client}, deeplx.Provider{Client: client},
		google.Provider{Client: client}, niutrans.Provider{Client: client},
		tencent.Provider{Client: client}, volcengine.Provider{Client: client},
		youdao.Provider{Client: client}, youdaoweb.Provider{Client: client},
	} {
		d := p.Definition()
		conn := service.Connection{
			Credentials:    d.Credentials.Scope(func(string) string { return "fixture" }),
			ServiceOptions: service.ServiceOptions{BaseURL: "https://example.invalid"},
		}
		check := func(source, target string) {
			t.Helper()
			req := service.Request{Text: "hello", SourceLang: source, TargetLang: target}
			if d.CanTranslate(source, target) {
				t.Errorf("%s allowed %s -> %s", d.ID, source, target)
			}
			if _, err := p.Translate(t.Context(), req, conn); !errors.Is(err, service.ErrUnsupportedDirection) {
				t.Errorf("%s: %s -> %s: expected direction rejection, got %v", d.ID, source, target, err)
			}
		}
		check("unmapped", "zh-HANS")
		check("en", "unmapped")
		check("en", "auto")
		if d.ID == "caiyun" {
			check("en", "ja")
		}
	}
}

func TestMachineTranslationFailures(t *testing.T) {
	// Providers can return failures with HTTP 200 and echo sensitive request data.
	var client http.Client
	ali, niu, cai := aliyun.Provider{Client: &client}, niutrans.Provider{Client: &client}, caiyun.Provider{Client: &client}
	for _, tc := range []struct {
		p          service.Translator
		status     int
		body, want string
	}{
		{ali, 403, `{"Code":"SignatureDoesNotMatch","Message":"private"}`, service.UserMessage(service.ErrAuth)},
		{ali, 200, `{"Code":"10009"}`, service.UserMessage(service.ErrAccess)},
		{niu, 200, `{"error_code":"13001","error_msg":"private"}`, "剩余额度"},
		{niu, 200, `{"error_code":10001}`, "频繁"},
		{cai, 401, "private", service.UserMessage(service.ErrAuth)},
		{cai, 200, `{"rc":42,"message":"private"}`, "错误码 42"},
		{cai, 200, `{"target":[]}`, "未返回译文"},
	} {
		client.Transport = testhttp.Transport(func(r *http.Request) (*http.Response, error) {
			return testhttp.Response(tc.status, tc.body), nil
		})
		req := service.Request{Text: "hello", TargetLang: "zh-HANS"}
		conn := service.Connection{Credentials: tc.p.Definition().Credentials.Scope(func(string) string { return "private" })}
		_, err := tc.p.Translate(t.Context(), req, conn)
		if msg := service.UserMessage(err); !strings.Contains(msg, tc.want) || strings.Contains(msg, "private") {
			t.Errorf("%s: %q, want %q", tc.p.Definition().ID, msg, tc.want)
		}
	}
}
