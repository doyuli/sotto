package baidu

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"sotto/internal/service"
)

func TestBaiduSign(t *testing.T) {
	// sign = md5(appid + q + salt + secret), lower case hex; the digest is
	// the input's, verified against an independent md5sum.
	got := baiduSign("2015083000000001", "apple", "1435660288", "secret")
	want := "bc83860fcf143d9109ee1e0296d03e5d"
	if got != want {
		t.Errorf("sign = %q, want %q", got, want)
	}
}

func TestBaiduTranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("bad form: %v", err)
		}
		if got := r.PostForm.Get("to"); got != "zh" {
			t.Errorf("to = %q, want zh", got)
		}
		if got := r.PostForm.Get("from"); got != "auto" {
			t.Errorf("from = %q, want auto", got)
		}
		if got := r.PostForm.Get("appid"); got != "appid-1" {
			t.Errorf("appid = %q", got)
		}
		if got := r.PostForm.Get("sign"); got != baiduSign("appid-1", r.PostForm.Get("q"), r.PostForm.Get("salt"), "secret-1") {
			t.Errorf("sign = %q, want the MD5 signature", got)
		}
		fmt.Fprint(w, `{"from":"en","to":"zh","trans_result":[{"src":"hello","dst":"你好"},{"src":"world","dst":"世界"}]}`)
	}))
	t.Cleanup(srv.Close)
	b := Provider{Client: srv.Client(), Endpoint: srv.URL}
	res, err := b.Translate(context.Background(), service.Request{Text: "hello\nworld", TargetLang: "zh-HANS"}, service.Connection{Credentials: service.Credentials{"appid": "appid-1", "key": "secret-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好\n世界" {
		t.Errorf("text = %q", res.Text)
	}
	if res.DetectedLang != "en" {
		t.Errorf("detected = %q, want en", res.DetectedLang)
	}
}

func TestBaiduErrors(t *testing.T) {
	tests := []struct {
		code    string
		wantErr error
	}{
		{"52001", context.DeadlineExceeded},
		{"54001", service.ErrAuth},
		{"58002", service.ErrAccess},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"error_code":"%s","error_msg":"x"}`, tt.code)
		}))
		b := Provider{Client: srv.Client(), Endpoint: srv.URL}
		_, err := b.Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{Credentials: service.Credentials{"appid": "a", "key": "s"}})
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("code %s: err = %v, want %v", tt.code, err, tt.wantErr)
		}
		srv.Close()
	}
}

func TestLanguageMapping(t *testing.T) {
	for _, code := range []string{"zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"} {
		if _, to, ok := languageCodes.Resolve("auto", code); !ok || to == "" {
			t.Errorf("missing code for %s", code)
		}
	}
	if _, got, _ := languageCodes.Resolve("auto", "ja"); got != "jp" {
		t.Errorf("mapped code = %q", got)
	}
	for code, want := range map[string]string{"jp": "ja"} {
		if got := detectedCodes[code]; got != want {
			t.Errorf("detected %q = %q, want %q", code, got, want)
		}
	}
}
