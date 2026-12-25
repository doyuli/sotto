package deepl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sotto/internal/service"
)

func deeplServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, Provider) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv, Provider{Client: srv.Client(), Host: srv.URL}
}

func TestDeepLTranslate(t *testing.T) {
	srv, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/translate" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "DeepL-Auth-Key k" {
			t.Errorf("auth = %q", got)
		}
		var in struct {
			Text       []string        `json:"text"`
			TargetLang string          `json:"target_lang"`
			SourceLang json.RawMessage `json:"source_lang"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("bad request: %v", err)
		}
		if len(in.Text) != 1 || in.Text[0] != "hello" {
			t.Errorf("text = %v", in.Text)
		}
		if in.TargetLang != "ZH-HANS" {
			t.Errorf("target = %q, want ZH-HANS", in.TargetLang)
		}
		if in.SourceLang != nil { // auto detection omits source_lang
			t.Errorf("source = %q, want omitted", in.SourceLang)
		}
		fmt.Fprint(w, `{"translations":[{"detected_source_language":"EN","text":"你好"}]}`)
	})
	_ = srv
	res, err := deepl.Translate(context.Background(), service.Request{Text: "hello", SourceLang: "auto", TargetLang: "zh-HANS"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好" || res.DetectedLang != "en" || res.Service != "deepl" {
		t.Errorf("res = %+v", res)
	}
}

func TestDeepLSourceLangMapped(t *testing.T) {
	// DeepL's source codes differ from its target codes: EN-US/PT-BR/
	// ZH-HANS are targets only, and sending them as source_lang is a 400.
	cases := []struct{ in, want string }{
		{"ja", "JA"},
		{"en", "EN"},
		{"zh-HANS", "ZH"},
		{"pt", "PT"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					SourceLang string `json:"source_lang"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				if in.SourceLang != tc.want {
					t.Errorf("source = %q, want %q", in.SourceLang, tc.want)
				}
				fmt.Fprint(w, `{"translations":[{"detected_source_language":"EN","text":"hello"}]}`)
			})
			_, err := deepl.Translate(context.Background(), service.Request{Text: "hello", SourceLang: tc.in, TargetLang: "en"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeepLErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{"quota", 456, "", service.ErrQuota},
		{"bad key", 401, "", service.ErrAuth},
		{"forbidden", 403, "", service.ErrAuth},
	}
	for _, tt := range tests {
		_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
			fmt.Fprint(w, tt.body)
		})
		_, err := deepl.Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.wantErr)
		}
	}
}

func TestDeepLFailureKeepsProviderBodyOutOfResult(t *testing.T) {
	// A proxy error page used to flow from the HTTP body into the translation card.
	for _, tc := range []struct {
		status int
		want   string
	}{
		{502, "DeepL：服务暂时不可用，请稍后重试"},
		{418, "DeepL：请求失败（HTTP 418）"},
	} {
		_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			fmt.Fprint(w, "<html>upstream request details</html>")
		})
		_, err := deepl.Translate(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
		message := service.UserMessage(err)
		if message != tc.want {
			t.Errorf("status %d: message = %q, want %q", tc.status, message, tc.want)
		}
	}
}

func TestDeepLRateLimitRetries(t *testing.T) {
	calls := 0
	_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			// A truncated rate-limit body must still allow a retry using the headers.
			w.Header().Set("Content-Length", "1")
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		fmt.Fprint(w, `{"translations":[{"detected_source_language":"EN","text":"你好"}]}`)
	})
	res, err := deepl.Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("calls = %d, want a retry", calls)
	}
	if res.Text != "你好" {
		t.Errorf("res = %+v", res)
	}
}

func TestDeepLNotConfigured(t *testing.T) {
	_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not be called")
	})
	_, err := deepl.Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{})
	if !errors.Is(err, service.ErrNotConfigured) {
		t.Errorf("err = %v, want service.ErrNotConfigured", err)
	}
}

func TestDeepLUnsupportedTarget(t *testing.T) {
	_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not be called")
	})
	_, err := deepl.Translate(context.Background(), service.Request{Text: "x", TargetLang: "klingon"}, service.Connection{Credentials: service.Credentials{"key": "k"}})
	if err == nil || !strings.Contains(err.Error(), "klingon") {
		t.Errorf("err = %v, want unsupported klingon", err)
	}
}

func TestDeepLUsage(t *testing.T) {
	_, deepl := deeplServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/usage" {
			t.Errorf("path = %q", r.URL.Path)
		}
		fmt.Fprint(w, `{"character_count":42,"character_limit":500000}`)
	})
	used, limit, err := deepl.Usage(context.Background(), "k", "")
	if err != nil {
		t.Fatal(err)
	}
	if used != 42 || limit != 500000 {
		t.Errorf("usage = %d/%d", used, limit)
	}
	if _, _, err := deepl.Usage(context.Background(), "", ""); !errors.Is(err, service.ErrNotConfigured) {
		t.Errorf("empty key: err = %v, want service.ErrNotConfigured", err)
	}
}

func TestDeepLCustomBaseURL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		suffix   string
		wantPath string
		hasUsage bool
	}{
		{"root", "", "/v2/translate", true},
		{"v2", "/prefix/v2", "/prefix/v2/translate", true},
		{"custom path", "/deepl", "/deepl", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if strings.HasSuffix(r.URL.Path, "/usage") {
					fmt.Fprint(w, `{"character_count":10,"character_limit":100}`)
					return
				}
				fmt.Fprint(w, `{"translations":[{"detected_source_language":"EN","text":"你好"}]}`)
			}))
			t.Cleanup(srv.Close)

			baseURL := srv.URL + tc.suffix
			d := Provider{Client: srv.Client()}
			res, err := d.Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}, Credentials: service.Credentials{"key": "custom-tok"}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != "你好" || len(paths) != 1 || paths[0] != tc.wantPath {
				t.Fatalf("res=%+v paths=%v, want %q", res, paths, tc.wantPath)
			}
			used, limit, err := d.Usage(context.Background(), "custom-tok", baseURL)
			if tc.hasUsage {
				if err != nil || used != 10 || limit != 100 {
					t.Fatalf("usage = %d/%d, %v", used, limit, err)
				}
			} else if !errors.Is(err, ErrUsageUnsupported) {
				t.Fatalf("usage err = %v, want ErrUsageUnsupported", err)
			}
		})
	}

	baseURL := "not-a-url"
	if _, err := (Provider{}).Translate(context.Background(), service.Request{Text: "hi", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}, Credentials: service.Credentials{"key": "k"}}); err == nil {
		t.Fatal("expected error for invalid custom BaseURL")
	}
}

func TestDeepLEndpoints(t *testing.T) {
	if u, err := translateEndpoint("", false); err != nil || u.String() != "https://api-free.deepl.com/v2/translate" {
		t.Fatalf("free default = %v, %v", u, err)
	}
	if u, err := translateEndpoint("", true); err != nil || u.String() != "https://api.deepl.com/v2/translate" {
		t.Fatalf("pro default = %v, %v", u, err)
	}
	if u, ok := UsageEndpoint("", false); !ok || u.String() != "https://api-free.deepl.com/v2/usage" {
		t.Fatalf("free usage = %v, %v", u, ok)
	}

	deeplCases := []struct {
		base      string
		wantTrans string
		wantUsage string
		hasUsage  bool
	}{
		{"https://proxy.example", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/prefix/v2", "https://proxy.example/prefix/v2/translate", "https://proxy.example/prefix/v2/usage", true},
		{"https://proxy.example/a%2Fb/v2", "https://proxy.example/a%2Fb/v2/translate", "https://proxy.example/a%2Fb/v2/usage", true},
		{"https://proxy.example/v2/translate", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/a%2Fb/v2/translate/", "https://proxy.example/a%2Fb/v2/translate", "https://proxy.example/a%2Fb/v2/usage", true},
		{"https://proxy.example/a%2Fv2", "https://proxy.example/a%2Fv2", "", false},
		{"https://proxy.example/deepl", "https://proxy.example/deepl", "", false},
	}
	for _, tc := range deeplCases {
		u, err := translateEndpoint(tc.base, true)
		if err != nil || u.String() != tc.wantTrans {
			t.Fatalf("translateEndpoint(%q) = %v, %v, want %q", tc.base, u, err, tc.wantTrans)
		}
		usage, ok := UsageEndpoint(tc.base, true)
		if ok != tc.hasUsage || (ok && usage.String() != tc.wantUsage) {
			t.Fatalf("UsageEndpoint(%q) = %v, %v, want (%q, %v)", tc.base, usage, ok, tc.wantUsage, tc.hasUsage)
		}
	}
	if _, err := translateEndpoint("ftp://bad", false); err == nil {
		t.Fatal("accepted invalid deepl scheme")
	}

}

func TestLanguageMapping(t *testing.T) {
	for _, code := range []string{"zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"} {
		if _, to, ok := languageCodes.Resolve("auto", code); !ok || to == "" {
			t.Errorf("missing code for %s", code)
		}
	}
	if _, got, _ := languageCodes.Resolve("auto", "zh-HANS"); got != "ZH-HANS" {
		t.Errorf("mapped code = %q", got)
	}
	for code, want := range map[string]string{"ZH": "zh-HANS", "EN": "en", "XX": ""} {
		if got := detectedCodes[code]; got != want {
			t.Errorf("detected %q = %q, want %q", code, got, want)
		}
	}
}
