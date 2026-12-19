package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/usermessage"
)

// DeepLX translates through a user-configured DeepLX-compatible HTTP endpoint.
type DeepLX struct {
	Client *http.Client // nil: the shared client with a 10s timeout
}

func (DeepLX) Name() string { return "deeplx" }

func (DeepLX) Available(_ KeyStore, cfg config.Settings) bool {
	svc := cfg.Services.Find("deeplx")
	if svc == nil {
		return false
	}
	_, err := svc.DeepLXEndpoint()
	return err == nil
}

func (d DeepLX) Translate(ctx context.Context, req Request, k KeyStore, cfg config.Settings) (Result, error) {
	svc := cfg.Services.Find("deeplx")
	if svc == nil || strings.TrimSpace(svc.BaseURL) == "" {
		return Result{}, ErrNotConfigured
	}
	endpoint, err := svc.DeepLXEndpoint()
	if err != nil {
		return Result{}, usermessage.Explain(err, usermessage.Format("DeepLX", err))
	}
	target, ok := mapLanguage("deeplx", req.TargetLang)
	if !ok {
		return Result{}, unsupported("DeepLX", req.TargetLang)
	}
	source := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if mapped, ok := deepLSourceLanguage(req.SourceLang); ok {
			source = mapped
		}
	}
	payload := map[string]string{
		"text":        req.Text,
		"source_lang": source,
		"target_lang": target,
	}
	token := strings.TrimSpace(k.Get(keys.DeeplxToken))

	for attempt := 0; ; attempt++ {
		status, header, body, err := d.do(ctx, endpoint.String(), token, payload)
		if err != nil {
			return Result{}, err
		}
		switch {
		case status == http.StatusOK:
			return d.parse(body)
		case status == 429 || status == 529:
			if attempt >= 2 {
				return Result{}, fmt.Errorf("DeepLX: 请求过于频繁")
			}
			if err := waitRetry(ctx, header); err != nil {
				return Result{}, err
			}
		case status == 401 || status == 403:
			return Result{}, ErrAuth
		default:
			return Result{}, responseStatusError("DeepLX", status)
		}
	}
}

func (d DeepLX) parse(body []byte) (Result, error) {
	var out struct {
		Code       int    `json:"code"`
		Data       string `json:"data"`
		SourceLang string `json:"source_lang"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Result{}, fmt.Errorf("DeepLX: %w", err)
	}
	switch out.Code {
	case 0, http.StatusOK:
	case 401, 403:
		return Result{}, ErrAuth
	case 429, 529:
		return Result{}, fmt.Errorf("DeepLX: 请求过于频繁")
	default:
		return Result{}, responseStatusError("DeepLX", out.Code)
	}
	if strings.TrimSpace(out.Data) == "" {
		return Result{}, fmt.Errorf("DeepLX: 空响应")
	}
	return Result{
		Service:      "deeplx",
		Text:         out.Data,
		DetectedLang: fromDetected("deeplx", strings.ToUpper(strings.TrimSpace(out.SourceLang))),
	}, nil
}

func (d DeepLX) do(ctx context.Context, endpoint, token string, payload any) (int, http.Header, []byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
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

func (d DeepLX) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return defaultClient
}
