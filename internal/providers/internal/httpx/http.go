package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"sotto/internal/usermessage"
)

func ParseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, usermessage.New("服务地址格式有误，请检查服务设置")
	}
	return u, nil
}

var defaultClient = &http.Client{Timeout: 10 * time.Second}

// Client selects the caller's transport or the shared short-request client.
func Client(custom *http.Client) *http.Client {
	if custom != nil {
		return custom
	}
	return defaultClient
}

// ReadResponse keeps the existing 1 MiB budget for short translation replies.
// Streaming, OCR and dictionary protocols use their own limits.
func ReadResponse(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, 1<<20))
}

func WaitRetry(ctx context.Context, header http.Header) error {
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

// HTTP error bodies are controlled by the provider or an intermediary. Keep
// the status for unrecognized failures without displaying the response body.
func StatusError(service string, status int) error {
	switch {
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%s：请求过于频繁，请稍后重试", service)
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		return fmt.Errorf("%s：请求超时，请稍后重试", service)
	case status >= 500 && status <= 599:
		return fmt.Errorf("%s：服务暂时不可用，请稍后重试", service)
	default:
		return fmt.Errorf("%s：请求失败（HTTP %d）", service, status)
	}
}

var providerCode = regexp.MustCompile(`^(?:-?[0-9]{1,8}|[A-Z][A-Za-z]{1,38}(?:\.[A-Z][A-Za-z]{1,38})?)$`)

func CodeError(service, code string) error {
	if providerCode.MatchString(code) {
		return usermessage.New(fmt.Sprintf("%s：翻译失败（错误码 %s）", service, code))
	}
	return fmt.Errorf("%s：翻译失败，请稍后重试", service)
}
