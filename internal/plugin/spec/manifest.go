// Package spec defines the manifest shared by native plugins and importers.
package spec

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
)

type Manifest struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Version         string   `json:"version"`
	APIVersion      int      `json:"apiVersion"`
	MinSottoVersion string   `json:"minSottoVersion,omitempty"`
	Author          string   `json:"author,omitempty"`
	Description     string   `json:"description,omitempty"`
	Capabilities    []string `json:"capabilities"`
	Limits          struct {
		TTS struct {
			MaxChars *int `json:"maxChars,omitempty"`
		} `json:"tts,omitzero"`
	} `json:"limits,omitzero"`
	Permissions struct {
		Network []string `json:"network,omitempty"`
	} `json:"permissions,omitzero"`
	Settings map[string]Field `json:"settings,omitempty"`
	Source   Source           `json:"-"`
}

type Field struct {
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	Placeholder string   `json:"placeholder,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitzero"`
	Default     any      `json:"default,omitzero"`
	Options     []Choice `json:"options,omitempty"`
}

type Choice struct {
	Label string `json:"label,omitempty"`
	Value string `json:"value"`
}

func (m Manifest) Fields() []string           { return slices.Sorted(maps.Keys(m.Settings)) }
func (m Manifest) Has(capability string) bool { return slices.Contains(m.Capabilities, capability) }

// The archive format determines the source. A manifest cannot claim another
// plugin namespace by supplying a source field.
type Source string

const (
	SourceSotto Source = "sotto"
	SourceBob   Source = "bob"
)

func (s Source) Valid() bool { return s == SourceSotto || s == SourceBob }

func (s Source) DisplayName() string {
	switch s {
	case SourceSotto:
		return "Sotto"
	case SourceBob:
		return "Bob"
	}
	return string(s)
}

func (m Manifest) Prefix() string { return Prefix(m.Source, m.ID) }
func Prefix(source Source, id string) string {
	// Persisted service IDs and credential names must be independent of UI labels.
	sum := sha256.Sum256([]byte(string(source) + "/" + id))
	return fmt.Sprintf("plugin-%x-", sum[:16])
}

func (f Field) Accepts(v string) bool {
	switch f.Type {
	case "boolean":
		return v == "true" || v == "false"
	case "select":
		return slices.ContainsFunc(f.Options, func(c Choice) bool { return c.Value == v })
	case "text", "multiline":
		return true
	}
	return false
}

func (f Field) Value(values map[string]string, k string) string {
	if v, ok := values[k]; ok {
		return v
	}
	return fmt.Sprint(f.Default)
}
