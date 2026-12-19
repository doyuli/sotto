package zhipu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestZhipuRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/paas/v4/chat/completions" || r.Header.Get("Authorization") != "Bearer zhipu-key" {
			t.Errorf("unexpected request: %s %s, auth = %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		var input struct {
			Model    string
			Stream   bool
			Messages []struct{ Role, Content string }
			Thinking struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input.Model != "glm-4.7-flash" || input.Stream || input.Thinking.Type != "disabled" ||
			len(input.Messages) != 2 || input.Messages[0].Role != "system" ||
			!strings.Contains(input.Messages[0].Content, "from French into Simplified Chinese") ||
			input.Messages[1].Role != "user" || input.Messages[1].Content != "Bonjour !" {
			t.Errorf("unexpected payload: %+v", input)
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":" 你好！ "}}]}`)
	}))
	defer server.Close()
	res, err := (Provider{Client: server.Client(), Endpoint: server.URL + "/api/paas/v4/chat/completions"}).Translate(context.Background(),
		service.Request{Text: "Bonjour !", SourceLang: "fr", TargetLang: "zh-HANS"},
		service.Connection{InstanceID: "zhipu", ServiceOptions: (Provider{}).Definition().Defaults, Credentials: service.Credentials{"key": "zhipu-key"}})
	if err != nil || res != (service.Result{Service: "zhipu", Text: "你好！"}) {
		t.Errorf("result = %+v, err = %v", res, err)
	}
}

func TestZhipuUnsupportedTarget(t *testing.T) {
	_, err := (Provider{}).Translate(context.Background(), service.Request{Text: "hello", TargetLang: "invalid"},
		service.Connection{InstanceID: "zhipu", ServiceOptions: (Provider{}).Definition().Defaults, Credentials: service.Credentials{"key": "own-key"}})
	if err == nil || !strings.Contains(service.UserMessage(err), "不支持") {
		t.Errorf("invalid target: %v", err)
	}
}

func chatProvider(client *http.Client) testhttp.ChatProvider {
	return Provider{Client: client, Endpoint: testhttp.Endpoint}
}

func TestChatRequestErrors(t *testing.T) {
	testhttp.CheckErrors(t, chatProvider, []testhttp.ChatError{
		{Name: "Zhipu balance overrides rate limit", Body: `{"error":{"code":"1113","message":"private detail"}}`, Want: "智谱：账户余额不足，请前往控制台充值", Status: 429},
		{Name: "Zhipu numeric model code", Body: `{"error":{"code":1211}}`, Want: "智谱：模型不存在，请检查模型名称", Status: 400},
		{Name: "Zhipu access", Body: `{"error":{"code":"1220"}}`, Want: "智谱：无调用权限，请检查服务配置", Status: 403},
		{Name: "Zhipu expired token", Body: `{"error":{"code":"1003"}}`, Want: "凭证无效，请检查设置", Status: 401},
		{Name: "Zhipu quota", Body: `{"error":{"code":"1310"}}`, Want: "智谱：调用额度已用完，请检查服务商控制台", Status: 429},
		{Name: "Zhipu overload", Body: `{"error":{"code":"1305"}}`, Want: "智谱：服务暂时不可用，请稍后重试", Status: 429},
		{Name: "Zhipu input too long", Body: `{"error":{"code":"1261"}}`, Want: "智谱：原文过长，请缩短后重试", Status: 400},
		{Name: "Zhipu content blocked", Body: `{"error":{"code":"1301"}}`, Want: "智谱：内容被服务拦截，请修改原文后重试", Status: 400},
		{Name: "numeric codes are provider specific", Body: `{"code":20012}`, Want: "智谱：请求失败（HTTP 400）", Status: 400},
		{Name: "JSON failure with successful status", Body: `{"error":{"code":"1113"}}`, Want: "智谱：账户余额不足，请前往控制台充值", Status: 200},
		{Name: "auth", Body: `{"error":{"message":"private detail"}}`, Want: "凭证无效，请检查设置", Status: 401},
		{Name: "rate limit", Body: `{"error":{"message":"private detail"}}`, Want: "智谱：请求过于频繁，请稍后重试", Status: 429},
		{Name: "empty", Body: `{"choices":[{"finish_reason":"stop","message":{"content":""}}]}`, Want: "智谱：未返回译文", Status: 200},
		{Name: "truncated", Body: `{"choices":[{"finish_reason":"length","message":{"content":"已有译文"}}]}`, Want: "智谱：译文被截断，请缩短原文后重试", Status: 200},
	})
}

func TestChatStreamErrorMessagesKeepPartialText(t *testing.T) {
	testhttp.CheckStreamError(t, chatProvider, `{"error":{"code":"1113","message":"private"}}`, "智谱：账户余额不足，请前往控制台充值")
}

func TestMissingAPIKey(t *testing.T) {
	p := Provider{Client: &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a request without an API key")
		return nil, nil
	})}}
	_, err := p.Translate(t.Context(), service.Request{Text: "hello", TargetLang: "en"}, service.Connection{})
	if !errors.Is(err, service.ErrNotConfigured) {
		t.Fatal(err)
	}
}

func TestChatPrompts(t *testing.T) {
	const model = DefaultModel
	testhttp.CheckChatPrompts(t, model, func(endpoint string) testhttp.ChatProvider { return Provider{Endpoint: endpoint} }, testhttp.CheckStandardMessages)
}
