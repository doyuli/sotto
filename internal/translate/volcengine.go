package translate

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
	"sotto/internal/config"
	"sotto/internal/keys"
)

const (
	volcEndpoint = "https://translate.volcengineapi.com/?Action=TranslateText&Version=2020-06-01"
)

// Volcengine calls the TranslateText API using an AK/SK signature.
type Volcengine struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

func (Volcengine) Name() string { return "volcengine" }

func (Volcengine) Available(k KeyStore, _ config.Settings) bool {
	return k.Get(keys.VolcAccessKey) != "" && k.Get(keys.VolcSecretKey) != ""
}

func (v Volcengine) Translate(ctx context.Context, req Request, k KeyStore, _ config.Settings) (Result, error) {
	access, secret := k.Get(keys.VolcAccessKey), k.Get(keys.VolcSecretKey)
	if access == "" || secret == "" {
		return Result{}, ErrNotConfigured
	}
	target, ok := mapLanguage(v.Name(), req.TargetLang)
	if !ok {
		return Result{}, unsupported("火山引擎", req.TargetLang)
	}
	source, _ := mapLanguage(v.Name(), req.SourceLang)
	body, err := json.Marshal(struct {
		SourceLanguage string `json:"SourceLanguage,omitempty"`
		TargetLanguage string
		TextList       []string
	}{source, target, []string{req.Text}})
	if err != nil {
		return Result{}, fmt.Errorf("火山引擎：构造请求：%w", err)
	}
	endpoint := v.Endpoint
	if endpoint == "" {
		endpoint = volcEndpoint
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{}, fmt.Errorf("火山引擎：构造请求：%w", err)
	}
	cloudsign.Volcengine(httpReq, body, access, secret, "translate", "application/json", time.Now())
	client := v.Client
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("火山引擎：%w", err)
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
		return Result{}, volcError(resp.StatusCode, apiErr.Code, apiErr.CodeN)
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, volcError(resp.StatusCode, "", 0)
	}
	if decodeErr != nil {
		return Result{}, fmt.Errorf("火山引擎：解析响应：%w", decodeErr)
	}
	if len(out.TranslationList) != 1 || strings.TrimSpace(out.TranslationList[0].Translation) == "" {
		return Result{}, fmt.Errorf("火山引擎：未返回译文")
	}
	tr := out.TranslationList[0]
	return Result{
		Service:      v.Name(),
		Text:         tr.Translation,
		DetectedLang: fromDetected(v.Name(), tr.DetectedSourceLanguage),
	}, nil
}

func volcError(status int, code string, number int) error {
	switch code {
	case "InvalidAccessKey", "SignatureDoesNotMatch", "InvalidCredential":
		return ErrAuth
	case "AccessDenied":
		return ErrAccess
	case "InvalidTimestamp":
		return fmt.Errorf("火山引擎：请检查系统时间后重试")
	case "-415":
		return fmt.Errorf("火山引擎：不支持当前语种组合")
	case "-429", "FlowLimitExceeded":
		return fmt.Errorf("火山引擎：请求过于频繁，请稍后重试")
	}
	switch {
	case number == -415:
		return fmt.Errorf("火山引擎：不支持当前语种组合")
	case status == http.StatusUnauthorized:
		return ErrAuth
	case status == http.StatusForbidden:
		return ErrAccess
	case status == http.StatusPaymentRequired:
		return fmt.Errorf("火山引擎：请检查账户余额")
	case status == http.StatusTooManyRequests || number == -429:
		return fmt.Errorf("火山引擎：请求过于频繁，请稍后重试")
	case code != "" && status < http.StatusInternalServerError:
		return responseCodeError("火山引擎", code)
	default:
		return responseStatusError("火山引擎", status)
	}
}
