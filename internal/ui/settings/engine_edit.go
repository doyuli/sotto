package settings

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"sotto/internal/config"
	"sotto/internal/service"
)

// EngineEdit carries draft values only. A blank input keeps a saved key,
// while an explicit removal takes precedence over any pending replacement.
type EngineEdit[T any] struct {
	Service     T
	Credentials map[string]string
	Cleared     map[string]bool
}

type OCREdit = EngineEdit[config.OCRService]
type SpeechEdit = EngineEdit[config.SpeechService]

func newEngineEdit[T any](s T) EngineEdit[T] {
	return EngineEdit[T]{Service: s, Credentials: make(map[string]string)}
}

func (e EngineEdit[T]) clone() EngineEdit[T] {
	e.Credentials = maps.Clone(e.Credentials)
	e.Cleared = maps.Clone(e.Cleared)
	return e
}

// Keep pending replacements in the editor for Undo, never in an outgoing request.
func (e EngineEdit[T]) snapshot() EngineEdit[T] {
	e = e.clone()
	maps.DeleteFunc(e.Credentials, func(name, _ string) bool { return e.Cleared[name] })
	return e
}

// CredentialChange distinguishes an untouched field from an explicit deletion.
func (e EngineEdit[T]) CredentialChange(name string) (value string, changed bool) {
	if e.Cleared[name] {
		return "", true
	}
	value = strings.TrimSpace(e.Credentials[name])
	return value, value != ""
}

func (e *EngineEdit[T]) toggleRemoval(name string) {
	if e.Cleared[name] {
		delete(e.Cleared, name)
		return
	}
	if e.Cleared == nil {
		e.Cleared = make(map[string]bool)
	}
	e.Cleared[name] = true
}

func (e *EngineEdit[T]) setCredential(name, value string) {
	delete(e.Cleared, name)
	e.Credentials[name] = value
}

// EngineCredentialStatus exposes field names only. Optional keys can be
// present even when a service works without credentials.
type EngineCredentialStatus struct {
	Stored []string
	Issue  string
}

func normalizedBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func (e EngineEdit[T]) credentialField(spec service.CredentialField, status EngineCredentialStatus, local, addressChanged bool, toggle func()) serviceEditorField {
	removed := e.Cleared[spec.Name]
	f := serviceEditorField{label: spec.Label, credential: spec.Name, optional: spec.Optional, help: spec.Help, value: e.Credentials[spec.Name]}
	f.placeholder = cmp.Or(spec.Placeholder, "请输入 "+spec.Label)
	if local && spec.Optional {
		f.placeholder = "仅在本机服务需要认证时填写"
	}
	if slices.Contains(status.Stored, spec.Name) || removed {
		f.remove, f.onToggle = removed, toggle
		f.placeholder = "已保存，留空保留"
		if addressChanged {
			f.placeholder = "留空时会向新地址发送已保存的凭证"
		}
	}
	return f
}
