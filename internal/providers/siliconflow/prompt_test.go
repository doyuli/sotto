package siliconflow

import (
	"fmt"
	"strings"
	"testing"

	"sotto/internal/languages"
	"sotto/internal/providers/internal/testhttp"
)

func TestChatPrompts(t *testing.T) {
	build := func(endpoint string) testhttp.ChatProvider { return Provider{Endpoint: endpoint} }
	for _, model := range []string{DefaultModel, "Pro/" + DefaultModel} {
		t.Run(model, func(t *testing.T) { testhttp.CheckChatPrompts(t, model, build, checkHunyuanMessages) })
	}
	t.Run("Qwen", func(t *testing.T) {
		testhttp.CheckChatPrompts(t, "Qwen/Qwen3-8B", build, testhttp.CheckStandardMessages)
	})
}

func checkHunyuanMessages(t *testing.T, input testhttp.PromptCase, messages []testhttp.Message) {
	t.Helper()
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Fatalf("Hunyuan requires one user message: %+v", messages)
	}
	separator := "\n\n"
	if input.Preferences != "" {
		separator = "\n\nSource text:\n"
	}
	instructions, source, ok := strings.Cut(messages[0].Content, separator)
	if !ok || source != input.Text {
		t.Errorf("Hunyuan source = %q, want original %q", source, input.Text)
	}
	baseline := fmt.Sprintf("Translate the following segment into %s, without additional explanation. Translate single words and language names directly; do not respond conversationally or ask for more text.", languages.English[input.Target])
	if input.Source == "zh-HANS" || input.Target == "zh-HANS" {
		baseline = fmt.Sprintf("把下面的文本翻译成%s，不要额外解释。单词和语言名称也要直接翻译，不要对话或要求补充内容。", languages.Names[input.Target])
	}
	testhttp.CheckSupplementedPrompt(t, instructions, baseline, input.Preferences)
}
