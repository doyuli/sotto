package chat

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestChatUnreadableErrorBodyUsesHTTPStatus(t *testing.T) {
	// A truncated error body used to replace the HTTP failure with an EOF message.
	for _, tc := range []struct {
		name    string
		readErr error
		want    string
	}{
		{"truncated error body", io.ErrUnexpectedEOF, "OpenAI：服务暂时不可用，请稍后重试"},
		{"canceled read", context.Canceled, "操作已取消"},
		{"read deadline", context.DeadlineExceeded, "连接超时，请稍后重试"},
		{"transport timeout", &net.DNSError{IsTimeout: true}, "连接超时，请稍后重试"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(iotest.ErrReader(tc.readErr))}, nil
			})}
			_, err := requestChatCompletion(context.Background(), client, "https://example.invalid/v1/chat/completions",
				"fixture", map[string]any{}, Prompt{label: "OpenAI"}, false, nil)
			if got := service.UserMessage(err); got != tc.want {
				t.Fatalf("message = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChatErrorBodyLimit(t *testing.T) {
	// A model code after the limit must neither be read nor affect classification.
	body := `{"message":"` + strings.Repeat("private", maxChatErrorBytes) + `","code":20012}`
	reader := strings.NewReader(body)
	classify := func(code, kind string) error { return errors.New("unexpected classification") }
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(reader)}, nil
	})}
	_, err := requestChatCompletion(context.Background(), client, "https://example.test", "key", map[string]any{}, Prompt{label: "硅基流动", MapError: classify}, false, nil)
	if read := len(body) - reader.Len(); read != maxChatErrorBytes {
		t.Errorf("read %d error bytes, want %d", read, maxChatErrorBytes)
	}
	if got := service.UserMessage(err); got != "硅基流动：请求失败（HTTP 400）" {
		t.Errorf("limited message = %q", got)
	}
	if got := service.UserMessage(chatResponseError("硅基流动", classify, 200, false, []byte(body))); got != "硅基流动：生成中断，请重试" {
		t.Errorf("oversized JSON/SSE message = %q", got)
	}
}
