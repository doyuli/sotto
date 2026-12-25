package aliyun

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestACS3Signature(t *testing.T) {
	// Escaping the form twice or dropping the blank query line changes the signature.
	const form = "FormatType=text&Scene=general&SourceLanguage=auto&SourceText=hello+%26+%2B&TargetLanguage=zh"
	r, err := http.NewRequest(http.MethodPost, "https://mt.aliyuncs.com/", strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	sign(r, form, service.Credentials{"id": "example", "secret": "secret"}, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), "fixture")
	const want = "ACS3-HMAC-SHA256 Credential=example,SignedHeaders=content-type;host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version,Signature=6fa49d7d35aa38d0d36ab8b2924e4d81e2d158d2181109d3d15d4dc98dc0c54c"
	if got := r.Header.Get("Authorization"); got != want {
		t.Fatalf("signature = %s", got)
	}
}

func TestMalformedResponseIsReportedAsFormatError(t *testing.T) {
	client := &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
		return testhttp.Response(http.StatusOK, `{`), nil
	})}
	provider := Provider{Client: client}
	conn := service.Connection{Credentials: service.Credentials{"id": "id", "secret": "secret"}}
	_, err := provider.Translate(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, conn)
	if err == nil || !strings.Contains(err.Error(), "阿里云翻译") {
		t.Fatalf("error = %v, want provider context", err)
	}
}
