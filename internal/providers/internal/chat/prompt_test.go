package chat

import (
	"strings"
	"testing"

	"sotto/internal/service"
)

func TestPromptExpansionLimit(t *testing.T) {
	// Repeated language names can also expand a small template past the budget.
	req := service.Request{Text: strings.Repeat("x", 18000), TargetLang: "zh-HANS"}
	for _, template := range []string{strings.Repeat("{{text}}", 100), strings.Repeat("{{target}}", 60000)} {
		if _, err := Prepare(req, service.Connection{Mode: service.Custom, Instructions: template}, "test", nil); err == nil {
			t.Fatal("accepted oversized prompt")
		}
	}
}

func TestPromptTargetLanguages(t *testing.T) {
	// A missing English label would make a supported target unusable in chat.
	for _, code := range []string{"zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"} {
		if _, err := Prepare(service.Request{Text: "test", TargetLang: code}, service.Connection{}, "test", nil); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}

func TestPromptVariablesAndRoles(t *testing.T) {
	// Selected text can contain template syntax and should never reach system instructions.
	req := service.Request{SourceLang: "auto", TargetLang: "zh-HANS", Text: "正文 {{source}} {{target}} {{text}}"}
	for _, tc := range []struct {
		mode                       service.PromptMode
		instructions, system, user string
	}{
		{service.Translate, "global {{source}} {{target}}", "global auto Simplified Chinese", req.Text},
		{service.Translate, "translate {{text}}", "Translate the user's input", "translate " + req.Text},
		{service.Polish, "", "Polish", req.Text},
		{service.Polish, "tone {{target}}", "tone Simplified Chinese", req.Text},
		{service.Summarize, "short {{text}}", "Summarize", "short " + req.Text},
		{service.Custom, "{{target}} {{other}}", "Simplified Chinese {{other}}", req.Text},
		{service.Custom, "{{source}}:{{text}}!", "", "auto:" + req.Text + "!"},
		{service.Custom, "{{text}} / {{text}}", "", req.Text + " / " + req.Text},
	} {
		prompt, err := Prepare(req, service.Connection{Mode: tc.mode, Instructions: tc.instructions}, "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		messages := prompt.messages
		if tc.system == "" {
			if len(messages) != 1 {
				t.Fatalf("unexpected built-in: %v", messages)
			}
		} else {
			if len(messages) != 2 || messages[0].Role != "system" {
				t.Fatalf("roles: %+v", messages)
			}
			system := messages[0].Content
			if !strings.Contains(system, tc.system) || strings.Contains(system, req.Text) {
				t.Fatalf("unexpected system message: %q", system)
			}
			if tc.mode == service.Custom && system != tc.system {
				t.Fatalf("custom prompt was modified: %q", system)
			}
		}
		if last := messages[len(messages)-1]; last.Role != "user" || last.Content != tc.user {
			t.Fatalf("messages: %+v", messages)
		}
	}
}
