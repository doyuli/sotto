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
	Bob                                                     bool `json:"-"`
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
func (m Manifest) Source() string {
	if m.Bob {
		return "Bob"
	}
	return "Sotto"
}

func (m Manifest) Prefix() string { return Prefix(m.Source(), m.ID) }
func Prefix(source, id string) string {
	sum := sha256.Sum256([]byte(source + "/" + id))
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
