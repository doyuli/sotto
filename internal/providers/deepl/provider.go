package deepl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// ErrUsageUnsupported reports that a custom DeepL endpoint does not expose /v2/usage.
var ErrUsageUnsupported = errors.New("deepl usage unsupported")

// A free API key ends in ":fx" and selects the free host automatically.
type Provider struct {
	Client *http.Client // nil: the shared client with a 10s timeout
	Host   string       // overrides the API host (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "deepl", Name: "DeepL", Languages: &languageCodes,
		Credentials: service.CredentialFields{
			{Name: "key", Label: "API Key", Placeholder: "免费版以 :fx 结尾"},
		},
		Console: "https://www.deepl.com/zh/pro-api",
		Address: service.AddressField{
			Label: "Base URL", Placeholder: "https://api-free.deepl.com",
			Help:             "留空使用 DeepL 官方接口，支持填写代理域名或完整接口地址",
			AfterCredentials: true,
			Resolve:          func(raw string) (*url.URL, error) { return translateEndpoint(raw, false) },
		},
	}
}

func (d Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	key := conn.Credentials["key"]
	if !d.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	endpoint, err := d.translateURL(key, conn.BaseURL)
	if err != nil {
		return service.Result{}, usermessage.Explain(err, usermessage.Format("DeepL", err))
	}
	source, target, ok := languageCodes.Resolve(req.SourceLang, req.TargetLang)
	if !ok {
		return service.Result{}, fmt.Errorf("DeepL: %q -> %q: %w", req.SourceLang, req.TargetLang, service.ErrUnsupportedDirection)
	}
	payload := map[string]any{
		"text":        []string{req.Text},
		"target_lang": target,
	}
	if source != "" {
		payload["source_lang"] = source
	}
	// 429 and 529 ask for a pause; Retry-After counts the seconds. 456 is
	// the quota running out, which is a stop condition, not a retry one.
	for attempt := 0; ; attempt++ {
		status, header, body, err := d.do(ctx, http.MethodPost, endpoint, key, payload)
		if err != nil {
			return service.Result{}, err
		}
		switch {
		case status == http.StatusOK:
			return d.parse(body)
		case status == 429 || status == 529:
			if attempt >= 2 {
				return service.Result{}, fmt.Errorf("DeepL: 请求过于频繁")
			}
			if err := httpx.WaitRetry(ctx, header); err != nil {
				return service.Result{}, err
			}
		case status == 456:
			return service.Result{}, service.ErrQuota
		case status == 401 || status == 403:
			return service.Result{}, service.ErrAuth
		default:
			return service.Result{}, httpx.StatusError("DeepL", status)
		}
	}
}

// Usage reports this month's character count and limit using any configured custom endpoint.
func (d Provider) Usage(ctx context.Context, key, baseURL string) (used, limit int, err error) {
	if key == "" {
		return 0, 0, service.ErrNotConfigured
	}
	endpoint, ok := d.usageURL(key, baseURL)
	if !ok {
		return 0, 0, ErrUsageUnsupported
	}
	status, _, body, err := d.do(ctx, http.MethodGet, endpoint, key, nil)
	if err != nil {
		return 0, 0, err
	}
	if status != http.StatusOK {
		return 0, 0, httpx.StatusError("DeepL", status)
	}
	var out struct {
		CharacterCount int `json:"character_count"`
		CharacterLimit int `json:"character_limit"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, 0, fmt.Errorf("DeepL: %w", err)
	}
	return out.CharacterCount, out.CharacterLimit, nil
}

func (d Provider) translateURL(key, baseURL string) (string, error) {
	if d.Host != "" {
		return d.Host + "/v2/translate", nil
	}
	u, err := translateEndpoint(baseURL, !strings.HasSuffix(key, ":fx"))
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (d Provider) usageURL(key, baseURL string) (string, bool) {
	if d.Host != "" {
		return d.Host + "/v2/usage", true
	}
	u, ok := UsageEndpoint(baseURL, !strings.HasSuffix(key, ":fx"))
	if !ok {
		return "", false
	}
	return u.String(), true
}

func (d Provider) parse(body []byte) (service.Result, error) {
	var out struct {
		Translations []struct {
			Text                   string `json:"text"`
			DetectedSourceLanguage string `json:"detected_source_language"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("DeepL: %w", err)
	}
	if len(out.Translations) == 0 {
		return service.Result{}, fmt.Errorf("DeepL: 空响应")
	}
	t := out.Translations[0]
	return service.Result{
		Service:      "deepl",
		Text:         t.Text,
		DetectedLang: detectedCodes[t.DetectedSourceLanguage],
	}, nil
}

func (d Provider) do(ctx context.Context, method, url, key string, payload any) (int, http.Header, []byte, error) {
	var rd io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, nil, err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+key)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpx.Client(d.Client).Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, resp.Header, nil, nil
	}
	body, err := httpx.ReadResponse(resp.Body)
	return resp.StatusCode, resp.Header, body, err
}

// translateEndpoint resolves the DeepL translate endpoint, falling back to the
// official free or pro host when BaseURL is empty.
func translateEndpoint(raw string, pro bool) (*url.URL, error) {
	u, _, err := resolveEndpoint(raw, pro, false)
	return u, err
}

// UsageEndpoint resolves the DeepL usage endpoint when the configured
// BaseURL uses the official host or a /v2-compatible path.
func UsageEndpoint(raw string, pro bool) (*url.URL, bool) {
	u, ok, err := resolveEndpoint(raw, pro, true)
	if err != nil || !ok {
		return nil, false
	}
	return u, true
}

func resolveEndpoint(raw string, pro, usage bool) (*url.URL, bool, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		host := "https://api-free.deepl.com"
		if pro {
			host = "https://api.deepl.com"
		}
		u, err := url.Parse(host)
		if err != nil {
			return nil, false, err
		}
		u.Path = "/v2/translate"
		if usage {
			u.Path = "/v2/usage"
		}
		return u, true, nil
	}
	u, err := httpx.ParseURL(base)
	if err != nil {
		return nil, false, err
	}
	// Keep custom proxy paths verbatim, including percent-encoded segments and slashes.
	escapedPath, trailingSlash := strings.CutSuffix(u.EscapedPath(), "/")
	trimmedPath := u.Path
	if trailingSlash {
		trimmedPath = strings.TrimSuffix(trimmedPath, "/")
	}
	switch {
	case escapedPath == "":
		u.Path = "/v2/translate"
		if usage {
			u.Path = "/v2/usage"
		}
		u.RawPath = ""
		return u, true, nil
	case strings.HasSuffix(escapedPath, "/v2"):
		suffix := "/translate"
		if usage {
			suffix = "/usage"
		}
		u.Path = trimmedPath + suffix
		u.RawPath = escapedPath + suffix
		return u, true, nil
	case strings.HasSuffix(escapedPath, "/v2/translate"):
		if usage {
			u.Path = strings.TrimSuffix(trimmedPath, "/translate") + "/usage"
			u.RawPath = strings.TrimSuffix(escapedPath, "/translate") + "/usage"
		} else {
			u.Path = trimmedPath
			u.RawPath = escapedPath
		}
		return u, true, nil
	default:
		if usage {
			return nil, false, nil
		}
		return u, false, nil
	}
}

var languageCodes = service.LanguageCodes{
	Source: langcode.DeepLBase(""),
	Target: map[string]string{
		"zh-HANS": "ZH-HANS",
		"en":      "EN-US",
		"ja":      "JA",
		"ko":      "KO",
		"fr":      "FR",
		"de":      "DE",
		"ru":      "RU",
		"es":      "ES",
		"pt":      "PT-BR",
		"it":      "IT",
	},
}

var detectedCodes = map[string]string{
	"EN": "en", "EN-US": "en", "EN-GB": "en",
	"ZH": "zh-HANS", "ZH-HANS": "zh-HANS",
	"JA": "ja", "KO": "ko", "FR": "fr", "DE": "de",
	"RU": "ru", "ES": "es", "PT": "pt", "IT": "it",
}
