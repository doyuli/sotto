// Package bob adapts Bob plugin metadata and CommonJS modules for Sotto.
package bob

import (
	"encoding/json"
	"strings"

	"sotto/internal/plugin/spec"
	"sotto/internal/usermessage"
)

const (
	Extension = ".bobplugin"
	Metadata  = "info.json"
	Entry     = "main.js"
)

// Convert maps info.json into the same manifest that the host validates for native plugins.
func Convert(data []byte) (spec.Manifest, error) {
	var info struct {
		Identifier, Name, Version, Category, Author, Summary string
		Options                                              []struct {
			Identifier, Type, Title, Desc, DefaultValue string
			TextConfig                                  struct {
				Type, PlaceholderText string
				Height                int
			}
			MenuValues []struct{ Title, Value string }
		}
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return spec.Manifest{}, usermessage.New("Bob 插件信息无效")
	}
	capabilities, err := spec.SingleCapability(info.Category)
	if err != nil {
		return spec.Manifest{}, err
	}
	m := spec.Manifest{
		ID: info.Identifier, Name: info.Name, Version: info.Version,
		Author: info.Author, Description: info.Summary, APIVersion: 1, Source: spec.SourceBob,
		Capabilities: capabilities, Settings: map[string]spec.Field{},
	}
	for _, o := range info.Options {
		if _, ok := m.Settings[o.Identifier]; ok {
			return m, usermessage.New("Bob 插件配置项重复")
		}
		f := spec.Field{Type: "text", Label: o.Title, Description: o.Desc, Default: o.DefaultValue, Placeholder: o.TextConfig.PlaceholderText}
		switch o.Type {
		case "menu":
			f.Type = "select"
			for _, v := range o.MenuValues {
				f.Options = append(f.Options, spec.Choice{Label: v.Title, Value: v.Value})
			}
		case "text":
			if o.TextConfig.Type == "secure" || strings.Contains(strings.ToLower(o.Identifier), "header") {
				f.Type = "secret"
				f.Default = ""
			} else if o.TextConfig.Height >= 80 {
				f.Type = "multiline"
			}
		default:
			return m, usermessage.New("此 Bob 插件使用了暂不支持的配置类型")
		}
		m.Settings[o.Identifier] = f
	}
	return m, nil
}
