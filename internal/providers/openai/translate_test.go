package openai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestOpenAITranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("auth = %q", got)
		}
		var in struct {
			Stream   bool   `json:"stream"`
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("bad request: %v", err)
		}
		if in.Stream {
			t.Error("Translate must use a non-streaming request")
		}
		if in.Model != "m" {
			t.Errorf("model = %q, want m", in.Model)
		}
		if len(in.Messages) != 2 || in.Messages[0].Role != "system" || in.Messages[1].Content != "hello" {
			t.Errorf("messages = %+v", in.Messages)
		}
		if !strings.Contains(in.Messages[0].Content, "Simplified Chinese") {
			t.Errorf("system prompt = %q, want the target language in English", in.Messages[0].Content)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"\u4f60\u597d"}}]}`) // "你好"
	}))
	t.Cleanup(srv.Close)
	baseURL := srv.URL + "/v1"

	o := Provider{Client: srv.Client()}
	res, err := o.Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: baseURL, Model: "m"}, Credentials: service.Credentials{"key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好" || res.Service != "openai" {
		t.Errorf("res = %+v", res)
	}
}

func TestOpenAIQuotesStripped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"\"hello\""}}]}`)
	}))
	t.Cleanup(srv.Close)
	baseURL := srv.URL
	o := Provider{Client: srv.Client()}
	res, err := o.Translate(context.Background(), service.Request{Text: "你好", TargetLang: "en"}, service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: baseURL, Model: "m"}, Credentials: service.Credentials{"key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "hello" {
		t.Errorf("text = %q, want quotes stripped", res.Text)
	}
}

func TestOpenAIAuthError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	baseURL := srv.URL
	o := Provider{Client: srv.Client()}
	_, err := o.Translate(context.Background(), service.Request{Text: "x", TargetLang: "en"}, service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: baseURL, Model: "m"}, Credentials: service.Credentials{"key": "k"}})
	if !errors.Is(err, service.ErrAuth) {
		t.Errorf("err = %v, want service.ErrAuth", err)
	}
}

func TestOpenAIInvalidBaseURLDoesNotSendARequest(t *testing.T) {
	// An invalid Base URL used to surface as a network connection failure.
	for _, baseURL := range []string{"/", "https://[", "example.invalid/v1", "https://:443/v1", "ftp://example.invalid/v1"} {
		t.Run(baseURL, func(t *testing.T) {
			conn := service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: baseURL}, Credentials: service.Credentials{"key": "test"}}
			client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
				t.Fatalf("sent a request with an invalid Base URL: %v", r.URL)
				return nil, nil
			})}
			_, err := (Provider{Client: client}).Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"},
				conn)
			const want = "OpenAI：服务地址格式有误，请检查服务设置"
			if got := service.UserMessage(err); got != want {
				t.Fatalf("message = %q, want %q", got, want)
			}
		})
	}
}

func TestOpenAIAddsCompletionsToURLPath(t *testing.T) {
	// Appending to the raw Base URL used to alter its query or fragment.
	for _, tc := range []struct{ name, baseURL, host, requestURI string }{
		{"default", "", "api.openai.com", "/v1/chat/completions"},
		{"custom", "https://relay.example.invalid/proxy%2Ftenant/v1/?api-version=fixture#notes", "relay.example.invalid", "/proxy%2Ftenant/v1/chat/completions?api-version=fixture"},
		{"literal path", "https://relay.example.invalid/proxy//tenant/v1/", "relay.example.invalid", "/proxy//tenant/v1/chat/completions"},
		{"trailing encoded slash", "https://relay.example.invalid/tenant%2F", "relay.example.invalid", "/tenant%2F/chat/completions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := service.Connection{InstanceID: "openai", Name: "OpenAI", ServiceOptions: service.ServiceOptions{BaseURL: cmp.Or(tc.baseURL, DefaultBaseURL)}, Credentials: service.Credentials{"key": "test"}}
			client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != tc.host || r.URL.RequestURI() != tc.requestURI {
					t.Errorf("destination = %s%s, want %s%s", r.URL.Host, r.URL.RequestURI(), tc.host, tc.requestURI)
				}
				body := strings.NewReader(`{"choices":[{"message":{"content":"你好"}}]}`)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})}
			got, err := (Provider{Client: client}).Translate(context.Background(), service.Request{Text: "hello", TargetLang: "zh-HANS"},
				conn)
			if err != nil || got.Text != "你好" {
				t.Fatalf("translation = %q, error = %v", got.Text, err)
			}
		})
	}
}

func chatProvider(client *http.Client) testhttp.ChatProvider {
	return Provider{Client: client}
}

func TestKeylessLocalTranslationErrors(t *testing.T) {
	// An empty local key used to suppress actionable model and authentication errors.
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{401, "private", "API Key"},
		{404, `{"error":{"code":"model_not_found","message":"private"}}`, "模型不可用"},
		{200, "data: " + `{"error":{"code":"model_not_found","message":"private"}}` + "\n\n", "模型不可用"},
	} {
		client := &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
			return testhttp.Response(tc.status, tc.body), nil
		})}
		conn := service.Connection{Name: "Local", ServiceOptions: service.ServiceOptions{BaseURL: "http://localhost/v1"}}
		_, err := (Provider{Client: client}).Stream(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, conn, nil)
		if msg := service.UserMessage(err); !strings.Contains(msg, tc.want) || strings.Contains(msg, "private") {
			t.Errorf("HTTP %d: %q, want %q", tc.status, msg, tc.want)
		}
	}
}

func TestKeylessLocalTranslationRedirectWithCustomClient(t *testing.T) {
	// A caller-provided transport must keep the same local-only request policy.
	client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() != "localhost" {
			t.Error("followed a local redirect outside the configured endpoint")
			return testhttp.Response(400, ""), nil
		}
		resp := testhttp.Response(307, "")
		resp.Header = http.Header{"Location": {"https://example.invalid/other"}}
		return resp, nil
	})}
	conn := service.Connection{Name: "Local", ServiceOptions: service.ServiceOptions{BaseURL: "http://localhost/v1"}}
	_, err := (Provider{Client: client}).Translate(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, conn)
	if err == nil || client.CheckRedirect != nil {
		t.Fatal("redirect succeeded or the shared client was modified")
	}
}

func TestChatRequestErrors(t *testing.T) {
	testhttp.CheckErrors(t, chatProvider, []testhttp.ChatError{
		{Name: "OpenAI model access", Body: `{"error":{"code":"model_not_found"}}`, Want: "OpenAI：模型不可用，请检查模型名称与调用权限", Status: 404},
		{Name: "OpenAI context length", Body: `{"error":{"code":"context_length_exceeded"}}`, Want: "OpenAI：原文过长，请缩短后重试", Status: 400},
		{Name: "OpenAI balance before quota type", Body: `{"error":{"code":"credit_balance_exhausted","type":"insufficient_quota"}}`, Want: "OpenAI：账户余额不足，请前往控制台充值", Status: 429},
		{Name: "OpenAI quota code", Body: `{"error":{"code":"insufficient_quota"}}`, Want: "OpenAI：调用额度已用完，请检查服务商控制台", Status: 429},
		{Name: "OpenAI quota type", Body: `{"error":{"code":null,"type":"insufficient_quota"}}`, Want: "OpenAI：调用额度已用完，请检查服务商控制台", Status: 429},
		{Name: "OpenAI spend limit", Body: `{"error":{"code":"project_spend_limit_exceeded"}}`, Want: "OpenAI：调用额度已用完，请检查服务商控制台", Status: 429},
		{Name: "OpenAI slow down", Body: `{"error":{"code":"slow_down"}}`, Want: "OpenAI：请求过于频繁，请稍后重试", Status: 429},
		{Name: "OpenAI payment required", Body: `{"error":{"message":"private detail"}}`, Want: "OpenAI：账户余额不足，请前往控制台充值", Status: 402},
		{Name: "bad credentials", Body: `{"error":{"message":"private key"}}`, Want: "凭证无效，请检查设置", Status: 401},
		{Name: "unknown model is not inferred from status", Body: `{"error":{"code":"unknown","message":"private detail"}}`, Want: "OpenAI：请求失败（HTTP 404）", Status: 404},
		{Name: "non JSON gateway error", Body: `<html>private gateway</html>`, Want: "OpenAI：服务暂时不可用，请稍后重试", Status: 503},
		{Name: "malformed JSON", Body: `{"error":`, Want: "OpenAI：请求失败（HTTP 400）", Status: 400},
		{Name: "unexpected error shape", Body: `{"error":"private key"}`, Want: "OpenAI：请求失败（HTTP 400）", Status: 400},
		{Name: "unknown successful status error", Body: `{"error":{"message":"private detail"}}`, Want: "OpenAI：生成中断，请重试", Status: 200},
		{Name: "zero code is not an error", Body: `{"code":0,"choices":[]}`, Want: "OpenAI：空响应", Status: 200},
	})
}

func TestChatStreamErrorMessagesKeepPartialText(t *testing.T) {
	testhttp.CheckStreamError(t, chatProvider, `{"error":{"type":"insufficient_quota","message":"private"}}`, "OpenAI：调用额度已用完，请检查服务商控制台")
}

func TestMissingRelayAddress(t *testing.T) {
	client := &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent request without a configured destination")
		return nil, nil
	})}

	_, err := (Provider{Client: client}).Translate(t.Context(), service.Request{Text: "hello", TargetLang: "ja"}, service.Connection{InstanceID: "openai-work", Credentials: service.Credentials{"key": "fixture"}})
	if err == nil || !strings.Contains(service.UserMessage(err), "Base URL") {
		t.Fatalf("missing endpoint: %v", err)
	}
}

func TestChatPrompts(t *testing.T) {
	const model = "test-chat-model"
	testhttp.CheckChatPrompts(t, model, func(endpoint string) testhttp.ChatProvider { return Provider{} }, testhttp.CheckStandardMessages)
}
