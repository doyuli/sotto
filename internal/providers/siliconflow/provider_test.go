package siliconflow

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

func TestSiliconFlowRequest(t *testing.T) {
	for _, tc := range []struct {
		source, target, prompt string
	}{
		{"auto", "zh-HANS", "把下面的文本翻译成中文（简体），不要额外解释。单词和语言名称也要直接翻译，不要对话或要求补充内容。"},
		{"zh-HANS", "en", "把下面的文本翻译成英语，不要额外解释。单词和语言名称也要直接翻译，不要对话或要求补充内容。"},
		{"fr", "de", "Translate the following segment into German, without additional explanation. Translate single words and language names directly; do not respond conversationally or ask for more text."},
	} {
		t.Run(tc.source+"/"+tc.target, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer silicon-key" {
					t.Errorf("unexpected request: %s %s, auth = %q", r.Method, r.URL, r.Header.Get("Authorization"))
				}
				var input struct {
					Model    string
					Stream   bool
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Error(err)
				}
				if input.Model != "tencent/Hunyuan-MT-7B" || input.Stream || len(input.Messages) != 1 ||
					input.Messages[0].Role != "user" || input.Messages[0].Content != tc.prompt+"\n\nThe file is ready." {
					t.Errorf("unexpected payload: %+v", input)
				}
				fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":" 文件已就绪。 "}}]}`)
			}))
			defer server.Close()
			res, err := (Provider{Client: server.Client(), Endpoint: server.URL + "/v1/chat/completions"}).Translate(context.Background(),
				service.Request{Text: "The file is ready.", SourceLang: tc.source, TargetLang: tc.target},
				service.Connection{InstanceID: "siliconflow", ServiceOptions: (Provider{}).Definition().Defaults, Credentials: service.Credentials{"key": "silicon-key"}})
			if err != nil || res != (service.Result{Service: "siliconflow", Text: "文件已就绪。"}) {
				t.Errorf("result = %+v, err = %v", res, err)
			}
		})
	}
}

func TestSiliconFlowUnsupportedTarget(t *testing.T) {
	_, err := (Provider{}).Translate(context.Background(), service.Request{Text: "hello", TargetLang: "invalid"},
		service.Connection{InstanceID: "siliconflow", ServiceOptions: (Provider{}).Definition().Defaults, Credentials: service.Credentials{"key": "own-key"}})
	if err == nil || !strings.Contains(service.UserMessage(err), "不支持") {
		t.Errorf("invalid target: %v", err)
	}
}

func chatProvider(client *http.Client) testhttp.ChatProvider {
	return Provider{Client: client, Endpoint: testhttp.Endpoint}
}

func TestChatRequestErrors(t *testing.T) {
	testhttp.CheckErrors(t, chatProvider, []testhttp.ChatError{
		{Name: "SiliconFlow numeric model code", Body: `{"code":20012,"message":"private detail","data":null}`, Want: "硅基流动：模型不存在，请检查模型名称", Status: 400},
		{Name: "SiliconFlow string model code", Body: `{"code":"20012"}`, Want: "硅基流动：模型不存在，请检查模型名称", Status: 400},
		{Name: "SiliconFlow balance", Body: `{"code":30001}`, Want: "硅基流动：账户余额不足，请前往控制台充值", Status: 402},
		{Name: "SiliconFlow access", Body: `{"message":"private detail"}`, Want: "硅基流动：无调用权限，请检查服务配置", Status: 403},
		{Name: "numeric codes do not cross providers", Body: `{"code":"1113"}`, Want: "硅基流动：请求过于频繁，请稍后重试", Status: 429},
		{Name: "flat JSON failure with successful status", Body: `{"code":20012,"message":"private detail"}`, Want: "硅基流动：模型不存在，请检查模型名称", Status: 200},
		{Name: "auth", Body: `{"error":{"message":"private detail"}}`, Want: "凭证无效，请检查设置", Status: 401},
		{Name: "rate limit", Body: `{"error":{"message":"private detail"}}`, Want: "硅基流动：请求过于频繁，请稍后重试", Status: 429},
		{Name: "empty", Body: `{"choices":[{"finish_reason":"stop","message":{"content":""}}]}`, Want: "硅基流动：未返回译文", Status: 200},
		{Name: "truncated", Body: `{"choices":[{"finish_reason":"length","message":{"content":"已有译文"}}]}`, Want: "硅基流动：译文被截断，请缩短原文后重试", Status: 200},
	})
}

func TestChatStreamErrorMessagesKeepPartialText(t *testing.T) {
	testhttp.CheckStreamError(t, chatProvider, `{"error":{"code":20012,"message":"private"}}`, "硅基流动：模型不存在，请检查模型名称")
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
