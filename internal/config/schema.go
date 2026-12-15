package config

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"sotto/internal/usermessage"
)

const schemaVersion = 2
const compatibleProvider = "openai-compatible"

// Frozen service list shared by v0.3.11 and the first public backup format.
var initialServiceOrder = []string{"index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "deepl", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}

var errSettingsVersion = usermessage.New("设置版本无效或当前版本不支持，请检查文件或升级 Sotto")

// settingsDocument uses the v2 field tags without recursing into Settings' JSON methods.
type settingsDocument Settings

func (s Settings) MarshalJSON() ([]byte, error) {
	if err := s.OCR.validate(); err != nil {
		return nil, err
	}
	if err := s.Services.validate(); err != nil {
		return nil, err
	}
	return jsonv2.Marshal(settingsDocument(Normalize(s)))
}

func (s *Settings) UnmarshalJSON(data []byte) error {
	cfg, _, err := decodeSettings(data)
	if err == nil {
		*s = cfg
	}
	return err
}

// decodeSettings returns the source version so Load can rewrite a legacy file.
func decodeSettings(data []byte) (Settings, int, error) {
	var header *struct {
		Version json.RawMessage `json:"schemaVersion"`
	}
	if err := jsonv2.Unmarshal(data, &header); err != nil {
		return Settings{}, 0, fmt.Errorf("read settings version: %w", err)
	}
	if header == nil {
		return Settings{}, 0, errors.New("missing settings object")
	}
	version := 1
	if header.Version != nil {
		version = 0
		if err := json.Unmarshal(header.Version, &version); err != nil {
			return Settings{}, 0, errSettingsVersion
		}
	}
	switch version {
	case 1:
		cfg, err := migrateV1ToV2(data)
		return cfg, version, err
	case schemaVersion:
		cfg, err := decodeV2(data)
		return cfg, version, err
	default:
		return Settings{}, version, errSettingsVersion
	}
}

func decodeV2(data []byte) (Settings, error) {
	cfg := Default()
	if err := jsonv2.Unmarshal(data, (*settingsDocument)(&cfg)); err != nil {
		return Settings{}, fmt.Errorf("decode settings: %w", err)
	}
	if err := cfg.OCR.validate(); err != nil {
		return Settings{}, err
	}
	if err := cfg.Services.validate(); err != nil {
		return Settings{}, err
	}
	return Normalize(cfg), nil
}

func (services ServiceSettings) validate() error {
	seen := make(map[string]bool, len(services))
	for _, item := range services {
		id := item.ID
		if id == "" || strings.TrimSpace(id) != id || seen[id] || item.Provider == "" {
			return usermessage.New("设置包含无效或重复的服务")
		}
		seen[id] = true
		if IsOpenAICompatibleID(id) != (item.Provider == compatibleProvider) ||
			(slices.Contains(builtinServiceOrder, id) && item.Provider != defaultService(id).Provider) {
			return usermessage.New("服务标识与提供方不匹配")
		}
	}
	return nil
}

type hotkeySettingsJSON struct {
	Panel              *string `json:"panel"`
	Ocr                *string `json:"ocr"`
	OcrText            *string `json:"ocrText"`
	Selection          *string `json:"selection"`
	MinimalTranslation *string `json:"minimalTranslation"`
	History            *string `json:"history"`
}

func (h HotkeySettings) jsonValues() hotkeySettingsJSON {
	encode := func(value string) *string {
		if value == "" {
			return nil
		}
		return &value
	}
	return hotkeySettingsJSON{
		Panel:              encode(h.Panel),
		Ocr:                encode(h.Ocr),
		OcrText:            encode(h.OcrText),
		Selection:          encode(h.Selection),
		MinimalTranslation: encode(h.MinimalTranslation),
		History:            encode(h.History),
	}
}

func (h HotkeySettings) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(h.jsonValues())
}

func (h *HotkeySettings) UnmarshalJSON(data []byte) error {
	// Missing actions use platform defaults. A null action clears the binding.
	defaults := defaultHotkeys(runtime.GOOS)
	stored := defaults.jsonValues()
	if err := jsonv2.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("decode hotkeys: %w", err)
	}
	*h = stored.bindings()
	return nil
}

func (stored hotkeySettingsJSON) bindings() HotkeySettings {
	decode := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}
	return HotkeySettings{
		Panel:              decode(stored.Panel),
		Ocr:                decode(stored.Ocr),
		OcrText:            decode(stored.OcrText),
		Selection:          decode(stored.Selection),
		MinimalTranslation: decode(stored.MinimalTranslation),
		History:            decode(stored.History),
	}
}
