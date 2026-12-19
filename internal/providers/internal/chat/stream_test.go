package chat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"sotto/internal/service"
)

func TestChatStreamFraming(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		fail             bool
	}{
		{"multiline and final event", "data: {\"choices\":\ndata: [{\"index\":0,\"delta\":{\"content\":\"yes\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]", "yes", false},
		{"other choices ignored", "data: {\"choices\":[{\"index\":1,\"delta\":{\"content\":\"wrong\"}},{\"index\":0,\"delta\":{\"content\":\"yes\"},\"finish_reason\":\"stop\"}]}\n\n", "yes", false},
		{"empty", "data: [DONE]\n\n", "", true},
		{"reasoning ignored", "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"private\"},\"finish_reason\":\"stop\"}]}\n\n", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := readChatStream(strings.NewReader(tc.body), "test", nil, false, nil)
			if res.Message.Content != tc.want || (err != nil) != tc.fail {
				t.Errorf("choice = %+v, err = %v", res, err)
			}
		})
	}
}

func TestChatStreamAllowsLargeReasoningEnvelope(t *testing.T) {
	// Repeated SSE metadata can exceed the JSON response limit even when the
	// combined reasoning and translation are small. Reasoning is not output.
	reasoning := `data: {"id":"` + strings.Repeat("a", 100) + `","object":"chat.completion.chunk","model":"compatible-reasoning-model","choices":[{"index":0,"delta":{"reasoning_content":"thinking"},"finish_reason":null}]}` + "\n\n"
	body := strings.Repeat(reasoning, 4000) + "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"你好\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	if len(body) <= 1<<20 {
		t.Fatal("fixture must exceed the former whole-response limit")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	conn := service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: server.URL}, Credentials: service.Credentials{"key": "test"}}
	var progress []string
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := complete(t, ctx, true,
		service.Request{Text: strings.Repeat("字", 1800), TargetLang: "zh-HANS"},
		conn, func(r service.Result) { progress = append(progress, r.Text) })
	if err != nil || res.Text != "你好" || !reflect.DeepEqual(progress, []string{"你好"}) {
		t.Fatalf("large reasoning envelope: result = %+v, progress = %v, err = %v", res, progress, err)
	}
}

func TestChatStreamSizeLimitsKeepPartialTranslation(t *testing.T) {
	const translated = "已有译文"
	prefix := "data: {\"choices\":[{\"delta\":{\"content\":\"" + translated + "\"}}]}\n\n"
	part := strings.Repeat("界", maxChatTextBytes/6)
	contentEvent := "data: {\"choices\":[{\"delta\":{\"content\":\"" + part + "\"}}]}\n\n"
	for _, tc := range []struct{ name, tail, wantText, wantError string }{
		{
			name:     "oversized single line event",
			tail:     "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"" + strings.Repeat("x", maxChatEventBytes) + "\"}}]}\n\n",
			wantText: translated, wantError: "单条响应过大",
		},
		{
			name: "oversized multiline event",
			tail: strings.Repeat("data: "+strings.Repeat(" ", 1024)+"\n", maxChatEventBytes/1024+1) +
				"data: {\"choices\":[{\"delta\":{\"content\":\"not accepted\"}}]}\n\n",
			wantText: translated, wantError: "单条响应过大",
		},
		{
			name:     "cumulative translation across bounded events",
			tail:     contentEvent + contentEvent + "data: [DONE]\n\n",
			wantText: translated + part, wantError: "译文过长",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := readChatStream(strings.NewReader(prefix+tc.tail), "test", nil, false, nil)
			if res.Message.Content != tc.wantText || err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("retained bytes = %d, want %d; err = %v, want %q", len(res.Message.Content), len(tc.wantText), err, tc.wantError)
			}
		})
	}
}

func TestChatJSONFallbackRemainsBounded(t *testing.T) {
	body := `{"choices":[{"message":{"content":"` + strings.Repeat("x", maxChatJSONBytes) + `"}}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	conn := service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: server.URL}, Credentials: service.Credentials{"key": "test"}}
	res, err := complete(t, t.Context(), false,
		service.Request{Text: "hi", TargetLang: "zh-HANS"}, conn, nil)
	if res.Text != "" || err == nil || !strings.Contains(err.Error(), "响应过大") {
		t.Fatalf("oversized JSON: text bytes = %d, err = %v", len(res.Text), err)
	}
}

func complete(t *testing.T, ctx context.Context, stream bool, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	t.Helper()
	prompt, err := Prepare(req, conn, conn.Name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return prompt.Complete(ctx, nil, conn.BaseURL, conn.Credentials["key"], map[string]any{}, stream, emit)
}

func TestChatStreamFailuresKeepPartialText(t *testing.T) {
	const prefix = "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"已有译文\"}}]}\n\n"
	for _, tc := range []struct{ name, tail, want string }{
		{"disconnect", "", "连接中断"},
		{"malformed", "data: {oops}\n\n", "数据格式异常"},
		{"provider error", "event: error\ndata: {\"error\":{\"message\":\"private gateway details\"}}\n\n", "生成中断"},
		{"length", "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n", "译文被截断"},
		{"filter", "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\n\ndata: [DONE]\n\n", "译文被服务拦截"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, prefix+tc.tail) }))
			defer server.Close()

			conn := service.Connection{InstanceID: "test", Name: "test", ServiceOptions: service.ServiceOptions{BaseURL: server.URL}}
			var progress []string
			last, err := complete(t, t.Context(), true, service.Request{Text: "hello", TargetLang: "en"}, conn, func(r service.Result) { progress = append(progress, r.Text) })
			msg := service.UserMessage(err)
			if last.Text != "已有译文" || last.Streaming || !reflect.DeepEqual(progress, []string{"已有译文"}) || !strings.Contains(msg, tc.want) || strings.Contains(msg, "private gateway") {
				t.Errorf("terminal = %+v, progress = %v, err = %v", last, progress, err)
			}
		})
	}
}
