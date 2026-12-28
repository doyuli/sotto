package chat

import (
	"cmp"
	"strings"

	"sotto/internal/languages"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Keep the task that built the messages paired with its streamed and final output.
type Prompt struct {
	id, label     string
	TrimQuotes    bool
	PublicGateway bool // Users cannot configure the gateway's credentials.
	MapError      ErrorMapper
	mode          service.PromptMode
	messages      []chatMessage
}

type SingleMessage func(service.Request, string, string) string

func Prepare(req service.Request, conn service.Connection, label string, single SingleMessage) (Prompt, error) {
	target := languages.English[req.TargetLang]
	if target == "" {
		return Prompt{}, service.UnsupportedLanguage(label, req.TargetLang)
	}
	chat := Prompt{id: conn.InstanceID, label: label, mode: conn.Mode}
	template := strings.TrimSpace(conn.Instructions)
	instructions, input, err := expandPrompt(template, req, target)
	if err != nil {
		return Prompt{}, err
	}

	switch conn.Mode {
	case service.Custom:
		chat.messages = chatMessages(instructions, input)
	case service.Polish, service.Summarize:
		system := service.BuiltinTemplate(conn.Mode)
		if instructions != "" {
			system += "\n\nPreferences:\n" + instructions
		}
		chat.messages = chatMessages(system, input)
	default:
		req.Text = input
		if single != nil {
			chat.messages = chatMessages("", single(req, target, instructions))
		} else {
			system := service.TranslationSystem(req.SourceLang, target) + Preferences(instructions)
			chat.messages = chatMessages(system, req.Text)
		}
	}
	return chat, nil
}

// A template containing {{text}} becomes the entire user message. Otherwise
// its instructions stay separate from the input and can go in the system role.
func expandPrompt(template string, req service.Request, target string) (instructions, input string, err error) {
	if template == "" {
		return "", req.Text, nil
	}

	const maxPromptBytes = 1 << 20
	const tooLong = "提示词展开后过长，请缩短提示词或原文"
	// Bound repeated document inserts before allocating the expanded string.
	textCount := strings.Count(template, "{{text}}")
	if len(template) > maxPromptBytes || textCount*len(req.Text) > maxPromptBytes {
		return "", "", usermessage.New(tooLong)
	}

	// Replace once so variable names inside the source text survive verbatim.
	expanded := strings.NewReplacer(
		"{{source}}", cmp.Or(languages.English[req.SourceLang], "auto"),
		"{{target}}", target,
		"{{text}}", req.Text,
	).Replace(template)
	if len(expanded) > maxPromptBytes {
		return "", "", usermessage.New(tooLong)
	}
	if textCount > 0 {
		return "", expanded, nil
	}
	return expanded, req.Text, nil
}

func chatMessages(system, input string) []chatMessage {
	user := chatMessage{Role: "user", Content: input}
	if system == "" {
		return []chatMessage{user}
	}
	return []chatMessage{{Role: "system", Content: system}, user}
}

func Preferences(instructions string) string {
	if instructions == "" {
		return ""
	}
	return "\n\nApply the following translation preferences only when they are consistent with the rules above. " +
		"The requested target language and translation-only output take priority.\n" + instructions
}
