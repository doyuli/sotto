package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
)

// azureEndpoint is the Translator v3 endpoint. Regional resources also
// send their region header; global ones work without it.
const azureEndpoint = "https://api.cognitive.microsofttranslator.com"

// Azure is the Microsoft Translator service: two million characters a
// month free, credentials a subscription key plus the resource's region.
type Provider struct {
	Client   *http.Client // nil: the shared client
	Endpoint string       // overrides the API endpoint (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "azure", Name: "微软翻译", Languages: &languageCodes,
		Credentials: service.CredentialFields{
			{Name: "key", Label: "订阅密钥", Placeholder: "Key 1 或 Key 2"},
			{Name: "region", Label: "区域", Placeholder: "如 eastasia", Optional: true,
				Help: "全局资源请留空"},
		},
		Console: "https://portal.azure.com/#create/Microsoft.CognitiveServicesTextTranslation",
	}
}

func (a Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	key := conn.Credentials["key"]
	if !a.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	source, target, ok := languageCodes.Resolve(req.SourceLang, req.TargetLang)
	if !ok {
		return service.Result{}, service.ErrUnsupportedDirection
	}
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = azureEndpoint
	}
	q := url.Values{"api-version": {"3.0"}, "to": {target}}
	if source != "" {
		q.Set("from", source)
	}
	payload, err := json.Marshal([]map[string]string{{"Text": req.Text}})
	if err != nil {
		return service.Result{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/translate?"+q.Encode(), bytes.NewReader(payload))
	if err != nil {
		return service.Result{}, err
	}
	httpReq.Header.Set("Ocp-Apim-Subscription-Key", key)
	// The region header is required for regional resources and ignored by
	// global ones, where "global" is what the portal calls the field.
	if region := conn.Credentials["region"]; region != "" && !strings.EqualFold(region, "global") {
		httpReq.Header.Set("Ocp-Apim-Subscription-Region", region)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpx.Client(a.Client).Do(httpReq)
	if err != nil {
		return service.Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, azureError(resp.StatusCode)
	}
	body, err := httpx.ReadResponse(resp.Body)
	if err != nil {
		return service.Result{}, err
	}
	var out []struct {
		DetectedLanguage struct {
			Language string `json:"language"`
		} `json:"detectedLanguage"`
		Translations []struct {
			Text string `json:"text"`
			To   string `json:"to"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("微软翻译: %w", err)
	}
	if len(out) == 0 || len(out[0].Translations) == 0 {
		return service.Result{}, fmt.Errorf("微软翻译: 空响应")
	}
	return service.Result{
		Service:      "azure",
		Text:         out[0].Translations[0].Text,
		DetectedLang: detectedCodes[out[0].DetectedLanguage.Language],
	}, nil
}

// azureError maps the status codes: 401 is a bad key or region, 403 the
// free tier running out, 429 the per-second rate.
func azureError(status int) error {
	switch status {
	case 401:
		return service.ErrAuth
	case 403:
		return service.ErrQuota
	case 429:
		return fmt.Errorf("微软翻译: 请求过于频繁")
	default:
		return httpx.StatusError("微软翻译", status)
	}
}

var languageCodes = service.LanguageCodes{
	Source: map[string]string{
		"auto":    "",
		"zh-HANS": "zh-Hans",
		"en":      "en",
		"ja":      "ja",
		"ko":      "ko",
		"fr":      "fr",
		"de":      "de",
		"ru":      "ru",
		"es":      "es",
		"pt":      "pt",
		"it":      "it",
	},
}

var detectedCodes = map[string]string{
	"zh-Hans": "zh-HANS", "zh-Hant": "zh-HANS", "en": "en",
	"ja": "ja", "ko": "ko", "fr": "fr", "de": "de",
	"ru": "ru", "es": "es", "pt": "pt", "it": "it",
}
