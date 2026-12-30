package openai

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"sotto/internal/providers/internal/chat"
	"sotto/internal/providers/internal/httpx"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// OpenAI translates through any OpenAI-compatible chat completions API,
// which covers the many relays and local servers that speak the same
// schema: baseURL and model are the user's to choose.
type Provider struct {
	Client *http.Client // nil: the shared client with connection/header timeouts
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "openai", Provider: CompatibleProvider, Name: "OpenAI",
		InstancePrefix: CompatiblePrefix, InstanceName: "OpenAI 兼容",
		InstanceHint: "支持 DeepSeek、本地模型等",
		InstanceHelp: "请填写服务商提供的 OpenAI 兼容接口地址",
		Model:        true, Instructions: true, Modes: true,
		Defaults: service.ServiceOptions{BaseURL: DefaultBaseURL, Model: DefaultModel},
		Credentials: service.CredentialFields{
			{Name: "key", Label: "API Key", Placeholder: "sk-…"},
		},
		Console: "https://platform.openai.com/api-keys",
		Address: service.AddressField{
			Label: "Base URL", Placeholder: DefaultBaseURL,
			Help: "留空使用 " + DefaultBaseURL, Resolve: resolveEndpoint,
		},
	}
}

func (o Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	return o.translate(ctx, req, conn, false, nil)
}

func (o Provider) Stream(ctx context.Context, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	return o.translate(ctx, req, conn, true, emit)
}

func (o Provider) translate(ctx context.Context, req service.Request, conn service.Connection, stream bool, emit func(service.Result)) (service.Result, error) {
	label := conn.Name
	endpoint, err := chatEndpoint(conn.BaseURL)
	if err != nil {
		return service.Result{}, usermessage.Explain(err, usermessage.Format(label, err))
	}
	key := conn.Credentials["key"]
	if !loopbackHost(endpoint.Hostname()) && !o.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	prompt, err := chat.Prepare(req, conn, label, nil)
	if err != nil {
		return service.Result{}, err
	}
	prompt.TrimQuotes = true
	prompt.MapError = mapError
	// Some compatible models reject sampling overrides such as temperature.
	payload := map[string]any{"model": conn.Model}
	client := o.Client
	if key == "" {
		// A 307 can replay the source at another destination. Keep the
		// caller's transport and timeouts without changing its redirect policy.
		local := http.Client{Transport: chat.Transport()}
		if client != nil {
			local = *client
		}
		local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &local
	}
	result, err := prompt.Complete(ctx, client, endpoint.String(), key, payload, stream, emit)
	if key == "" && errors.Is(err, service.ErrAuth) {
		err = usermessage.New("本机服务需要认证，请填写 API Key")
	}
	return result, err
}

const CompatibleProvider = "openai-compatible"
const CompatiblePrefix = "openai-"

const DefaultBaseURL = "https://api.openai.com/v1"

const DefaultModel = "gpt-4o-mini"

// resolveEndpoint resolves the same destination for the editor, provider
// selection and requests. Callers can append the API path to their own URL.
func resolveEndpoint(raw string) (*url.URL, error) {
	base := strings.TrimSpace(raw)
	if base == "" {
		return nil, usermessage.New("请填写自定义服务的 Base URL")
	}
	return httpx.ParseURL(base)
}

// chatEndpoint resolves the final chat request URL.
func chatEndpoint(raw string) (*url.URL, error) {
	endpoint, err := resolveEndpoint(raw)
	if err != nil {
		return nil, err
	}
	// Keep custom proxy paths verbatim, including escaped and repeated slashes.
	const completionsPath = "/chat/completions"
	escapedPath, trailingSlash := strings.CutSuffix(endpoint.EscapedPath(), "/")
	if trailingSlash {
		endpoint.Path = strings.TrimSuffix(endpoint.Path, "/")
	}
	endpoint.Path += completionsPath
	endpoint.RawPath = escapedPath + completionsPath
	return endpoint, nil
}

func mapError(code, kind string) error {
	// https://developers.openai.com/api/docs/guides/error-codes
	// Specific billing codes take priority over insufficient_quota type.
	switch code {
	case "invalid_api_key":
		return service.ErrAuth
	case "model_not_found":
		return errors.New("模型不可用，请检查模型名称与调用权限")
	case "context_length_exceeded":
		return errors.New("原文过长，请缩短后重试")
	case "credit_balance_exhausted":
		return errors.New("账户余额不足，请前往控制台充值")
	case "rate_limit_exceeded", "slow_down":
		return errors.New("请求过于频繁，请稍后重试")
	case "server_is_overloaded":
		return errors.New("服务暂时不可用，请稍后重试")
	}
	if chat.IsOpenAIQuotaError(code, kind) {
		return errors.New("调用额度已用完，请检查服务商控制台")
	}
	return nil
}
