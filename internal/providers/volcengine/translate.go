package volcengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
)

const (
	volcEndpoint  = "https://translate.volcengineapi.com/?Action=TranslateText&Version=2020-06-01"
	accessKeyHint = "Access Key（AK / SK）"
)

// Volcengine calls the TranslateText API using an AK/SK signature.
type Provider struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "volcengine", Name: "火山引擎", Languages: &languageCodes,
		Credentials: service.CredentialFields{
			{Name: "access-key", Label: "Access Key ID", Placeholder: "AKLT…"},
			{Name: "secret-key", Label: "Secret Access Key", Placeholder: "控制台生成的密钥"},
		},
		Console: "https://console.volcengine.com/iam/keymanage/",
		Note:    "需开通「机器翻译」并授权 Access Key",
		AddHint: accessKeyHint,
	}
}

func (v Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	access, secret := conn.Credentials["access-key"], conn.Credentials["secret-key"]
	if !v.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	source, target, ok := languageCodes.Resolve(req.SourceLang, req.TargetLang)
	if !ok {
		return service.Result{}, service.ErrUnsupportedDirection
	}
	body, err := json.Marshal(struct {
		SourceLanguage string `json:"SourceLanguage,omitempty"`
		TargetLanguage string
		TextList       []string
	}{source, target, []string{req.Text}})
	if err != nil {
		return service.Result{}, fmt.Errorf("火山引擎：构造请求：%w", err)
	}
	endpoint := v.Endpoint
	if endpoint == "" {
		endpoint = volcEndpoint
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return service.Result{}, fmt.Errorf("火山引擎：构造请求：%w", err)
	}
	cloudsign.Volcengine(httpReq, body, access, secret, "translate", "application/json", time.Now())
	client := httpx.Client(v.Client)
	resp, err := client.Do(httpReq)
	if err != nil {
		return service.Result{}, fmt.Errorf("火山引擎：%w", err)
	}
	defer resp.Body.Close()

	var out struct {
		ResponseMetadata struct {
			Error *struct {
				Code  string
				CodeN int
			}
		}
		TranslationList []struct {
			Translation            string
			DetectedSourceLanguage string
		}
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if apiErr := out.ResponseMetadata.Error; decodeErr == nil && apiErr != nil {
		return service.Result{}, volcError(resp.StatusCode, apiErr.Code, apiErr.CodeN)
	}
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, volcError(resp.StatusCode, "", 0)
	}
	if decodeErr != nil {
		return service.Result{}, fmt.Errorf("火山引擎：解析响应：%w", decodeErr)
	}
	if len(out.TranslationList) != 1 || strings.TrimSpace(out.TranslationList[0].Translation) == "" {
		return service.Result{}, fmt.Errorf("火山引擎：未返回译文")
	}
	tr := out.TranslationList[0]
	return service.Result{
		Service:      v.Definition().ID,
		Text:         tr.Translation,
		DetectedLang: detectedCodes[tr.DetectedSourceLanguage],
	}, nil
}

func volcError(status int, code string, number int) error {
	switch code {
	case "InvalidAccessKey", "SignatureDoesNotMatch", "InvalidCredential":
		return service.ErrAuth
	case "AccessDenied":
		return service.ErrAccess
	case "InvalidTimestamp":
		return fmt.Errorf("火山引擎：请检查系统时间后重试")
	case "-415":
		return service.ErrUnsupportedDirection
	case "-429", "FlowLimitExceeded":
		return fmt.Errorf("火山引擎：请求过于频繁，请稍后重试")
	}
	switch {
	case number == -415:
		return service.ErrUnsupportedDirection
	case status == http.StatusUnauthorized:
		return service.ErrAuth
	case status == http.StatusForbidden:
		return service.ErrAccess
	case status == http.StatusPaymentRequired:
		return fmt.Errorf("火山引擎：请检查账户余额")
	case status == http.StatusTooManyRequests || number == -429:
		return fmt.Errorf("火山引擎：请求过于频繁，请稍后重试")
	case code != "" && status < http.StatusInternalServerError:
		return httpx.CodeError("火山引擎", code)
	default:
		return httpx.StatusError("火山引擎", status)
	}
}

var languageCodes = service.LanguageCodes{
	Source: map[string]string{
		"auto":    "",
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
	},
}

var detectedCodes = map[string]string{
	"zh": "zh-HANS", "en": "en", "ja": "ja", "ko": "ko",
	"fr": "fr", "de": "de", "ru": "ru", "es": "es",
	"pt": "pt", "it": "it",
}
