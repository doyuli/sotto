package baidu

import (
	"errors"
	"net/http"
	"testing"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

func TestCloudOCR(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" {
			t.Fatal("expected POST")
		}

		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Host != "aip.baidubce.com" {
			t.Fatal("invalid Baidu host")
		}
		if calls == 1 {
			if r.URL.Path != "/oauth/2.0/token" || r.PostForm.Get("client_secret") != "secret" || r.URL.RawQuery != "" {
				t.Fatal("OAuth credentials should be in the body")
			}
			return testhttp.Response(200, `{"access_token":"a+b"}`), nil
		}
		if r.URL.Path != "/rest/2.0/ocr/v1/general" || r.URL.Query().Get("access_token") != "a+b" || r.PostForm.Get("image") == "" {
			t.Fatal("bad Baidu request")
		}
		return testhttp.Response(200, `{"words_result":[{"words":"Sotto","location":{"left":2,"top":3,"width":50,"height":14},"probability":{"average":0.98}}]}`), nil

	})}
	conn := recognition.Connection{Client: client, Credentials: service.Credentials{"access": "account", "secret": "secret"}}
	got, err := OCR().Recognize(t.Context(), recognition.Request{PNG: "image"}, conn)
	if err != nil || got.PreserveLayout || len(got.Lines) != 1 || got.Lines[0].Text != "Sotto" || calls != 2 {
		t.Fatalf("layout: %+v err=%v calls=%d", got, err, calls)
	}
	l := got.Lines[0]
	if !l.HasScore || l.Score != 0.98 || l.Quad[2].X != 52 || l.Quad[2].Y != 17 {
		t.Fatalf("bad geometry or score: %+v", l)
	}
}

// A 400 means bad credentials only during the token exchange.
func TestOCRBadRequestDependsOnOperation(t *testing.T) {
	for _, tc := range []struct {
		token bool
		want  error
	}{{false, recognition.ErrAuth}, {true, recognition.ErrResponse}} {
		client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
			if tc.token && r.URL.Path == "/oauth/2.0/token" {
				return testhttp.Response(200, `{"access_token":"fixture"}`), nil
			}
			return testhttp.Response(400, "sensitive upstream details"), nil
		})}
		_, err := OCR().Recognize(t.Context(), recognition.Request{PNG: "image"}, recognition.Connection{Client: client})
		if !errors.Is(err, tc.want) || err.Error() != tc.want.Error() {
			t.Fatalf("token=%v, got %v", tc.token, err)
		}
	}
}
