package config

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/usermessage"
)

const schemaVersion = 2

// Frozen service list for migrating v0.3.11 settings.
var initialServiceOrder = []string{"index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "deepl", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}

var errSettingsVersion = usermessage.New("设置版本无效或当前版本不支持，请检查文件或升级 Sotto")

// settingsDocument uses the v2 field tags without recursing into Settings' JSON methods.
type settingsDocument Settings

type pluginIdentity struct {
	Source plugin.Source `json:"source"`
	ID     string        `json:"id"`
}

func (s Settings) validateStored() error {
	installed := make(map[pluginIdentity]bool, len(s.Plugins))
	for _, g := range s.Plugins {
		key := pluginIdentity{g.Source, g.ID}
		if installed[key] {
			return usermessage.New("设置包含重复的插件安装记录")
		}
		installed[key] = true
	}
	seen := make(map[string]bool)
	for _, item := range s.Services {
		if err := item.validateStored(); err != nil {
			return err
		}
		if seen[item.ID] {
			return usermessage.New("设置包含重复的服务")
		}
		seen[item.ID] = true
	}
	clear(seen)
	for _, item := range s.OCR.Services {
		if err := item.validateStored(); err != nil {
			return err
		}
		if seen[item.ID] {
			return usermessage.New("设置包含重复的文字识别服务")
		}
		seen[item.ID] = true
	}
	return s.Speech.validate()
}

func (s Settings) MarshalJSON() ([]byte, error) {
	if err := s.validateStored(); err != nil {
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
	if err := cfg.validateStored(); err != nil {
		return Settings{}, err
	}
	return Normalize(cfg), nil
}

// New providers may use different option and prompt types. Keep their
// identity without copying opaque fields into settings-only backups.
type serviceIdentity struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

func (s *Service) UnmarshalJSON(data []byte) error {
	var ref serviceIdentity
	if err := jsonv2.Unmarshal(data, &ref); err != nil {
		return err
	}
	item := Service{ID: ref.ID, Provider: ref.Provider, Name: ref.Name}
	if ref.Provider == plugin.Provider || item.Supported() {
		type document Service
		if err := jsonv2.Unmarshal(data, (*document)(&item)); err != nil {
			return err
		}
	}
	*s = item
	return nil
}

// Storage checks protect identity and the on-disk format. Missing options
// can be repaired in the editor and must not block unrelated preference saves.
func (s Service) validateStored() error {
	if s.ID == "" || strings.TrimSpace(s.ID) != s.ID || strings.TrimSpace(s.Provider) == "" {
		return usermessage.New("设置包含无效的服务")
	}
	if s.Provider == plugin.Provider {
		if !s.Plugin.Valid(s.ID) {
			return usermessage.New("插件服务标识无效")
		}
		return nil
	}
	if strings.HasPrefix(s.ID, "plugin-") || !s.Plugin.IsZero() {
		return usermessage.New("插件提供方无效")
	}
	d := translationDefinition(s.ID)
	// Keep unknown pairs for newer versions, but never let either half of a
	// known identity claim a different credential namespace.
	if d.ID == "" && !slices.ContainsFunc(translationDefinitions, func(def ServiceDefinition) bool {
		return def.Provider == s.Provider
	}) {
		return nil
	}
	if d.Provider != s.Provider {
		return usermessage.New("服务标识与提供方不匹配")
	}
	return nil
}

// Decode the rest of the document normally, deferring services and their grants.
// A failure outside those lists still needs the usual damaged-file recovery.
func recoverServices(data []byte) (Settings, error) {
	var doc struct {
		settingsDocument
		Plugins  json.RawMessage `json:"plugins"`
		Services json.RawMessage `json:"services"`
		Speech   struct {
			SpeechSettings
			Services json.RawMessage `json:"services"`
		} `json:"speech"`
		OCR struct {
			OCRSettings
			Services json.RawMessage `json:"services"`
		} `json:"ocr"`
	}
	doc.settingsDocument = settingsDocument(Default())
	doc.Speech.SpeechSettings = Default().Speech
	if err := jsonv2.Unmarshal(data, &doc); err != nil {
		return Settings{}, fmt.Errorf("recover settings: %w", err)
	}
	cfg := Settings(doc.settingsDocument)
	for _, row := range uniqueRows[pluginIdentity](doc.Plugins) {
		var installed plugin.Installation
		if jsonv2.Unmarshal(row, &installed) == nil {
			cfg.Plugins = append(cfg.Plugins, installed)
		}
	}
	type serviceID struct {
		ID string `json:"id"`
	}
	if doc.Services != nil {
		cfg.Services = nil
		for _, row := range uniqueRows[serviceID](doc.Services) {
			var item Service
			if jsonv2.Unmarshal(row, &item) == nil && item.validateStored() == nil {
				cfg.Services = append(cfg.Services, item)
			}
		}
	}
	cfg.Speech = doc.Speech.SpeechSettings
	for _, row := range uniqueRows[serviceID](doc.Speech.Services) {
		var item SpeechService
		if jsonv2.Unmarshal(row, &item) == nil && item.validateStored() == nil {
			cfg.Speech.Services = append(cfg.Speech.Services, item)
		}
	}
	cfg.OCR = doc.OCR.OCRSettings
	for _, row := range uniqueRows[serviceID](doc.OCR.Services) {
		var item OCRService
		if jsonv2.Unmarshal(row, &item) == nil && item.validateStored() == nil {
			cfg.OCR.Services = append(cfg.OCR.Services, item)
		}
	}
	return Normalize(cfg), nil
}

// Check identity before decoding options or grants. Even a malformed duplicate
// must not decide which endpoint or package inherits saved credentials or permissions.
func uniqueRows[ID comparable](data []byte) []json.RawMessage {
	var rows []json.RawMessage
	if len(data) == 0 || jsonv2.Unmarshal(data, &rows) != nil {
		return nil
	}
	first := make(map[ID]int)
	for i, row := range rows {
		var ref ID
		if jsonv2.Unmarshal(row, &ref) != nil {
			rows[i] = nil
		} else if prev, found := first[ref]; found {
			rows[prev], rows[i] = nil, nil
		} else {
			first[ref] = i
		}
	}
	return slices.DeleteFunc(rows, func(row json.RawMessage) bool { return row == nil })
}

type hotkeySettingsJSON struct {
	Panel              *string `json:"panel"`
	Ocr                *string `json:"ocr"`
	Screenshot         *string `json:"screenshot"`
	Pin                *string `json:"pin"`
	ImageTranslate     *string `json:"imageTranslate"`
	OcrText            *string `json:"ocrText"`
	Selection          *string `json:"selection"`
	TranslateReplace   *string `json:"translateReplace"`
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
		Screenshot:         encode(h.Screenshot),
		Pin:                encode(h.Pin),
		ImageTranslate:     encode(h.ImageTranslate),
		OcrText:            encode(h.OcrText),
		Selection:          encode(h.Selection),
		TranslateReplace:   encode(h.TranslateReplace),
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
		Screenshot:         decode(stored.Screenshot),
		Pin:                decode(stored.Pin),
		ImageTranslate:     decode(stored.ImageTranslate),
		OcrText:            decode(stored.OcrText),
		Selection:          decode(stored.Selection),
		TranslateReplace:   decode(stored.TranslateReplace),
		MinimalTranslation: decode(stored.MinimalTranslation),
		History:            decode(stored.History),
	}
}
