package indextranslate

import (
	"context"
	"fmt"
	"net/http"

	"sotto/internal/languages"
	"sotto/internal/providers/internal/chat"
	"sotto/internal/service"
)

const (
	indexEndpoint = "https://index-translate.bilibili.com/v1/chat/completions"
	DefaultModel  = "Index-Translate-9B"
)

// Provider uses Bilibili's public, unauthenticated translation API.
type Provider struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

var definition = service.ServiceDefinition{
	ID: "index-translate", Name: "Bilibili",
	EnabledByDefault: true, Instructions: true,
	Defaults: service.ServiceOptions{Model: DefaultModel},
	Selects: service.SelectFields{
		service.ModelSelect(
			service.Choice{Value: "Index-Translate-2B"},
			service.Choice{Value: DefaultModel},
			service.Choice{Value: "Index-Translate-35B-A3B"},
		),
	},
	Description: "内置 Bilibili 翻译接口，无需配置凭证",
}

func (Provider) Definition() service.ServiceDefinition {
	d := definition
	d.Selects = d.Selects.Clone()
	return d
}

func (t Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	return t.translate(ctx, req, conn, false, nil)
}

func (t Provider) Stream(ctx context.Context, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	return t.translate(ctx, req, conn, true, emit)
}

func (t Provider) translate(ctx context.Context, req service.Request, conn service.Connection, stream bool, emit func(service.Result)) (service.Result, error) {
	const label = "B站翻译"
	prompt, err := chat.Prepare(req, conn, label, indexTranslationPrompt)
	if err != nil {
		return service.Result{}, err
	}
	prompt.PublicGateway = true
	payload := map[string]any{
		"model":       definition.EffectiveOptions(conn.ServiceOptions).Model,
		"temperature": 0,
		// The public API's reasoning output can otherwise replace the translation.
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
	}
	endpoint := t.Endpoint
	if endpoint == "" {
		endpoint = indexEndpoint
	}
	return prompt.Complete(ctx, t.Client, endpoint, "", payload, stream, emit)
}

func indexTranslationPrompt(req service.Request, target, instructions string) string {
	if instructions == "" {
		return fmt.Sprintf("Translate the following text %s. Output only the translation, with no explanation.\n\n%s",
			service.TranslationDirection(req.SourceLang, target), req.Text)
	}
	// Index-Translate has its own format for supplying translation constraints.
	return fmt.Sprintf("请将以下%s文本译为%s，遵循与翻译要求一致的补充指令。\n\n〖源文〗\n%s\n\n〖约束要求〗\n〖注意〗%s\n\n按指定的目标语言只输出译文。",
		languages.Names[req.SourceLang], languages.Names[req.TargetLang], req.Text, instructions)
}
