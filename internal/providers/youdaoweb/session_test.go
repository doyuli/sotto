package youdaoweb

import (
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"sotto/internal/service"
)

func TestYoudaoWebUsesTranslationSession(t *testing.T) {
	// The web translator needs a session cookie even when translating a single word.
	const sentencePayload = "7_oMt60L0Y8PJjRgmb-maw4Ov3_wYA1iW3FmYQXbCbbhWSdj1joHVLj-FV-jvXzCG7TV7OkHdf5il4qxVkw7xPNBHDHDD1oFdd5QSx0nj_K8H7IKzNhpI-p2Y5lLCNFDFNEjoNPkjN4mXEMEYKTzkMBOIExugOIt9G55IOjNLZs="
	const wordPayload = "7_oMt60L0Y8PJjRgmb-maw4Ov3_wYA1iW3FmYQXbCbYQIuNShpD6Kvxq_Hb_GJStKH7VMRwpZvEaxmE-Xp7M-48jQscaIFQAWLoAq3RrUqg="
	const sentenceTranslation = "你好，世界。\n这是一次测试。"
	const wordTranslation = "古典的"
	sentence := translationChunk{"Hello world.\nThis is a test.", sentencePayload, sentenceTranslation}
	word := translationChunk{"classical", wordPayload, wordTranslation}
	for _, tc := range []struct {
		name            string
		translationOnly bool
		chunks          []translationChunk
	}{
		{"sentence", false, []translationChunk{sentence}},
		{"word with translation only", true, []translationChunk{word}},
		// A Latin letter beside an unrecognized script used to trigger dictionary lookup.
		{"mixed scripts", false, []translationChunk{{"helloक", wordPayload, wordTranslation}}},
		{"shared session across chunks", true, []translationChunk{sentence, word}},
	} {
		t.Run(tc.name, func(t *testing.T) { testTranslationSession(t, tc.translationOnly, tc.chunks) })
	}
}

type translationChunk struct{ text, payload, want string }

func testTranslationSession(t *testing.T, translationOnly bool, chunks []translationChunk) {
	t.Helper()
	payloads := make(map[string]string)
	for _, chunk := range chunks {
		payloads[chunk.text] = chunk.payload
	}
	var homeRequests, keyRequests atomic.Int32
	checkSign := func(values url.Values, keyID, key string) {
		t.Helper()
		time := values.Get("mysticTime")
		want := fmt.Sprintf("%x", md5.Sum([]byte("client=fanyideskweb&mysticTime="+time+"&product=webfanyi&key="+key)))
		if time == "" || values.Get("keyid") != keyID || values.Get("sign") != want {
			t.Errorf("invalid %s request signature", keyID)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			homeRequests.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "OUTFOX_SEARCH_USER_ID", Value: "test-session", Path: "/"})
			return
		}
		cookie, err := r.Cookie("OUTFOX_SEARCH_USER_ID")
		if err != nil || cookie.Value != "test-session" {
			t.Error("web request missing session cookie")
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		switch {
		case r.URL.Path == "/webtranslate/key" && r.Method == http.MethodGet:
			keyRequests.Add(1)
			checkSign(r.URL.Query(), "webfanyi-key-getter", "asdjnjfenknafdfsdfsd")
			fmt.Fprint(w, `{"code":0,"data":{"secretKey":"test-key","aesKey":"response-key","aesIv":"response-iv"}}`)
		case r.URL.Path == "/webtranslate" && r.Method == http.MethodPost:
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			checkSign(r.PostForm, "webfanyi", "test-key")
			for name, want := range map[string]string{"from": "auto", "to": "zh-CHS", "dictResult": "false"} {
				if got := r.PostForm.Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			payload, ok := payloads[r.PostForm.Get("i")]
			if !ok {
				t.Error("unexpected input sent for translation")
				http.Error(w, "unexpected source", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, payload)
		default:
			t.Errorf("unexpected translation request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	y := Provider{Client: srv.Client(), Endpoint: srv.URL, Homepage: srv.URL}
	for run := int32(1); run <= 2; run++ {
		var translator service.Translator = y
		if len(chunks) > 1 {
			translator = y.ForRun()
		}
		for _, chunk := range chunks {
			req := service.Request{Text: chunk.text, SourceLang: "auto", TargetLang: "zh-HANS", TranslationOnly: translationOnly}
			got, err := translator.Translate(t.Context(), req, service.Connection{})
			want := service.Result{Service: "youdaoweb", Text: chunk.want, DetectedLang: "en"}
			if err != nil || got != want {
				t.Fatalf("translation = %+v, err = %v, want %+v", got, err, want)
			}
		}
		if home, keys := homeRequests.Load(), keyRequests.Load(); home != run || keys != run {
			t.Fatalf("after run %d, homepage = %d and key = %d, want one of each per run", run, home, keys)
		}
	}
}
