package youdao

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
)

// youdaoEndpoint is the text translation API.
const youdaoEndpoint = "https://openapi.youdao.com/api"

// Youdao is the Youdao Zhiyun translation service. Its v3 signature is
// sha256 over appKey + a truncated query + salt + curtime + secret, and
// the truncation rule is the API's own: a query longer than 20 characters
// stands in as its first ten, its length, and its last ten.
type Provider struct {
	Client   *http.Client     // nil: the shared client
	Endpoint string           // overrides the API endpoint (tests)
	Now      func() time.Time // overrides the clock (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "youdao", Name: "有道",
		Credentials: service.CredentialFields{
			{Name: "appkey", Label: "应用 ID", Placeholder: "控制台 appKey"},
			{Name: "secret", Label: "应用密钥", Placeholder: "控制台密钥"},
		},
		Console: "https://ai.youdao.com/console",
	}
}

func (y Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	appKey, secret := conn.Credentials["appkey"], conn.Credentials["secret"]
	if !y.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	target, ok := langcode.Youdao(req.TargetLang)
	if !ok {
		return service.Result{}, service.UnsupportedLanguage("有道", req.TargetLang)
	}
	from := "auto"
	if req.SourceLang != "" && req.SourceLang != "auto" {
		if src, ok := langcode.Youdao(req.SourceLang); ok {
			from = src
		}
	}
	now := y.now()
	salt := strconv.FormatInt(now.UnixNano(), 36)
	curtime := strconv.FormatInt(now.Unix(), 10)
	sign := youdaoSign(appKey, req.Text, salt, curtime, secret)
	form := url.Values{
		"q":        {req.Text},
		"from":     {from},
		"to":       {target},
		"appKey":   {appKey},
		"salt":     {salt},
		"sign":     {sign},
		"signType": {"v3"},
		"curtime":  {curtime},
	}
	endpoint := y.Endpoint
	if endpoint == "" {
		endpoint = youdaoEndpoint
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return service.Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpx.Client(y.Client).Do(httpReq)
	if err != nil {
		return service.Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return service.Result{}, httpx.StatusError("有道", resp.StatusCode)
	}
	body, err := httpx.ReadResponse(resp.Body)
	if err != nil {
		return service.Result{}, err
	}
	var out struct {
		ErrorCode   string   `json:"errorCode"`
		Translation []string `json:"translation"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("有道: %w", err)
	}
	if out.ErrorCode != "" && out.ErrorCode != "0" {
		return service.Result{}, youdaoError(out.ErrorCode)
	}
	if len(out.Translation) == 0 {
		return service.Result{}, fmt.Errorf("有道: 空响应")
	}
	return service.Result{
		Service: "youdao",
		Text:    strings.Join(out.Translation, "\n"),
	}, nil
}

// youdaoInput is the truncated form of the query inside the signature:
// at most twenty characters go in whole, longer ones as first ten +
// length + last ten, counted in characters, not bytes.
func youdaoInput(q string) string {
	runes := []rune(q)
	if len(runes) <= 20 {
		return q
	}
	return string(runes[:10]) + strconv.Itoa(len(runes)) + string(runes[len(runes)-10:])
}

// youdaoSign is the v3 signature: sha256(appKey + input + salt + curtime
// + secret), lower case hex.
func youdaoSign(appKey, q, salt, curtime, secret string) string {
	sum := sha256.Sum256([]byte(appKey + youdaoInput(q) + salt + curtime + secret))
	return hex.EncodeToString(sum[:])
}

// youdaoError maps the API's error codes; only the ones users can act on
// get their own error.
func youdaoError(code string) error {
	switch code {
	case "102":
		return service.ErrUnsupportedDirection
	case "103", "108", "110", "111":
		return service.ErrAuth
	case "112":
		return service.ErrQuota
	case "411", "412":
		return fmt.Errorf("有道: 请求过于频繁")
	default:
		return httpx.CodeError("有道", code)
	}
}

func (y Provider) now() time.Time {
	if y.Now != nil {
		return y.Now()
	}
	return time.Now()
}
