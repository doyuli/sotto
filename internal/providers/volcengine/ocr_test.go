package volcengine

import (
	"net/http"
	"strings"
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

		if r.Host != "visual.volcengineapi.com" || r.URL.Query().Get("Action") != "OCRNormal" || !strings.Contains(r.Header.Get("Authorization"), "/cv/request") || r.FormValue("image_base64") == "" {
			t.Fatal("bad Volcengine request")
		}
		return testhttp.Response(200, `{"code":10000,"data":{"line_texts":["Sotto"],"line_probs":[0.98],"line_rects":[{"x":2,"y":3,"width":50,"height":14}]}}`), nil
	})}
	conn := recognition.Connection{Client: client, Credentials: service.Credentials{"access": "account", "secret": "secret"}}
	got, err := OCR().Recognize(t.Context(), recognition.Request{PNG: "image"}, conn)
	if err != nil || got.PreserveLayout || len(got.Lines) != 1 || got.Lines[0].Text != "Sotto" || calls != 1 {
		t.Fatalf("layout: %+v err=%v calls=%d", got, err, calls)
	}
	l := got.Lines[0]
	if !l.HasScore || l.Score != 0.98 || l.Quad[2].X != 52 || l.Quad[2].Y != 17 {
		t.Fatalf("bad geometry or score: %+v", l)
	}
}
