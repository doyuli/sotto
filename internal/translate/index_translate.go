package translate

import (
	"context"
	"net/http"

	"sotto/internal/config"
)

const (
	indexEndpoint = "https://index-translate.bilibili.com/v1/chat/completions"
	indexModel    = "Index-Translate-35B-A3B"
)

// IndexTranslate uses Bilibili's public, unauthenticated translation API.
type IndexTranslate struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

func (IndexTranslate) Name() string { return "index-translate" }

func (IndexTranslate) Available(KeyStore, config.Settings) bool { return true }

func (t IndexTranslate) Translate(ctx context.Context, req Request, k KeyStore, cfg config.Settings) (Result, error) {
	return t.translate(ctx, req, k, cfg, false, nil)
}

func (t IndexTranslate) Stream(ctx context.Context, req Request, k KeyStore, cfg config.Settings, emit func(Result)) (Result, error) {
	return t.translate(ctx, req, k, cfg, true, emit)
}

func (t IndexTranslate) translate(ctx context.Context, req Request, _ KeyStore, cfg config.Settings, stream bool, emit func(Result)) (Result, error) {
	const service = "B站翻译"
	target := englishName(req.TargetLang)
	if target == "" {
		return Result{}, unsupported(service, req.TargetLang)
	}
	messages, err := promptMessages(req, target, t.Name(), cfg)
	if err != nil {
		return Result{}, err
	}
	payload := map[string]any{
		"model":       indexModel,
		"messages":    messages,
		"temperature": 0,
		// The public API's reasoning output can otherwise replace the translation.
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
	}
	endpoint := t.Endpoint
	if endpoint == "" {
		endpoint = indexEndpoint
	}
	choice, err := requestChatCompletion(ctx, t.Client, endpoint, "", payload, service, stream, func(text string) {
		if emit != nil {
			emit(chatResult(t.Name(), config.Translate, text, true))
		}
	})
	return chatResult(t.Name(), config.Translate, choice.Message.Content, false), err
}
