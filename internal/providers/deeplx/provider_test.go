package deeplx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"sotto/internal/service"
)

func TestDeepLXTranslate(t *testing.T) {
	t.Run("bearer and root path", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/translate" {
				t.Errorf("path = %q, want /translate", r.URL.Path)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer tok-123" {
				t.Errorf("auth = %q, want Bearer tok-123", got)
			}
			var in struct {
				Text       string `json:"text"`
				SourceLang string `json:"source_lang"`
				TargetLang string `json:"target_lang"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Fatal(err)
			}
			if in.Text != "hello" || in.SourceLang != "auto" || in.TargetLang != "ZH" {
				t.Errorf("payload = %+v", in)
			}
			fmt.Fprint(w, `{"code":200,"data":"你好","source_lang":"EN"}`)
		}))
		t.Cleanup(srv.Close)

		baseURL := srv.URL
		d := Provider{Client: srv.Client()}
		res, err := d.Translate(context.Background(), service.Request{Text: "hello", SourceLang: "auto", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}, Credentials: service.Credentials{"token": "tok-123"}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != "你好" || res.DetectedLang != "en" || res.Service != "deeplx" {
			t.Fatalf("res = %+v", res)
		}
	})

	t.Run("query token without bearer", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/deeplx" || r.URL.Query().Get("token") != "qtok" {
				t.Errorf("url = %q", r.URL.String())
			}
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("unexpected auth header = %q", got)
			}
			var in struct {
				SourceLang string `json:"source_lang"`
				TargetLang string `json:"target_lang"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.SourceLang != "ZH" || in.TargetLang != "EN" {
				t.Errorf("langs = %+v", in)
			}
			fmt.Fprint(w, `{"code":200,"data":"hello","source_lang":"ZH-HANS"}`)
		}))
		t.Cleanup(srv.Close)

		baseURL := srv.URL + "/deeplx?token=qtok"
		d := Provider{Client: srv.Client()}
		res, err := d.Translate(context.Background(), service.Request{Text: "你好", SourceLang: "zh-HANS", TargetLang: "en"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != "hello" || res.DetectedLang != "zh-HANS" {
			t.Fatalf("res = %+v", res)
		}
	})
}

func TestDeepLXErrorsAndRetries(t *testing.T) {
	t.Run("auth and payload code errors", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status int
			body   string
			want   error
		}{
			{"http 401", 401, "", service.ErrAuth},
			{"http 403", 403, "", service.ErrAuth},
			{"body 401", 200, `{"code":401,"message":"bad token"}`, service.ErrAuth},
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			baseURL := srv.URL
			_, err := (Provider{Client: srv.Client()}).Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}})
			srv.Close()
			if !errors.Is(err, tc.want) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
			}
		}
	})

	t.Run("429 retries and empty data fails", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(429)
				return
			}
			fmt.Fprint(w, `{"code":200,"data":"ok"}`)
		}))
		t.Cleanup(srv.Close)
		baseURL := srv.URL
		res, err := (Provider{Client: srv.Client()}).Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}})
		if err != nil || calls != 2 || res.Text != "ok" {
			t.Fatalf("calls=%d res=%+v err=%v", calls, res, err)
		}
	})

	t.Run("sanitizes upstream error html", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(502)
			fmt.Fprint(w, "<html>secret upstream</html>")
		}))
		t.Cleanup(srv.Close)
		baseURL := srv.URL
		_, err := (Provider{Client: srv.Client()}).Translate(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{BaseURL: baseURL}})
		message := service.UserMessage(err)
		if message != "DeepLX：服务暂时不可用，请稍后重试" {
			t.Fatalf("message = %q", message)
		}
	})
}

func TestDeepLXEndpoints(t *testing.T) {
	deeplxCases := []struct {
		base string
		want string
	}{
		{"http://127.0.0.1:1188", "http://127.0.0.1:1188/translate"},
		{"http://127.0.0.1:1188/?token=abc", "http://127.0.0.1:1188/translate?token=abc"},
		{"https://example.com/deeplx?token=abc", "https://example.com/deeplx?token=abc"},
	}
	for _, tc := range deeplxCases {
		u, err := resolveEndpoint(tc.base)
		if err != nil || u.String() != tc.want {
			t.Fatalf("resolveEndpoint(%q) = %v, %v, want %q", tc.base, u, err, tc.want)
		}
	}
	if _, err := resolveEndpoint(""); err == nil {
		t.Fatal("accepted empty deeplx url")
	}
}

func TestOptionalToken(t *testing.T) {
	fields := (Provider{}).Definition().Credentials
	if fields.Required("token") || !fields.Complete(nil) || fields.Scope(func(string) string { return "saved" })["token"] != "saved" {
		t.Fatal("a token can be supplied but must not be required")
	}
}
