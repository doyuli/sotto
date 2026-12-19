package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/usermessage"
)

// ErrUsageUnsupported reports that a custom DeepL endpoint does not expose /v2/usage.
var ErrUsageUnsupported = errors.New("deepl usage unsupported")

// DeepL is the primary translation service. A free API key ends in ":fx"
// and switches the host on its own, so users cannot get it wrong.
type DeepL struct {
	Client *http.Client // nil: the shared client with a 10s timeout
	Host   string       // overrides the API host (tests)
}

func (DeepL) Name() string { return "deepl" }

func (DeepL) Available(k KeyStore, _ config.Settings) bool {
	return k.Get(keys.DeeplKey) != ""
}

func (d DeepL) Translate(ctx context.Context, req Request, k KeyStore, cfg config.Settings) (Result, error) {
	key := k.Get(keys.DeeplKey)
	if key == "" {
		return Result{}, ErrNotConfigured
	}
	endpoint, err := d.translateURL(key, cfg)
	if err != nil {
		return Result{}, usermessage.Explain(err, usermessage.Format("DeepL", err))
	}
	target, ok := mapLanguage("deepl", req.TargetLang)
	if !ok {
		return Result{}, unsupported("DeepL", req.TargetLang)
	}
	payload := map[string]any{
		"text":        []string{req.Text},
		"target_lang": target,
	}
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := deepLSourceLanguage(req.SourceLang); ok {
			payload["source_lang"] = src
		}
	}
	// 429 and 529 ask for a pause; Retry-After counts the seconds. 456 is
	// the quota running out, which is a stop condition, not a retry one.
	for attempt := 0; ; attempt++ {
		status, header, body, err := d.do(ctx, http.MethodPost, endpoint, key, payload)
		if err != nil {
			return Result{}, err
		}
		switch {
		case status == http.StatusOK:
			return d.parse(body)
		case status == 429 || status == 529:
			if attempt >= 2 {
				return Result{}, fmt.Errorf("DeepL: 请求过于频繁")
			}
			if err := waitRetry(ctx, header); err != nil {
				return Result{}, err
			}
		case status == 456:
			return Result{}, ErrQuota
		case status == 401 || status == 403:
			return Result{}, ErrAuth
		default:
			return Result{}, responseStatusError("DeepL", status)
		}
	}
}

func deepLSourceLanguage(code string) (string, bool) {
	// DeepL rejects regional target variants in source_lang.
	switch code {
	case "en":
		return "EN", true
	case "pt":
		return "PT", true
	case "zh-HANS":
		return "ZH", true
	default:
		return mapLanguage("deepl", code)
	}
}

// Usage reports this month's character count and limit using the default host.
func (d DeepL) Usage(ctx context.Context, key string) (used, limit int, err error) {
	return d.UsageWithSettings(ctx, key, config.Settings{})
}

// UsageWithSettings reports this month's character count and limit using any configured custom endpoint.
func (d DeepL) UsageWithSettings(ctx context.Context, key string, cfg config.Settings) (used, limit int, err error) {
	if key == "" {
		return 0, 0, ErrNotConfigured
	}
	endpoint, ok := d.usageURL(key, cfg)
	if !ok {
		return 0, 0, ErrUsageUnsupported
	}
	status, _, body, err := d.do(ctx, http.MethodGet, endpoint, key, nil)
	if err != nil {
		return 0, 0, err
	}
	if status != http.StatusOK {
		return 0, 0, responseStatusError("DeepL", status)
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

func (d DeepL) translateURL(key string, cfg config.Settings) (string, error) {
	if d.Host != "" {
		return d.Host + "/v2/translate", nil
	}
	svc := cfg.Services.Find("deepl")
	if svc == nil {
		svc = &config.Service{ID: "deepl"}
	}
	u, err := svc.DeepLEndpoint(!strings.HasSuffix(key, ":fx"))
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (d DeepL) usageURL(key string, cfg config.Settings) (string, bool) {
	if d.Host != "" {
		return d.Host + "/v2/usage", true
	}
	svc := cfg.Services.Find("deepl")
	if svc == nil {
		svc = &config.Service{ID: "deepl"}
	}
	u, ok := svc.DeepLUsageEndpoint(!strings.HasSuffix(key, ":fx"))
	if !ok {
		return "", false
	}
	return u.String(), true
}

func waitRetry(ctx context.Context, header http.Header) error {
	wait := time.Second
	if s := header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 30 {
			wait = time.Duration(n) * time.Second
		}
	}
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d DeepL) parse(body []byte) (Result, error) {
	var out struct {
		Translations []struct {
			Text                   string `json:"text"`
			DetectedSourceLanguage string `json:"detected_source_language"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Result{}, fmt.Errorf("DeepL: %w", err)
	}
	if len(out.Translations) == 0 {
		return Result{}, fmt.Errorf("DeepL: 空响应")
	}
	t := out.Translations[0]
	return Result{
		Service:      "deepl",
		Text:         t.Text,
		DetectedLang: fromDetected("deepl", t.DetectedSourceLanguage),
	}, nil
}

func (d DeepL) do(ctx context.Context, method, url, key string, payload any) (int, http.Header, []byte, error) {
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
	resp, err := d.client().Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, resp.Header, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, resp.Header, body, err
}

func (d DeepL) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return defaultClient
}

var defaultClient = &http.Client{Timeout: 10 * time.Second}
