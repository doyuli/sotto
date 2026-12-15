package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/config"
	"sotto/internal/keys"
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
type Tencent struct {
	Client   *http.Client     // nil: the shared client
	Endpoint string           // overrides the API endpoint (tests)
	Now      func() time.Time // overrides the clock (tests)
}

func (Tencent) Name() string { return "tencent" }

func (Tencent) Available(k KeyStore, _ config.Settings) bool {
	return k.Get(keys.TencentSecretID) != "" && k.Get(keys.TencentSecretKey) != ""
}

func (t Tencent) Translate(ctx context.Context, req Request, k KeyStore, _ config.Settings) (Result, error) {
	id, secret := k.Get(keys.TencentSecretID), k.Get(keys.TencentSecretKey)
	if id == "" || secret == "" {
		return Result{}, ErrNotConfigured
	}
	target, ok := mapLanguage("tencent", req.TargetLang)
	if !ok {
		return Result{}, unsupported("腾讯云", req.TargetLang)
	}
	from := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := mapLanguage("tencent", req.SourceLang); ok {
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
		return Result{}, err
	}
	endpoint := t.Endpoint
	if endpoint == "" {
		endpoint = tencentEndpoint
	}
	now := t.now()
	auth := cloudsign.TC3Authorization(id, secret, tencentService, tencentHost(endpoint), tencentAction, payload, now)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("X-TC-Action", tencentAction)
	httpReq.Header.Set("X-TC-Version", tencentVersion)
	httpReq.Header.Set("X-TC-Region", tencentRegion)
	httpReq.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
	httpReq.Header.Set("Authorization", auth)
	resp, err := t.client().Do(httpReq)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
		return Result{}, tencentError(e.Code, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, responseStatusError("腾讯云", resp.StatusCode)
	}
	if err != nil {
		return Result{}, fmt.Errorf("腾讯云: %w", err)
	}
	if out.Response.Translation == "" {
		return Result{}, fmt.Errorf("腾讯云: 空响应")
	}
	return Result{
		Service:      "tencent",
		Text:         out.Response.Translation,
		DetectedLang: fromDetected("tencent", out.Response.Source),
	}, nil
}

// tencentError maps the API's error codes; the family prefixes carry the
// part users can act on.
func tencentError(code string, status int) error {
	switch {
	case strings.HasPrefix(code, "AuthFailure"), strings.HasPrefix(code, "UnauthorizedOperation"):
		return ErrAuth
	case strings.HasPrefix(code, "LimitExceeded"), strings.HasPrefix(code, "RequestLimitExceeded"):
		return fmt.Errorf("腾讯云: 请求过于频繁")
	case status != http.StatusOK:
		return responseStatusError("腾讯云", status)
	default:
		return responseCodeError("腾讯云", code)
	}
}

// tencentHost extracts the Host header's value from the endpoint URL.
func tencentHost(endpoint string) string {
	return strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
}

func (t Tencent) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t Tencent) client() *http.Client {
	if t.Client != nil {
		return t.Client
	}
	return defaultClient
}
