package google

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
)

// googleEndpoint is the free, keyless translate endpoint browsers use. It
// rate limits and some networks cannot reach it, so Google is strictly
// best effort: no retries, a short timeout, and the bubble shows whatever
// failure came.
const googleEndpoint = "https://translate.googleapis.com/translate_a/single"

// Google translates through the keyless endpoint.
type Provider struct {
	Client   *http.Client // nil: the shared client
	Endpoint string       // overrides the endpoint (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "google", Name: "Google",
		Description: "内置 Google 翻译服务，无需配置凭证，打开左侧开关即可启用",
	}
}

func (g Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	target, ok := codes[req.TargetLang]
	if !ok {
		return service.Result{}, service.UnsupportedLanguage("Google", req.TargetLang)
	}
	source := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := codes[req.SourceLang]; ok {
			source = src
		}
	}
	endpoint := g.Endpoint
	if endpoint == "" {
		endpoint = googleEndpoint
	}
	// Best effort: a hard 5s ceiling, no retry.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u := endpoint + "?client=gtx&dt=t" +
		"&sl=" + url.QueryEscape(source) +
		"&tl=" + url.QueryEscape(target) +
		"&q=" + url.QueryEscape(req.Text)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return service.Result{}, err
	}
	resp, err := httpx.Client(g.Client).Do(httpReq)
	if err != nil {
		return service.Result{}, fmt.Errorf("Google: 网络不可达（可能需要代理）")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, httpx.StatusError("Google", resp.StatusCode)
	}
	body, err := httpx.ReadResponse(resp.Body)
	if err != nil {
		return service.Result{}, err
	}
	// The reply is an untyped nested array: [[["你好","Hello",...]],...,"en",...]
	var data []any
	if err := json.Unmarshal(body, &data); err != nil {
		return service.Result{}, fmt.Errorf("Google: %w", err)
	}
	if len(data) == 0 {
		return service.Result{}, fmt.Errorf("Google: 空响应")
	}
	var b strings.Builder
	if segments, ok := data[0].([]any); ok {
		for _, seg := range segments {
			parts, ok := seg.([]any)
			if !ok || len(parts) == 0 {
				continue
			}
			if text, ok := parts[0].(string); ok {
				b.WriteString(text)
			}
		}
	}
	text := b.String()
	if text == "" {
		return service.Result{}, fmt.Errorf("Google: 空响应")
	}
	detected := ""
	if len(data) > 2 {
		if code, ok := data[2].(string); ok {
			detected = detectedCodes[code]
		}
	}
	return service.Result{Service: "google", Text: text, DetectedLang: detected}, nil
}

var codes = map[string]string{
	"zh-HANS": "zh-CN",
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
	"zh-CN": "zh-HANS", "en": "en", "ja": "ja", "ko": "ko",
	"fr": "fr", "de": "de", "ru": "ru", "es": "es",
	"pt": "pt", "it": "it",
}
