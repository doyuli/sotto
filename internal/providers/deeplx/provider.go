package deeplx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// DeepLX translates through a user-configured DeepLX-compatible HTTP endpoint.
type Provider struct {
	Client *http.Client // nil: the shared client with a 10s timeout
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "deeplx", Name: "DeepLX",
		Credentials: service.CredentialFields{
			{Name: "token", Label: "Token", Placeholder: "无鉴权可留空", Optional: true,
				Help: "推荐在此填写，将加密保存在系统密钥环并作为 Bearer Token 发送"},
		},
		Address: service.AddressField{
			Label: "接口地址", Placeholder: "http://127.0.0.1:1188/translate",
			Help:     "留空路径时默认补全 /translate，建议将密钥填在下方 Token 中",
			Required: true, Resolve: resolveEndpoint,
		},
		Note: "接口地址会明文保存在配置文件并随设置备份，请优先使用上方独立的 Token 字段",
	}
}

func (d Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	if strings.TrimSpace(conn.BaseURL) == "" {
		return service.Result{}, service.ErrNotConfigured
	}
	endpoint, err := resolveEndpoint(conn.BaseURL)
	if err != nil {
		return service.Result{}, usermessage.Explain(err, usermessage.Format("DeepLX", err))
	}
	target, ok := langcode.DeepLBase(req.TargetLang)
	if !ok {
		return service.Result{}, service.UnsupportedLanguage("DeepLX", req.TargetLang)
	}
	source := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if mapped, ok := langcode.DeepLBase(req.SourceLang); ok {
			source = mapped
		}
	}
	payload := map[string]string{
		"text":        req.Text,
		"source_lang": source,
		"target_lang": target,
	}
	token := strings.TrimSpace(conn.Credentials["token"])

	for attempt := 0; ; attempt++ {
		status, header, body, err := d.do(ctx, endpoint.String(), token, payload)
		if err != nil {
			return service.Result{}, err
		}
		switch {
		case status == http.StatusOK:
			return d.parse(body)
		case status == 429 || status == 529:
			if attempt >= 2 {
				return service.Result{}, fmt.Errorf("DeepLX: 请求过于频繁")
			}
			if err := httpx.WaitRetry(ctx, header); err != nil {
				return service.Result{}, err
			}
		case status == 401 || status == 403:
			return service.Result{}, service.ErrAuth
		default:
			return service.Result{}, httpx.StatusError("DeepLX", status)
		}
	}
}

func (d Provider) parse(body []byte) (service.Result, error) {
	var out struct {
		Code       int    `json:"code"`
		Data       string `json:"data"`
		SourceLang string `json:"source_lang"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("DeepLX: %w", err)
	}
	switch out.Code {
	case 0, http.StatusOK:
	case 401, 403:
		return service.Result{}, service.ErrAuth
	case 429, 529:
		return service.Result{}, fmt.Errorf("DeepLX: 请求过于频繁")
	default:
		return service.Result{}, httpx.StatusError("DeepLX", out.Code)
	}
	if strings.TrimSpace(out.Data) == "" {
		return service.Result{}, fmt.Errorf("DeepLX: 空响应")
	}
	return service.Result{
		Service:      "deeplx",
		Text:         out.Data,
		DetectedLang: detectedCodes[strings.ToUpper(strings.TrimSpace(out.SourceLang))],
	}, nil
}

func (d Provider) do(ctx context.Context, endpoint, token string, payload any) (int, http.Header, []byte, error) {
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

// resolveEndpoint resolves the DeepLX request URL, defaulting empty/root paths to /translate.
func resolveEndpoint(raw string) (*url.URL, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		return nil, usermessage.New("请填写 DeepLX 的接口地址")
	}
	u, err := httpx.ParseURL(base)
	if err != nil {
		return nil, err
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/translate"
		u.RawPath = ""
	}
	return u, nil
}

var detectedCodes = map[string]string{
	"EN": "en", "EN-US": "en", "EN-GB": "en",
	"ZH": "zh-HANS", "ZH-HANS": "zh-HANS", "ZH-HANT": "zh-HANS",
	"JA": "ja", "KO": "ko", "FR": "fr", "DE": "de",
	"RU": "ru", "ES": "es", "PT": "pt", "PT-BR": "pt", "PT-PT": "pt", "IT": "it",
}
