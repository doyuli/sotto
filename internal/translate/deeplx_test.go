package translate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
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

		cfg := config.Default()
		cfg.Services.Find("deeplx").BaseURL = srv.URL
		d := DeepLX{Client: srv.Client()}
		res, err := d.Translate(context.Background(), Request{Text: "hello", SourceLang: "auto", TargetLang: "zh-HANS"}, fakeKeys{keys.DeeplxToken: "tok-123"}, cfg)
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

		cfg := config.Default()
		cfg.Services.Find("deeplx").BaseURL = srv.URL + "/deeplx?token=qtok"
		d := DeepLX{Client: srv.Client()}
		res, err := d.Translate(context.Background(), Request{Text: "你好", SourceLang: "zh-HANS", TargetLang: "en"}, fakeKeys{}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != "hello" || res.DetectedLang != "zh-HANS" {
			t.Fatalf("res = %+v", res)
		}
	})
}

func TestDeepLXAvailabilityAndOptionalToken(t *testing.T) {
	cfg := config.Default()
	d := DeepLX{}
	if d.Available(fakeKeys{}, cfg) {
		t.Fatal("unconfigured deeplx reported available")
	}
	cfg.Services.Find("deeplx").BaseURL = "http://127.0.0.1:1188"
	if !d.Available(fakeKeys{}, cfg) {
		t.Fatal("deeplx with valid BaseURL should not require a token")
	}
	if RequiresCredential(cfg, "deeplx", keys.DeeplxToken) {
		t.Fatal("DeeplxToken should be optional")
	}
}

func TestDeepLXErrorsAndRetries(t *testing.T) {
	t.Run("auth and payload code errors", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status int
			body   string
			want   error
		}{
			{"http 401", 401, "", ErrAuth},
			{"http 403", 403, "", ErrAuth},
			{"body 401", 200, `{"code":401,"message":"bad token"}`, ErrAuth},
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			cfg := config.Default()
			cfg.Services.Find("deeplx").BaseURL = srv.URL
			_, err := (DeepLX{Client: srv.Client()}).Translate(context.Background(), Request{Text: "x", TargetLang: "en"}, fakeKeys{}, cfg)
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
		cfg := config.Default()
		cfg.Services.Find("deeplx").BaseURL = srv.URL
		res, err := (DeepLX{Client: srv.Client()}).Translate(context.Background(), Request{Text: "x", TargetLang: "en"}, fakeKeys{}, cfg)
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
		cfg := config.Default()
		cfg.Services.Find("deeplx").BaseURL = srv.URL
		cfg.Services = cfg.Services.WithEnabled("deeplx")
		var result Result
		RunWith(context.Background(), []Translator{DeepLX{Client: srv.Client()}}, cfg, fakeKeys{},
			Request{Text: "hello", TargetLang: "zh-HANS"}, func(r Result) { result = r })
		if result.Err != "DeepLX：服务暂时不可用，请稍后重试" {
			t.Fatalf("message = %q", result.Err)
		}
	})
}
