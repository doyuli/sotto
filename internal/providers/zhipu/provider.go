package zhipu

import (
	"context"
	"errors"
	"net/http"

	"sotto/internal/providers/internal/chat"
	"sotto/internal/service"
)

const zhipuEndpoint = "https://open.bigmodel.cn/api/paas/v4/chat/completions"

// Zhipu uses BigModel's chat API with an independently configured model.
type Provider struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "zhipu", Name: "智谱",
		Model: true, Instructions: true, Modes: true,
		Defaults: service.ServiceOptions{Model: DefaultModel},
		Credentials: service.CredentialFields{
			{Name: "key", Label: "API Key", Placeholder: "智谱开放平台 API Key"},
		},
		Console: "https://bigmodel.cn/usercenter/proj-mgmt/apikeys",
		Note:    "费用及限流以平台为准",
	}
}

func (z Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	return z.translate(ctx, req, conn, false, nil)
}

func (z Provider) Stream(ctx context.Context, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	return z.translate(ctx, req, conn, true, emit)
}

func (z Provider) translate(ctx context.Context, req service.Request, conn service.Connection, stream bool, emit func(service.Result)) (service.Result, error) {
	const label = "智谱"
	key := conn.Credentials["key"]
	if !z.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	prompt, err := chat.Prepare(req, conn, label, nil)
	if err != nil {
		return service.Result{}, err
	}
	prompt.MapError = mapError
	model := conn.Model
	payload := map[string]any{
		"model":       model,
		"temperature": 0.1,
	}
	// Disable reasoning only for known hybrid text models. Other models keep
	// their API defaults instead of receiving an unsupported parameter.
	// Keep this list in sync with BigModel's hybrid-reasoning text models.
	switch model {
	case "glm-4.5", "glm-4.5-air", "glm-4.5-airx", "glm-4.5-flash", "glm-4.5-x",
		"glm-4.6", "glm-4.7", "glm-4.7-flash", "glm-4.7-flashx":
		payload["thinking"] = map[string]string{"type": "disabled"}
	}
	endpoint := z.Endpoint
	if endpoint == "" {
		endpoint = zhipuEndpoint
	}
	return prompt.Complete(ctx, z.Client, endpoint, key, payload, stream, emit)
}

const DefaultModel = "glm-4.7-flash"

func mapError(code, _ string) error {
	// https://docs.bigmodel.cn/cn/api/api-code
	switch code {
	case "1000", "1001", "1003":
		return service.ErrAuth
	case "1113":
		return errors.New("账户余额不足，请前往控制台充值")
	case "1211":
		return errors.New("模型不存在，请检查模型名称")
	case "1220":
		return errors.New("无调用权限，请检查服务配置")
	case "1261":
		return errors.New("原文过长，请缩短后重试")
	case "1301":
		return errors.New("内容被服务拦截，请修改原文后重试")
	case "1302":
		return errors.New("请求过于频繁，请稍后重试")
	case "1305":
		return errors.New("服务暂时不可用，请稍后重试")
	case "1308", "1310":
		return errors.New("调用额度已用完，请检查服务商控制台")
	}
	return nil
}
