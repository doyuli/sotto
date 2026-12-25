package tencent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
)

// The Tencent Cloud Machine Translation (TMT) endpoint. Every request
// needs the TC3-HMAC-SHA256 signature, which covers the action and the
// payload, so each one is signed fresh.
const (
	tencentEndpoint = "https://tmt.tencentcloudapi.com"
	tencentService  = "tmt"
	tencentVersion  = "2018-03-21"
	tencentRegion   = "ap-guangzhou"
	tencentAction   = "TextTranslate"
)

// Tencent is the Tencent Cloud translation service: five million
// characters a month free, credentials are a SecretId/SecretKey pair
// from the access-management console.
type Provider struct {
	Client   *http.Client     // nil: the shared client
	Endpoint string           // overrides the API endpoint (tests)
	Now      func() time.Time // overrides the clock (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "tencent", Name: "腾讯云",
		Credentials: service.CredentialFields{
			{Name: "secretid", Label: "SecretId", Placeholder: "AKID…"},
			{Name: "secretkey", Label: "SecretKey", Placeholder: "控制台密钥"},
		},
		Console: "https://console.cloud.tencent.com/cam/capi",
	}
}

func (t Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	id, secret := conn.Credentials["secretid"], conn.Credentials["secretkey"]
	if !t.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	target, ok := codes[req.TargetLang]
	if !ok {
		return service.Result{}, service.UnsupportedLanguage("腾讯云", req.TargetLang)
	}
	from := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := codes[req.SourceLang]; ok {
			from = src
		}
	}
	payload, err := json.Marshal(map[string]any{
		"Source":    from,
		"Target":    target,
		"ProjectId": 0,
		"Text":      req.Text,
	})
	if err != nil {
		return service.Result{}, err
	}
	endpoint := t.Endpoint
	if endpoint == "" {
		endpoint = tencentEndpoint
	}
	now := t.now()
	auth := cloudsign.TC3Authorization(id, secret, tencentService, tencentHost(endpoint), tencentAction, payload, now)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return service.Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("X-TC-Action", tencentAction)
	httpReq.Header.Set("X-TC-Version", tencentVersion)
	httpReq.Header.Set("X-TC-Region", tencentRegion)
	httpReq.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
	httpReq.Header.Set("Authorization", auth)
	resp, err := httpx.Client(t.Client).Do(httpReq)
	if err != nil {
		return service.Result{}, err
	}
	defer resp.Body.Close()
	body, err := httpx.ReadResponse(resp.Body)
	var out struct {
		Response struct {
			Translation string `json:"Translation"`
			Source      string `json:"Source"`
			Target      string `json:"Target"`
			Error       *struct {
				Code string `json:"Code"`
			} `json:"Error"`
		} `json:"Response"`
	}
	if err == nil {
		err = json.Unmarshal(body, &out)
	}
	if e := out.Response.Error; err == nil && e != nil {
		return service.Result{}, tencentError(e.Code, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, httpx.StatusError("腾讯云", resp.StatusCode)
	}
	if err != nil {
		return service.Result{}, fmt.Errorf("腾讯云: %w", err)
	}
	if out.Response.Translation == "" {
		return service.Result{}, fmt.Errorf("腾讯云: 空响应")
	}
	return service.Result{
		Service:      "tencent",
		Text:         out.Response.Translation,
		DetectedLang: detectedCodes[out.Response.Source],
	}, nil
}

// tencentError maps the API's error codes; the family prefixes carry the
// part users can act on.
func tencentError(code string, status int) error {
	switch {
	case code == "UnsupportedOperation.UnsupportedLanguage" || code == "UnsupportedOperation.UnsupportedSourceLanguage" || code == "UnsupportedOperation.UnSupportedTargetLanguage":
		return service.ErrUnsupportedDirection
	case strings.HasPrefix(code, "AuthFailure"), strings.HasPrefix(code, "UnauthorizedOperation"):
		return service.ErrAuth
	case strings.HasPrefix(code, "LimitExceeded"), strings.HasPrefix(code, "RequestLimitExceeded"):
		return fmt.Errorf("腾讯云: 请求过于频繁")
	case status != http.StatusOK:
		return httpx.StatusError("腾讯云", status)
	default:
		return httpx.CodeError("腾讯云", code)
	}
}

// tencentHost extracts the Host header's value from the endpoint URL.
func tencentHost(endpoint string) string {
	return strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
}

func (t Provider) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

var codes = map[string]string{
	"zh-HANS": "zh",
	"en":      "en",
	"ja":      "ja",
	"ko":      "ko",
	"fr":      "fr",
	"de":      "de",
	"ru":      "ru",
	"es":      "es",
	"pt":      "pt",
	"it":      "it",
}

var detectedCodes = map[string]string{
	"zh": "zh-HANS", "zh-TW": "zh-HANS", "en": "en", "ja": "ja",
	"ko": "ko", "fr": "fr", "de": "de", "ru": "ru",
	"es": "es", "pt": "pt", "it": "it",
}
