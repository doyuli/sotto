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

	// Only overwrite preferences that existed in v1 so new fields inherit current defaults.
	cfg := Default()
	hotkeys, err := migrateLegacyHotkeys(old.Hotkeys, runtime.GOOS, cfg.Hotkeys)
	if err != nil {
		return Settings{}, err
	}
	cfg.Hotkeys = hotkeys
	cfg.Services = migrateLegacyServices(old)
	cfg.App.OpenAtLogin, cfg.App.AutoUpdate = old.OpenAtLogin, old.AutoUpdate
	cfg.App.TrayClickAction = old.TrayClickAction
	cfg.Appearance.Theme, cfg.Appearance.BodyFontSize = old.Theme, old.BodyFontSize
	cfg.Selection.ShowButton, cfg.Selection.ProtectClipboard = old.SelectionButton, old.ProtectClipboard
	cfg.History.Enabled, cfg.History.RetentionDays = old.History.Enabled, old.History.RetentionDays
	t := &cfg.Translation
	t.TargetLanguage, t.Instructions, t.CopyFormats = old.TargetLanguage, old.Services.GlobalTranslationInstructions, old.CopyFormats
	t.SetMinimal(old.MinimalTranslation)
	t.Bubble.AutoHide, t.Minimal.AutoHide = old.Bubble.AutoHide, old.MinimalAutoHide
	t.Input.SplitIdentifiers = old.Identifier.AutoSplit
	t.Input.StripCommentMarkers = old.Identifier.StripCodeComments
	t.Input.StripMarkdown = old.Identifier.StripMarkdown
	t.Input.FlattenNewlines = old.Identifier.FlattenNewlines

	return Normalize(cfg), nil
}

func migrateLegacyHotkeys(data json.RawMessage, goos string, defaults HotkeySettings) (HotkeySettings, error) {
	prefix := "Ctrl+Alt+"
	if goos == "darwin" {
		prefix = "Option+"
	}
	defaults.Panel, defaults.Ocr, defaults.Selection = prefix+"A", prefix+"S", prefix+"D"
	defaults.MinimalTranslation, defaults.History = prefix+"F", prefix+"H"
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
	defaults.Panel = binding(stored.Panel, defaults.Panel)
	defaults.Ocr = binding(stored.Ocr, defaults.Ocr)
	defaults.Screenshot = binding(stored.Screenshot, defaults.Screenshot)
	defaults.Pin = binding(stored.Pin, defaults.Pin)
	defaults.ImageTranslate = binding(stored.ImageTranslate, defaults.ImageTranslate)
	defaults.OcrText = binding(stored.OcrText, defaults.OcrText)
	defaults.Selection = binding(stored.Selection, defaults.Selection)
	defaults.TranslateReplace = binding(stored.TranslateReplace, defaults.TranslateReplace)
	defaults.MinimalTranslation = binding(stored.MinimalTranslation, defaults.MinimalTranslation)
	defaults.History = binding(stored.History, defaults.History)
	return defaults, nil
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
