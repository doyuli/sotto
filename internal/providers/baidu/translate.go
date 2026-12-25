package baidu

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
)

// baiduEndpoint is the general translation API.
const baiduEndpoint = "https://fanyi-api.baidu.com/api/trans/vip/translate"

// Share the free tier's one-query-per-second budget across bubbles and
// connection tests. A fresh limiter per run would allow concurrent bursts.
var baiduLimiter = rate.NewLimiter(rate.Limit(1), 1)

type Provider struct {
	Client   *http.Client  // nil: the shared client
	Limiter  *rate.Limiter // nil: unlimited (tests)
	Endpoint string        // overrides the API endpoint (tests)
}

func New() Provider { return Provider{Limiter: baiduLimiter} }

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "baidu", Name: "百度翻译",
		Credentials: service.CredentialFields{
			{Name: "appid", Label: "APP ID", Placeholder: "控制台 APP ID"},
			{Name: "key", Label: "密钥", Placeholder: "控制台密钥"},
		},
		Console: "https://fanyi-api.baidu.com/manage/repository",
		Note:    "需开通「通用文本翻译」",
	}
}

func (b Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	appid, secret := conn.Credentials["appid"], conn.Credentials["key"]
	if !b.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	target, ok := codes[req.TargetLang]
	if !ok {
		return service.Result{}, service.UnsupportedLanguage("百度", req.TargetLang)
	}
	from := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := codes[req.SourceLang]; ok {
			from = src
		}
	}
	if b.Limiter != nil {
		if err := b.Limiter.Wait(ctx); err != nil {
			return service.Result{}, err
		}
	}
	salt := strconv.FormatInt(time.Now().UnixNano(), 36)
	form := url.Values{
		"q":     {req.Text},
		"from":  {from},
		"to":    {target},
		"appid": {appid},
		"salt":  {salt},
		"sign":  {baiduSign(appid, req.Text, salt, secret)},
	}
	endpoint := b.Endpoint
	if endpoint == "" {
		endpoint = baiduEndpoint
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return service.Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpx.Client(b.Client).Do(httpReq)
	if err != nil {
		return service.Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, httpx.StatusError("百度", resp.StatusCode)
	}
	body, err := httpx.ReadResponse(resp.Body)
	if err != nil {
		return service.Result{}, err
	}
	var out struct {
		From        string `json:"from"`
		To          string `json:"to"`
		TransResult []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"trans_result"`
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("百度: %w", err)
	}
	if out.ErrorCode != "" {
		return service.Result{}, baiduError(out.ErrorCode)
	}
	var lines []string
	for _, tr := range out.TransResult {
		lines = append(lines, tr.Dst)
	}
	if len(lines) == 0 {
		return service.Result{}, fmt.Errorf("百度: 空响应")
	}
	return service.Result{
		Service:      "baidu",
		Text:         strings.Join(lines, "\n"),
		DetectedLang: detectedCodes[out.From],
	}, nil
}

// baiduSign is the API's MD5 signature: appid + query + salt + secret.
func baiduSign(appid, query, salt, secret string) string {
	sum := md5.Sum([]byte(appid + query + salt + secret))
	return hex.EncodeToString(sum[:])
}

// baiduError maps the API's error codes; only the ones users can act on
// get their own error.
func baiduError(code string) error {
	switch code {
	case "52001":
		return context.DeadlineExceeded
	case "52002":
		return fmt.Errorf("百度翻译暂时不可用，请稍后重试")
	case "52003":
		return fmt.Errorf("请检查百度翻译的 APP ID，并确认已开通通用文本翻译")
	case "54001":
		return service.ErrAuth
	case "54003":
		return fmt.Errorf("百度: 请求过于频繁")
	case "54004":
		return fmt.Errorf("百度翻译账户余额不足，请前往控制台检查")
	case "58001":
		return service.ErrUnsupportedDirection
	case "58002":
		return service.ErrAccess
	case "58003":
		return fmt.Errorf("当前 IP 无法调用百度翻译，请检查控制台")
	default:
		return httpx.CodeError("百度", code)
	}
}

var codes = map[string]string{
	"zh-HANS": "zh",
	"en":      "en",
	"ja":      "jp",
	"ko":      "kor",
	"fr":      "fra",
	"de":      "de",
	"ru":      "ru",
	"es":      "spa",
	"pt":      "pt",
	"it":      "it",
}

var detectedCodes = map[string]string{
	"zh": "zh-HANS", "en": "en", "jp": "ja", "kor": "ko",
	"fra": "fr", "de": "de", "ru": "ru", "spa": "es",
	"pt": "pt", "it": "it",
}
