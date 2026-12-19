package siliconflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/languages"
	"sotto/internal/providers/internal/chat"
	"sotto/internal/service"
)

const siliconFlowEndpoint = "https://api.siliconflow.cn/v1/chat/completions"

// SiliconFlow uses its own API key and model, with Hunyuan-MT as the default.
type Provider struct {
	Client   *http.Client
	Endpoint string // overrides the endpoint (tests)
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "siliconflow", Name: "硅基流动",
		Model: true, Instructions: true, Modes: true,
		ModeFilter: supportsSiliconModes,
		Defaults:   service.ServiceOptions{Model: DefaultModel},
		Credentials: service.CredentialFields{
			{Name: "key", Label: "API Key", Placeholder: "硅基流动控制台 API Key"},
		},
		Console: "https://cloud.siliconflow.cn/account/ak",
		Note:    "需实名认证，费用及限流以平台为准",
	}
}

func (s Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	return s.translate(ctx, req, conn, false, nil)
}

func (s Provider) Stream(ctx context.Context, req service.Request, conn service.Connection, emit func(service.Result)) (service.Result, error) {
	return s.translate(ctx, req, conn, true, emit)
}

func (s Provider) translate(ctx context.Context, req service.Request, conn service.Connection, stream bool, emit func(service.Result)) (service.Result, error) {
	const label = "硅基流动"
	key := conn.Credentials["key"]
	if !s.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	var single chat.SingleMessage
	if !supportsSiliconModes(conn.Model) {
		single = hunyuanTranslationPrompt
	}
	prompt, err := chat.Prepare(req, conn, label, single)
	if err != nil {
		return service.Result{}, err
	}
	prompt.MapError = mapError
	model := conn.Model
	payload := map[string]any{
		"model":       model,
		"temperature": 0.1,
	}
	// These original Qwen3 models support switching off reasoning. Do not
	// infer that capability for thinking-only variants or unknown models.
	// Keep this list in sync when SiliconFlow adds hybrid-reasoning models.
	switch strings.TrimPrefix(model, "Pro/") {
	case "Qwen/Qwen3-0.6B", "Qwen/Qwen3-1.7B", "Qwen/Qwen3-4B", "Qwen/Qwen3-8B",
		"Qwen/Qwen3-14B", "Qwen/Qwen3-32B", "Qwen/Qwen3-30B-A3B", "Qwen/Qwen3-235B-A22B":
		payload["enable_thinking"] = false
	}
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = siliconFlowEndpoint
	}
	return prompt.Complete(ctx, s.Client, endpoint, key, payload, stream, emit)
}

func supportsSiliconModes(model string) bool {
	model = strings.TrimSpace(model)
	return model != "" && strings.TrimPrefix(model, "Pro/") != DefaultModel
}

const DefaultModel = "tencent/Hunyuan-MT-7B"

func hunyuanTranslationPrompt(req service.Request, target, instructions string) string {
	var prompt string
	if req.SourceLang == "zh-HANS" || req.TargetLang == "zh-HANS" {
		prompt = fmt.Sprintf("把下面的文本翻译成%s，不要额外解释。单词和语言名称也要直接翻译，不要对话或要求补充内容。", languages.Names[req.TargetLang])
	} else {
		prompt = fmt.Sprintf("Translate the following segment into %s, without additional explanation. "+
			"Translate single words and language names directly; do not respond conversationally or ask for more text.", target)
	}
	if preferences := chat.Preferences(instructions); preferences != "" {
		// Mark the source explicitly because preferences can contain blank lines.
		return prompt + preferences + "\n\nSource text:\n" + req.Text
	}
	return prompt + "\n\n" + req.Text
}

func mapError(code, _ string) error {
	// https://docs.siliconflow.cn/docs/userguide/faqs/error-code
	if code == "20012" {
		return errors.New("模型不存在，请检查模型名称")
	}
	return nil
}
