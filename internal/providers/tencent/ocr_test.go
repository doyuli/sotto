package tencent

import (
	"encoding/json"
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

		var body map[string]string
		if r.Host != "ocr.tencentcloudapi.com" || r.Header.Get("X-TC-Action") != "GeneralBasicOCR" || !strings.Contains(r.Header.Get("Authorization"), "/ocr/tc3_request") || json.NewDecoder(r.Body).Decode(&body) != nil || body["ImageBase64"] == "" {
			t.Fatal("bad Tencent request")
		}
		return testhttp.Response(200, `{"Response":{"TextDetections":[{"DetectedText":"Sotto","Polygon":[{"X":2,"Y":3},{"X":52,"Y":3},{"X":52,"Y":17},{"X":2,"Y":17}],"Confidence":98}]}}`), nil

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
