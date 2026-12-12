package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
)

func migrateV1ToV2(data []byte) (Settings, error) {
	type openAI struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		BaseURL      string `json:"baseURL"`
		Model        string `json:"model"`
		Instructions string `json:"translationInstructions"`
	}
	var old struct {
		Services struct {
			Enabled, Order   []string
			OpenAI           openAI
			OpenAICompatible []openAI
			Magpie           struct {
				Port  int
				Model string
			}
			SiliconFlow, Zhipu            struct{ Model string }
			TranslationInstructions       map[string]string
			GlobalTranslationInstructions string
		}
		Identifier struct {
			AutoSplit, StripCodeComments, StripMarkdown, FlattenNewlines bool
		}
		Bubble  struct{ AutoHide bool }
		History struct {
			Enabled       bool
			RetentionDays int
		}
		Hotkeys                                                                                         json.RawMessage
		TargetLanguage, Theme, TrayClickAction                                                          string
		CopyFormats                                                                                     []string
		BodyFontSize                                                                                    int
		MinimalTranslation, MinimalAutoHide, SelectionButton, ProtectClipboard, OpenAtLogin, AutoUpdate bool
	}
	// Sparse files inherit the defaults of the format they were written in.
	builtins := []string{"index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "deepl", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}
	old.Services.Enabled = []string{"index-translate", "youdaoweb"}
	old.Services.Order = slices.Clone(builtins)
	old.Identifier.AutoSplit = true
	old.Bubble.AutoHide = true
	old.History.Enabled, old.History.RetentionDays = true, 30
	old.TargetLanguage, old.Theme, old.TrayClickAction = "zh-HANS", "system", "panel"
	old.BodyFontSize = 14
	old.CopyFormats = []string{"lowerCamel", "upperCamel", "snake", "constant", "kebab"}
	if err := json.Unmarshal(data, &old); err != nil {
		return Settings{}, fmt.Errorf("decode v1 settings: %w", err)
	}

	defaults := HotkeySettings{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+H"}
	if runtime.GOOS == "darwin" {
		defaults = HotkeySettings{Panel: "Option+A", Ocr: "Option+S", Selection: "Option+D", MinimalTranslation: "Option+F", History: "Option+H"}
	}
	cfg := Settings{Hotkeys: defaults}
	if len(old.Hotkeys) != 0 {
		stored := defaults.jsonValues()
		if err := json.Unmarshal(old.Hotkeys, &stored); err != nil {
			return Settings{}, fmt.Errorf("decode v1 hotkeys: %w", err)
		}
		cfg.Hotkeys = stored.bindings()
		for _, entry := range []struct {
			id    string
			value *string
		}{
			{"panel", stored.Panel}, {"ocr", stored.Ocr}, {"ocrText", stored.OcrText},
			{"selection", stored.Selection}, {"minimalTranslation", stored.MinimalTranslation}, {"history", stored.History},
		} {
			if entry.value != nil && *entry.value == "" {
				cfg.Hotkeys.Set(entry.id, defaults.Get(entry.id))
			}
		}
	}

	cfg.App = AppSettings{OpenAtLogin: old.OpenAtLogin, AutoUpdate: old.AutoUpdate, TrayClickAction: old.TrayClickAction}
	cfg.Appearance = AppearanceSettings{Theme: old.Theme, BodyFontSize: old.BodyFontSize}
	cfg.Selection = SelectionSettings{ShowButton: old.SelectionButton, ProtectClipboard: old.ProtectClipboard}
	cfg.History = HistorySettings{Enabled: old.History.Enabled, RetentionDays: old.History.RetentionDays}
	t := &cfg.Translation
	t.TargetLanguage, t.Instructions, t.CopyFormats = old.TargetLanguage, old.Services.GlobalTranslationInstructions, old.CopyFormats
	t.SetMinimal(old.MinimalTranslation)
	t.Bubble.AutoHide, t.Minimal.AutoHide = old.Bubble.AutoHide, old.MinimalAutoHide
	t.Input = InputSettings{SplitIdentifiers: old.Identifier.AutoSplit, StripCommentMarkers: old.Identifier.StripCodeComments,
		StripMarkdown: old.Identifier.StripMarkdown, FlattenNewlines: old.Identifier.FlattenNewlines}

	custom := make(map[string]openAI)
	var customIDs []string
	for _, item := range old.Services.OpenAICompatible {
		id := strings.TrimSpace(item.ID)
		if id == "openai" || !IsOpenAICompatibleID(id) || custom[id].ID != "" {
			continue
		}
		item.ID = id
		custom[id] = item
		customIDs = append(customIDs, id)
	}
	for _, ids := range [][]string{old.Services.Order, old.Services.Enabled, builtins, customIDs} {
		for _, id := range ids {
			if id == "" || strings.TrimSpace(id) != id || cfg.Services.Find(id) != nil {
				continue
			}
			if strings.HasPrefix(id, openAICompatiblePrefix) && custom[id].ID == "" {
				continue
			}
			item := defaultService(id)
			item.Enabled = slices.Contains(old.Services.Enabled, id)
			if options, ok := custom[id]; ok {
				item.Provider, item.Name, item.BaseURL, item.Model = compatibleProvider, options.Name, options.BaseURL, options.Model
			}
			switch id {
			case "openai":
				options := old.Services.OpenAI
				item.Name, item.BaseURL, item.Model = options.Name, options.BaseURL, options.Model
			case "magpie":
				item.Port, item.Model = old.Services.Magpie.Port, old.Services.Magpie.Model
			case "siliconflow":
				item.Model = cmp.Or(strings.TrimSpace(old.Services.SiliconFlow.Model), "tencent/Hunyuan-MT-7B")
			case "zhipu":
				item.Model = cmp.Or(strings.TrimSpace(old.Services.Zhipu.Model), "glm-4.7-flash")
			}
			if item.Provider == compatibleProvider {
				item.BaseURL = cmp.Or(strings.TrimSpace(item.BaseURL), "https://api.openai.com/v1")
				item.Model = cmp.Or(strings.TrimSpace(item.Model), "gpt-4o-mini")
			}
			if SupportsTranslationInstructions(id) {
				value, exists := old.Services.TranslationInstructions[id]
				if id == "openai" && !exists {
					value = old.Services.OpenAI.Instructions
				}
				item.Prompt.Translate = value
			}
			cfg.Services = append(cfg.Services, item)
		}
	}
	return Normalize(cfg), nil
}
