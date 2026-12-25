package google

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"sotto/internal/service"
)

func TestGoogleTranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("client"); got != "gtx" {
			t.Errorf("client = %q", got)
		}
		if got := q.Get("tl"); got != "zh-CN" {
			t.Errorf("tl = %q, want zh-CN", got)
		}
		if got := q.Get("sl"); got != "auto" {
			t.Errorf("sl = %q, want auto", got)
		}
		if got := q.Get("q"); got != "hello world" {
			t.Errorf("q = %q", got)
		}
		fmt.Fprint(w, `[[["你好","hello",null,null,10],["世界","world",null,null,10]],null,"en",null,null,null,null]`)
	}))
	t.Cleanup(srv.Close)
	g := Provider{Client: srv.Client(), Endpoint: srv.URL + "/translate_a/single"}
	res, err := g.Translate(context.Background(), service.Request{Text: "hello world", TargetLang: "zh-HANS"}, service.Connection{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好世界" {
		t.Errorf("text = %q", res.Text)
	}
	if res.DetectedLang != "en" {
		t.Errorf("detected = %q", res.DetectedLang)
	}
}

func TestLanguageMapping(t *testing.T) {
	for _, code := range []string{"zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"} {
		if _, to, ok := languageCodes.Resolve("auto", code); !ok || to == "" {
			t.Errorf("missing code for %s", code)
		}
	}
	if _, got, _ := languageCodes.Resolve("auto", "zh-HANS"); got != "zh-CN" {
		t.Errorf("mapped code = %q", got)
	}
	for code, want := range map[string]string{"zh-CN": "zh-HANS"} {
		if got := detectedCodes[code]; got != want {
			t.Errorf("detected %q = %q, want %q", code, got, want)
		}
	}
}
