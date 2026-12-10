// Package config stores the app's settings in a JSON file under the user
// data directory. Service credentials are not part of it: they live in the
// system keyring (see internal/keys).
package config

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"sotto/internal/languages"
	"sotto/internal/naming"
)

const openAICompatiblePrefix = "openai-"

// ServiceSettings configures which translation services run, and the order
// the bubble shows their cards in.
type ServiceSettings struct {
	Enabled                       []string          `json:"enabled"`
	Order                         []string          `json:"order"`
	OpenAI                        OpenAIOptions     `json:"openai"`
	OpenAICompatible              []OpenAIOptions   `json:"openaiCompatible,omitempty"`
	Magpie                        MagpieOptions     `json:"magpie"`
	SiliconFlow                   ModelOptions      `json:"siliconflow"`
	Zhipu                         ModelOptions      `json:"zhipu"`
	TranslationInstructions       map[string]string `json:"translationInstructions,omitempty"`
	OverrideBuiltinPrompt         map[string]bool   `json:"overrideBuiltinPrompt,omitempty"`
	GlobalOverrideBuiltinPrompt   bool              `json:"globalOverrideBuiltinPrompt,omitempty"`
	GlobalTranslationInstructions string            `json:"globalTranslationInstructions,omitempty"`
}

// Clone isolates editable service options from settings already published to readers.
func (s ServiceSettings) Clone() ServiceSettings {
	s.Enabled = slices.Clone(s.Enabled)
	s.Order = slices.Clone(s.Order)
	s.OpenAICompatible = slices.Clone(s.OpenAICompatible)
	s.OverrideBuiltinPrompt = maps.Clone(s.OverrideBuiltinPrompt)
	s.TranslationInstructions = maps.Clone(s.TranslationInstructions)
	return s
}

// IsOpenAICompatibleID reports whether service is the built-in OpenAI ID or a custom instance ID.
func IsOpenAICompatibleID(service string) bool {
	return service == "openai" || (strings.HasPrefix(service, openAICompatiblePrefix) && len(service) > len(openAICompatiblePrefix))
}

// NewOpenAICompatibleID generates a unique service ID for a custom OpenAI-compatible provider.
func NewOpenAICompatibleID() string {
	return openAICompatiblePrefix + rand.Text()
}

func (s ServiceSettings) openAICompatibleIndex(service string) int {
	for i := range s.OpenAICompatible {
		if s.OpenAICompatible[i].ID == service {
			return i
		}
	}
	return -1
}

// IsOpenAICompatible reports whether service is configured as OpenAI or a custom OpenAI-compatible entry.
func (s ServiceSettings) IsOpenAICompatible(service string) bool {
	return service == "openai" || s.openAICompatibleIndex(service) >= 0
}

// OpenAICompatibleIDs returns the configured custom OpenAI-compatible service IDs.
func (s ServiceSettings) OpenAICompatibleIDs() []string {
	if len(s.OpenAICompatible) == 0 {
		return nil
	}
	ids := make([]string, len(s.OpenAICompatible))
	for i, item := range s.OpenAICompatible {
		ids[i] = item.ID
	}
	return ids
}

// OpenAIOptionsFor returns the editable options for an existing provider.
func (s *ServiceSettings) OpenAIOptionsFor(service string) *OpenAIOptions {
	if service == "openai" {
		return &s.OpenAI
	}
	if idx := s.openAICompatibleIndex(service); idx >= 0 {
		return &s.OpenAICompatible[idx]
	}
	return nil
}

// OpenAIName returns the display name for an OpenAI-compatible service, or empty for other services.
func (s ServiceSettings) OpenAIName(service string) string {
	opts := s.OpenAIOptionsFor(service)
	if opts == nil {
		return ""
	}
	if name := strings.TrimSpace(opts.Name); name != "" {
		return name
	}
	if service == "openai" {
		return "OpenAI"
	}
	return "OpenAI 兼容"
}

// RemoveOpenAICompatible removes a custom OpenAI-compatible service and its ordering/instructions.
func (s *ServiceSettings) RemoveOpenAICompatible(service string) {
	idx := s.openAICompatibleIndex(service)
	if idx < 0 {
		return
	}
	s.OpenAICompatible = slices.Delete(s.OpenAICompatible, idx, idx+1)
	s.Enabled = slices.DeleteFunc(s.Enabled, func(id string) bool { return id == service })
	s.Order = slices.DeleteFunc(s.Order, func(id string) bool { return id == service })
	delete(s.TranslationInstructions, service)
	delete(s.OverrideBuiltinPrompt, service)
}

// KnowsService reports whether service is a built-in service or a configured OpenAI-compatible instance.
func (s ServiceSettings) KnowsService(service string) bool {
	return slices.Contains(builtinServiceOrder, service) || s.openAICompatibleIndex(service) >= 0
}

// Model returns the editable model, or nil for services with a fixed model.
func (s *ServiceSettings) Model(service string) *string {
	switch service {
	case "openai":
		return &s.OpenAI.Model
	case "magpie":
		return &s.Magpie.Model
	case "siliconflow":
		return &s.SiliconFlow.Model
	case "zhipu":
		return &s.Zhipu.Model
	}
	if idx := s.openAICompatibleIndex(service); idx >= 0 {
		return &s.OpenAICompatible[idx].Model
	}
	return nil
}

var servicesWithTranslationInstructions = []string{"openai", "magpie", "siliconflow", "zhipu", "index-translate"}

// SupportsTranslationInstructions reports whether a service accepts custom instructions.
func SupportsTranslationInstructions(service string) bool {
	return IsOpenAICompatibleID(service) || slices.Contains(servicesWithTranslationInstructions, service)
}

// Prompt keeps the mode and instructions together when inheriting global settings.
type Prompt struct {
	Text     string
	Override bool
}

func (s ServiceSettings) GlobalPrompt() Prompt {
	return Prompt{Text: s.GlobalTranslationInstructions, Override: s.GlobalOverrideBuiltinPrompt}
}

func (s ServiceSettings) ServicePrompt(service string) Prompt {
	return Prompt{Text: s.TranslationInstructions[service], Override: s.OverrideBuiltinPrompt[service]}
}

func (s *ServiceSettings) SetServicePrompt(name string, p Prompt) {
	p = p.Trimmed()
	if p.Text == "" {
		delete(s.TranslationInstructions, name)
	} else {
		if s.TranslationInstructions == nil {
			s.TranslationInstructions = make(map[string]string)
		}
		s.TranslationInstructions[name] = p.Text
	}
	if !p.Override {
		delete(s.OverrideBuiltinPrompt, name)
		return
	}
	if s.OverrideBuiltinPrompt == nil {
		s.OverrideBuiltinPrompt = make(map[string]bool)
	}
	s.OverrideBuiltinPrompt[name] = true
}

func (s ServiceSettings) PromptFor(service string) Prompt {
	if !SupportsTranslationInstructions(service) {
		return Prompt{}
	}
	p := s.ServicePrompt(service)
	if strings.TrimSpace(p.Text) == "" {
		p = s.GlobalPrompt()
	}
	return p.Trimmed()
}

func (p Prompt) Trimmed() Prompt {
	p.Text = strings.TrimSpace(p.Text)
	if p.Text == "" {
		p.Override = false
	}
	return p
}

func (s *ServiceSettings) normalizeTranslationInstructions() {
	s.GlobalTranslationInstructions = strings.TrimSpace(s.GlobalTranslationInstructions)
	if s.GlobalTranslationInstructions == "" {
		s.GlobalOverrideBuiltinPrompt = false
	}
	// Rebuild both maps without mutating snapshots held by readers.
	var normalized ServiceSettings
	candidates := append(slices.Clone(servicesWithTranslationInstructions), s.OpenAICompatibleIDs()...)
	for _, service := range candidates {
		prompt := s.ServicePrompt(service)
		if _, exists := s.TranslationInstructions[service]; service == "openai" && !exists {
			prompt.Text = s.OpenAI.LegacyTranslationInstructions
		}
		normalized.SetServicePrompt(service, prompt)
	}
	s.TranslationInstructions = normalized.TranslationInstructions
	s.OverrideBuiltinPrompt = normalized.OverrideBuiltinPrompt
	s.OpenAI.LegacyTranslationInstructions = ""
}

const (
	DefaultSiliconFlowModel = "tencent/Hunyuan-MT-7B"
	DefaultZhipuModel       = "glm-4.7-flash"
)

// ModelOptions configure a service whose API endpoint is fixed.
// Credentials remain in the keyring.
type ModelOptions struct {
	Model string `json:"model"`
}

// OpenAIOptions configure an OpenAI-compatible service. Its API key is
// stored in the keyring, not here.
type OpenAIOptions struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	BaseURL string `json:"baseURL"`
	Model   string `json:"model"`
	// Normalize moves the original OpenAI-only setting into the per-service map.
	LegacyTranslationInstructions string `json:"translationInstructions,omitempty"`
}

// MagpieOptions use zero for automatic port discovery and an empty model for
// automatic selection when the gateway lists a single chat model.
type MagpieOptions struct {
	Port  int    `json:"port,omitempty"`
	Model string `json:"model,omitempty"`
}

// IdentifierSettings control how source text is prepared for translation.
type IdentifierSettings struct {
	// AutoSplit recognizes camelCase/snake_case/kebab-case input and
	// splits it into words before translating.
	AutoSplit bool `json:"autoSplit"`
	// StripCodeComments removes delimiters while preserving the comment text.
	// Keep the JSON key compatible with previously saved settings.
	StripCodeComments bool `json:"stripCodeComments"`
	FlattenNewlines   bool `json:"flattenNewlines"`
	StripMarkdown     bool `json:"stripMarkdown"`
}

// HotkeySettings use platform modifier names in accelerator syntax. An empty
// string represents an unbound action in memory.
type HotkeySettings struct {
	Panel              string
	Ocr                string
	Selection          string
	MinimalTranslation string
	History            string
}

// Set updates a known action and reports whether the action exists.
func (h *HotkeySettings) Set(id, value string) bool {
	switch id {
	case "panel":
		h.Panel = value
	case "selection":
		h.Selection = value
	case "ocr":
		h.Ocr = value
	case "minimalTranslation":
		h.MinimalTranslation = value
	case "history":
		h.History = value
	default:
		return false
	}
	return true
}

type hotkeySettingsJSON struct {
	Panel              *string `json:"panel"`
	Ocr                *string `json:"ocr"`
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
		Selection:          encode(h.Selection),
		MinimalTranslation: encode(h.MinimalTranslation),
		History:            encode(h.History),
	}
}

func (h HotkeySettings) MarshalJSON() ([]byte, error) {
	return json.Marshal(h.jsonValues())
}

func (h *HotkeySettings) UnmarshalJSON(data []byte) error {
	// Missing keys and legacy empty strings use defaults. Only an explicit
	// null clears a binding, so upgrades keep the previous behavior.
	defaults := defaultHotkeys(runtime.GOOS)
	stored := defaults.jsonValues()
	if err := json.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("decode hotkeys: %w", err)
	}
	decode := func(value *string, fallback string) string {
		if value == nil {
			return ""
		}
		return cmp.Or(*value, fallback)
	}
	*h = HotkeySettings{
		Panel:              decode(stored.Panel, defaults.Panel),
		Ocr:                decode(stored.Ocr, defaults.Ocr),
		Selection:          decode(stored.Selection, defaults.Selection),
		MinimalTranslation: decode(stored.MinimalTranslation, defaults.MinimalTranslation),
		History:            decode(stored.History, defaults.History),
	}
	return nil
}

// HistorySettings controls local recording and retention. Zero days is unlimited.
type HistorySettings struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retentionDays"`
}

// BubbleSettings control bubble behavior.
type BubbleSettings struct {
	// AutoHide hides an unpinned bubble when it loses focus.
	AutoHide bool `json:"autoHide"`
}

const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Themes lists the supported application appearances in display order.
var Themes = []string{ThemeSystem, ThemeLight, ThemeDark}

const (
	TrayActionPanel    = "panel"
	TrayActionOcr      = "ocr"
	TrayActionHistory  = "history"
	TrayActionMenu     = "menu"
	TrayActionSettings = "settings"
)

// TrayClickActions lists the supported primary-click actions in display order.
var TrayClickActions = []string{
	TrayActionPanel,
	TrayActionOcr,
	TrayActionHistory,
	TrayActionMenu,
	TrayActionSettings,
}

// Settings contains the app's persisted preferences.
type Settings struct {
	Services           ServiceSettings    `json:"services"`
	TargetLanguage     string             `json:"targetLanguage"`
	Identifier         IdentifierSettings `json:"identifier"`
	CopyFormats        []string           `json:"copyFormats"`
	Hotkeys            HotkeySettings     `json:"hotkeys"`
	History            HistorySettings    `json:"history"`
	Bubble             BubbleSettings     `json:"bubble"`
	BodyFontSize       int                `json:"bodyFontSize"`
	Theme              string             `json:"theme"`
	TrayClickAction    string             `json:"trayClickAction"`
	MinimalTranslation bool               `json:"minimalTranslation"`
	SelectionButton    bool               `json:"selectionButton"`
	ProtectClipboard   bool               `json:"protectClipboard"`
	MinimalAutoHide    bool               `json:"minimalAutoHide"`
	OpenAtLogin        bool               `json:"openAtLogin"`
	AutoUpdate         bool               `json:"autoUpdate"`
}

const (
	MinBodyFontSize     = 12
	DefaultBodyFontSize = 14
	MaxBodyFontSize     = 24
)

func NormalizeBodyFontSize(size int) int {
	if size == 0 {
		return DefaultBodyFontSize
	}
	return max(MinBodyFontSize, min(MaxBodyFontSize, size))
}

var builtinServiceOrder = []string{"index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "deepl", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}

// Default returns the settings a fresh install starts with.
func Default() Settings {
	return Settings{
		Services: ServiceSettings{
			Enabled:     []string{"index-translate", "youdaoweb"},
			Order:       slices.Clone(builtinServiceOrder),
			OpenAI:      OpenAIOptions{BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini"},
			SiliconFlow: ModelOptions{Model: DefaultSiliconFlowModel},
			Zhipu:       ModelOptions{Model: DefaultZhipuModel},
		},
		TargetLanguage:  "zh-HANS",
		Identifier:      IdentifierSettings{AutoSplit: true},
		CopyFormats:     slices.Clone(naming.Styles),
		Hotkeys:         defaultHotkeys(runtime.GOOS),
		History:         HistorySettings{Enabled: true, RetentionDays: 30},
		Bubble:          BubbleSettings{AutoHide: true},
		BodyFontSize:    DefaultBodyFontSize,
		Theme:           ThemeSystem,
		TrayClickAction: TrayActionPanel,
	}
}

// Load returns the settings stored at path, or the defaults when the file
// is missing or damaged. A damaged file is kept beside it as .bak and
// replaced with the defaults.
func Load(path string) (Settings, error) {
	s := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, Save(path, s)
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		_ = os.WriteFile(path+".bak", data, 0o600)
		s = Default()
		return s, Save(path, s)
	}
	return Normalize(s), nil
}

// Save atomically writes s to path, through a temporary file.
func Save(path string, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Normalize returns s with missing or invalid values replaced by defaults:
// unknown copy formats dropped, duplicate service entries removed, every
// enabled service given a position in the card order.
func Normalize(s Settings) Settings {
	s.BodyFontSize = NormalizeBodyFontSize(s.BodyFontSize)
	switch s.History.RetentionDays {
	case 0, 7, 14, 30:
	default:
		s.History.RetentionDays = 30
	}
	d := Default()
	s.Services.OpenAI = normalizeOpenAIOptions(s.Services.OpenAI, d.Services.OpenAI)
	s.Services.OpenAI.ID = ""
	var customOpenAI []OpenAIOptions
	seenCustom := make(map[string]bool, len(s.Services.OpenAICompatible))
	for _, item := range s.Services.OpenAICompatible {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "openai" || !IsOpenAICompatibleID(item.ID) || seenCustom[item.ID] {
			continue
		}
		seenCustom[item.ID] = true
		customOpenAI = append(customOpenAI, normalizeOpenAIOptions(item, d.Services.OpenAI))
	}
	s.Services.OpenAICompatible = customOpenAI

	staleCustom := func(name string) bool { return strings.HasPrefix(name, openAICompatiblePrefix) && !seenCustom[name] }
	s.Services.Enabled = slices.DeleteFunc(dedupe(s.Services.Enabled), staleCustom)
	s.Services.Order = slices.DeleteFunc(dedupe(s.Services.Order), staleCustom)
	for _, name := range s.Services.Enabled {
		if !slices.Contains(s.Services.Order, name) {
			s.Services.Order = append(s.Services.Order, name)
		}
	}
	for _, name := range d.Services.Order {
		if !slices.Contains(s.Services.Order, name) {
			s.Services.Order = append(s.Services.Order, name)
		}
	}
	for _, item := range s.Services.OpenAICompatible {
		if !slices.Contains(s.Services.Order, item.ID) {
			s.Services.Order = append(s.Services.Order, item.ID)
		}
	}
	s.Services.normalizeTranslationInstructions()
	s.Services.Magpie.Model = strings.TrimSpace(s.Services.Magpie.Model)
	if s.Services.Magpie.Port < 0 || s.Services.Magpie.Port > 65535 {
		s.Services.Magpie.Port = 0
	}
	s.Services.SiliconFlow.Model = strings.TrimSpace(s.Services.SiliconFlow.Model)
	if s.Services.SiliconFlow.Model == "" {
		s.Services.SiliconFlow.Model = d.Services.SiliconFlow.Model
	}
	s.Services.Zhipu.Model = strings.TrimSpace(s.Services.Zhipu.Model)
	if s.Services.Zhipu.Model == "" {
		s.Services.Zhipu.Model = d.Services.Zhipu.Model
	}
	if s.TargetLanguage != "auto" && !languages.Valid(s.TargetLanguage) {
		s.TargetLanguage = d.TargetLanguage
	}
	if !slices.Contains(Themes, s.Theme) {
		s.Theme = d.Theme
	}
	if !slices.Contains(TrayClickActions, s.TrayClickAction) {
		s.TrayClickAction = d.TrayClickAction
	}
	s.CopyFormats = validFormats(s.CopyFormats)
	if s.CopyFormats == nil {
		s.CopyFormats = d.CopyFormats
	}
	return s
}

func defaultHotkeys(goos string) HotkeySettings {
	if goos == "darwin" {
		return HotkeySettings{Panel: "Option+A", Ocr: "Option+S", Selection: "Option+D", MinimalTranslation: "Option+F", History: "Option+H"}
	}
	return HotkeySettings{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+H"}
}

func validFormats(formats []string) []string {
	// An explicit empty list disables all naming formats.
	if len(formats) == 0 {
		return formats
	}
	var out []string
	for _, f := range formats {
		if slices.Contains(naming.Styles, f) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

func normalizeOpenAIOptions(opts, defaults OpenAIOptions) OpenAIOptions {
	opts.Name = strings.TrimSpace(opts.Name)
	opts.BaseURL = strings.TrimSpace(opts.BaseURL)
	if opts.BaseURL == "" {
		opts.BaseURL = defaults.BaseURL
	}
	opts.Model = strings.TrimSpace(opts.Model)
	if opts.Model == "" {
		opts.Model = defaults.Model
	}
	return opts
}

func dedupe(xs []string) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
