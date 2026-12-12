package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
)

// Keep the v0.3.11 defaults independent of future installation defaults.
type legacyOpenAI struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	BaseURL      string `json:"baseURL"`
	Model        string `json:"model"`
	Instructions string `json:"translationInstructions"`
}

type legacySettings struct {
	Services struct {
		Enabled, Order   []string
		OpenAI           legacyOpenAI
		OpenAICompatible []legacyOpenAI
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
	Hotkeys                                json.RawMessage
	TargetLanguage, Theme, TrayClickAction string
	CopyFormats                            []string
	BodyFontSize                           int
	MinimalTranslation, MinimalAutoHide    bool
	SelectionButton, ProtectClipboard      bool
	OpenAtLogin, AutoUpdate                bool
}

func defaultLegacySettings() legacySettings {
	var old legacySettings
	old.Services.Enabled = []string{"index-translate", "youdaoweb"}
	old.Services.Order = slices.Clone(initialServiceOrder)
	old.Identifier.AutoSplit = true
	old.Bubble.AutoHide = true
	old.History.Enabled, old.History.RetentionDays = true, 30
	old.TargetLanguage, old.Theme, old.TrayClickAction = "zh-HANS", "system", "panel"
	old.BodyFontSize = 14
	old.CopyFormats = []string{"lowerCamel", "upperCamel", "snake", "constant", "kebab"}
	return old
}

func migrateV1ToV2(data []byte) (Settings, error) {
	old := defaultLegacySettings()
	if err := json.Unmarshal(data, &old); err != nil {
		return Settings{}, fmt.Errorf("decode v1 settings: %w", err)
	}

	hotkeys, err := migrateLegacyHotkeys(old.Hotkeys, runtime.GOOS)
	if err != nil {
		return Settings{}, err
	}
	cfg := Settings{Hotkeys: hotkeys, Services: migrateLegacyServices(old)}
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

	return Normalize(cfg), nil
}

func migrateLegacyHotkeys(data json.RawMessage, goos string) (HotkeySettings, error) {
	defaults := HotkeySettings{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+H"}
	if goos == "darwin" {
		defaults = HotkeySettings{Panel: "Option+A", Ocr: "Option+S", Selection: "Option+D", MinimalTranslation: "Option+F", History: "Option+H"}
	}
	if len(data) == 0 {
		return defaults, nil
	}
	stored := defaults.jsonValues()
	if err := json.Unmarshal(data, &stored); err != nil {
		return HotkeySettings{}, fmt.Errorf("decode v1 hotkeys: %w", err)
	}
	// V1 treated empty strings as defaults and null as explicitly unbound.
	binding := func(value *string, fallback string) string {
		if value == nil {
			return ""
		}
		return cmp.Or(*value, fallback)
	}
	return HotkeySettings{
		Panel: binding(stored.Panel, defaults.Panel), Ocr: binding(stored.Ocr, defaults.Ocr),
		OcrText: binding(stored.OcrText, defaults.OcrText), Selection: binding(stored.Selection, defaults.Selection),
		MinimalTranslation: binding(stored.MinimalTranslation, defaults.MinimalTranslation), History: binding(stored.History, defaults.History),
	}, nil
}

func migrateLegacyServices(old legacySettings) ServiceSettings {
	var services ServiceSettings
	custom := make(map[string]legacyOpenAI)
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
	for _, ids := range [][]string{old.Services.Order, old.Services.Enabled, initialServiceOrder, customIDs} {
		for _, id := range ids {
			if id == "" || strings.TrimSpace(id) != id || services.Find(id) != nil {
				continue
			}
			if strings.HasPrefix(id, openAICompatiblePrefix) && custom[id].ID == "" {
				continue
			}
			item := Service{ID: id, Provider: id, Enabled: slices.Contains(old.Services.Enabled, id)}
			if options, ok := custom[id]; ok {
				item.Provider, item.Name, item.BaseURL, item.Model = compatibleProvider, options.Name, options.BaseURL, options.Model
			}
			switch id {
			case "openai":
				item.Provider = compatibleProvider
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
			if item.Provider == compatibleProvider || id == "magpie" || id == "siliconflow" || id == "zhipu" || id == "index-translate" {
				value, exists := old.Services.TranslationInstructions[id]
				if id == "openai" && !exists {
					value = old.Services.OpenAI.Instructions
				}
				item.Prompt.Translate = value
			}
			services = append(services, item)
		}
	}
	return services
}
