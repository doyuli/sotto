// Package spec defines the manifest shared by native plugins and importers.
package spec

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
)

type Manifest struct {
	ID, Name, Version, MinSottoVersion, Author, Description string
	APIVersion                                              int
	Capabilities                                            []string
	Permissions                                             struct{ Network []string }
	Settings                                                map[string]Field
	Source                                                  Source `json:"-"`
}

type Field struct {
	Type, Label, Placeholder, Description string
	Required                              bool
	Default                               any
	Options                               []Choice
}

type Choice struct{ Label, Value string }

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

// Namespace is also displayed in the UI. Its spelling is part of the stable account ID.
func (s Source) Namespace() string {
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
	// Keep the credential namespace independent of the lowercase JSON spelling.
	sum := sha256.Sum256([]byte(source.Namespace() + "/" + id))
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
