// Package service defines translation contracts and the credentials shared with online OCR.
package service

import (
	"encoding/hex"
	"slices"
	"strings"
)

// Credentials contains only the provider-local fields for one operation.
type Credentials map[string]string

// CredentialField describes a field, never its value.
type CredentialField struct {
	Name, Label, Placeholder, Help string
	Optional                       bool
}

type CredentialFields []CredentialField

func (fields CredentialFields) Complete(get func(string) string) bool {
	_, missing := fields.Missing(get)
	return !missing
}

func (fields CredentialFields) Missing(get func(string) string) (CredentialField, bool) {
	for _, f := range fields {
		if !f.Optional && (get == nil || strings.TrimSpace(get(f.Name)) == "") {
			return f, true
		}
	}
	return CredentialField{}, false
}

func (c Credentials) Get(name string) string { return c[name] }

// Scope copies only declared fields. Never pass a lookup callback to a protocol.
func (fields CredentialFields) Scope(get func(string) string) Credentials {
	if len(fields) == 0 || get == nil {
		return nil
	}
	c := make(Credentials, len(fields))
	for _, f := range fields {
		c[f.Name] = get(f.Name)
	}
	return c
}

func CredentialName(id, field string) string {
	// Encode case-sensitive field names for the Windows credential store.
	if strings.HasPrefix(id, "plugin-") || strings.HasPrefix(id, "ocr-plugin-") || strings.HasPrefix(id, "tts-plugin-") {
		field = hex.EncodeToString([]byte(field))
	}
	return id + "-" + field
}

func (fields CredentialFields) ClearsRequired(cleared map[string]bool) bool {
	for _, f := range fields {
		if !f.Optional && cleared[f.Name] {
			return true
		}
	}
	return false
}

func (fields CredentialFields) Required(name string) bool {
	return slices.ContainsFunc(fields, func(f CredentialField) bool { return f.Name == name && !f.Optional })
}

func (fields CredentialFields) Bind(id string) CredentialFields {
	out := slices.Clone(fields)
	for i := range out {
		out[i].Name = CredentialName(id, out[i].Name)
	}
	return out
}
