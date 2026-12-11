package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

func TestDefault(t *testing.T) {
	s := Default()
	if s.TargetLanguage != "zh-HANS" {
		t.Errorf("default target = %q, want zh-HANS", s.TargetLanguage)
	}
	if s.TrayClickAction != TrayActionPanel {
		t.Errorf("default tray click action = %q, want %q", s.TrayClickAction, TrayActionPanel)
	}
	if s.Theme != ThemeSystem {
		t.Errorf("default theme = %q, want %q", s.Theme, ThemeSystem)
	}
	if s.Hotkeys != defaultHotkeys(runtime.GOOS) {
		t.Errorf("default hotkeys = %+v", s.Hotkeys)
	}
	if !s.Identifier.AutoSplit || !s.Bubble.AutoHide {
		t.Errorf("autoSplit/autoHide should default to on")
	}
	if s.Identifier.StripCodeComments || s.Identifier.FlattenNewlines || s.Identifier.StripMarkdown {
		t.Error("source cleanup should default to off")
	}
	if s.MinimalAutoHide {
		t.Error("minimal overlays should stay open by default")
	}
	if s.AutoUpdate {
		t.Error("automatic updates should default to off")
	}
	if len(s.CopyFormats) == 0 {
		t.Error("copy formats must default to a list")
	}
	if want := []string{"index-translate", "youdaoweb"}; !slices.Equal(s.Services.Enabled, want) {
		t.Errorf("enabled = %v, want %v", s.Services.Enabled, want)
	}
}

func TestPlatformHotkeyDefaults(t *testing.T) {
	mac := HotkeySettings{Panel: "Option+A", Ocr: "Option+S", Selection: "Option+D", MinimalTranslation: "Option+F", History: "Option+H"}
	windows := HotkeySettings{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+H"}
	for _, tc := range []struct {
		platform string
		want     HotkeySettings
	}{{"darwin", mac}, {"windows", windows}} {
		if got := defaultHotkeys(tc.platform); got != tc.want {
			t.Fatalf("%s defaults=%+v", tc.platform, got)
		}
	}
}

func TestLoadPreservesHotkeysWithoutRewritingFile(t *testing.T) {
	for _, tc := range []struct {
		name, hotkeys string
		want          HotkeySettings
	}{
		{"control alt", `{"panel":"Ctrl+Alt+A","ocr":"Ctrl+Alt+S","selection":"Ctrl+Alt+D","minimalTranslation":"Ctrl+Alt+F"}`, HotkeySettings{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F"}},
		{"alt", `{"panel":"Alt+A","ocr":"Alt+S","selection":"Alt+D","minimalTranslation":"Alt+F"}`, HotkeySettings{Panel: "Alt+A", Ocr: "Alt+S", Selection: "Alt+D", MinimalTranslation: "Alt+F"}},
		{"custom", `{"panel":"Cmd+Shift+K","ocr":"Ctrl+Alt+S","selection":"Ctrl+Alt+D","minimalTranslation":"Ctrl+Shift+F"}`, HotkeySettings{Panel: "Cmd+Shift+K", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Shift+F"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			original := `{"hotkeys":` + tc.hotkeys + `}`
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			want := tc.want
			want.History = defaultHotkeys(runtime.GOOS).History
			if err != nil || got.Hotkeys != want {
				t.Fatalf("loaded %+v: %v", got.Hotkeys, err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != original {
				t.Fatalf("loading rewrote settings: %s", data)
			}
		})
	}
}

func TestLoadMissingCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, Default()) {
		t.Errorf("missing file should give defaults, got %+v", s)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("defaults were not written: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	s.TargetLanguage = "en"
	s.AutoUpdate = true
	s.CopyFormats = []string{"snake", "kebab"}
	s.Services.Enabled = []string{"deepl", "google"}
	s.Services.Order = []string{"deepl", "google"}
	s.Identifier = IdentifierSettings{StripCodeComments: true, FlattenNewlines: true, StripMarkdown: true}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.TargetLanguage != "en" {
		t.Errorf("target = %q, want en", got.TargetLanguage)
	}
	if !got.AutoUpdate {
		t.Error("automatic update preference was not saved")
	}
	if !reflect.DeepEqual(got.CopyFormats, []string{"snake", "kebab"}) {
		t.Errorf("copy formats = %v", got.CopyFormats)
	}
	if !reflect.DeepEqual(got.Services.Enabled, []string{"deepl", "google"}) {
		t.Errorf("enabled = %v", got.Services.Enabled)
	}
	if !slices.Contains(got.Services.Order, "index-translate") {
		t.Errorf("Index-Translate should be available to enable in existing settings: %v", got.Services.Order)
	}
	if got.Identifier != s.Identifier {
		t.Errorf("identifier settings = %+v, want %+v", got.Identifier, s.Identifier)
	}
}

func TestAllServicesDisabledRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	s.Services.Enabled = []string{}
	if err := Save(path, Normalize(s)); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Services.Enabled, []string{}) {
		t.Errorf("enabled = %#v, want an empty list", got.Services.Enabled)
	}
}

func TestAllCopyFormatsDisabledRoundTrip(t *testing.T) {
	// Normalization used to re-enable every format when the last one was disabled.
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	s.CopyFormats = []string{}
	if err := Save(path, Normalize(s)); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.CopyFormats == nil || len(got.CopyFormats) != 0 {
		t.Fatalf("copy formats = %#v, want an empty list", got.CopyFormats)
	}
}

func TestLoadDamagedKeepsBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.History = HistorySettings{}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("unsafe defaults after damage: %+v", s)
	}
	damaged, err := os.ReadFile(path + ".bak")
	if err != nil || string(damaged) != "{not json" {
		t.Fatalf("damaged contents = %q, %v", damaged, err)
	}
	reloaded, err := Load(path)
	if err != nil || reloaded.History != want.History {
		t.Fatalf("reloaded policy = %+v, %v", reloaded.History, err)
	}
}

func TestNormalizeFillsAndDrops(t *testing.T) {
	s := Default()
	s.TargetLanguage = "klingon" // invalid → default
	s.CopyFormats = []string{"snake", "bogus", "snake", ""}
	s.Services.Enabled = []string{"deepl", "deepl", "potato"}
	s.Services.Order = []string{"deepl"}
	got := Normalize(s)
	if got.TargetLanguage != "zh-HANS" {
		t.Errorf("target = %q, want default", got.TargetLanguage)
	}
	if !reflect.DeepEqual(got.CopyFormats, []string{"snake"}) {
		t.Errorf("copy formats = %v, want [snake]", got.CopyFormats)
	}
	// Unknown service names stay (the registry ignores them) but the
	// duplicates go and every enabled service gets a card position.
	if !reflect.DeepEqual(got.Services.Enabled, []string{"deepl", "potato"}) {
		t.Errorf("enabled = %v", got.Services.Enabled)
	}
	if !reflect.DeepEqual(got.Services.Order, []string{"deepl", "potato", "index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}) {
		t.Errorf("order = %v, want enabled and built-in services appended", got.Services.Order)
	}
}

func TestNormalizePreservesExplicitHotkeys(t *testing.T) {
	for _, h := range []HotkeySettings{
		{Panel: "Alt+A", Ocr: "Alt+S", Selection: "Alt+D", MinimalTranslation: "Alt+F", History: "Alt+J"},
		{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+J"},
		{Panel: "Ctrl+Shift+A", Ocr: "Ctrl+Shift+S", Selection: "Ctrl+Shift+D", MinimalTranslation: "Ctrl+Shift+F", History: "Ctrl+Shift+J"},
	} {
		s := Default()
		s.Hotkeys = h
		for range 2 {
			s = Normalize(s)
			if s.Hotkeys != h {
				t.Errorf("explicit hotkeys were rewritten: got %+v, want %+v", s.Hotkeys, h)
			}
		}
	}
}

func TestSavePreservesExplicitHotkeysAcrossReloads(t *testing.T) {
	for _, h := range []HotkeySettings{
		{Panel: "Alt+A", Ocr: "Alt+S", Selection: "Alt+D", MinimalTranslation: "Alt+F", History: "Alt+J"},
		{Panel: "Ctrl+Alt+A", Ocr: "Ctrl+Alt+S", Selection: "Ctrl+Alt+D", MinimalTranslation: "Ctrl+Alt+F", History: "Ctrl+Alt+J"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		cfg := Default()
		cfg.Hotkeys = h
		for range 2 {
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			var err error
			cfg, err = Load(path)
			if err != nil || cfg.Hotkeys != h {
				t.Fatalf("explicit hotkeys changed after reload: got %+v, want %+v, err=%v", cfg.Hotkeys, h, err)
			}
		}
	}
}

func TestNormalizePartialFile(t *testing.T) {
	// A settings file written by an older version only has some fields;
	// the rest keep their defaults instead of going zero.
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"targetLanguage":"ja","identifier":{"autoSplit":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.TargetLanguage != "ja" {
		t.Errorf("target = %q, want ja", got.TargetLanguage)
	}
	if !slices.Equal(got.CopyFormats, Default().CopyFormats) {
		t.Errorf("legacy settings lost default copy formats: %v", got.CopyFormats)
	}
	if got.Hotkeys.Panel != Default().Hotkeys.Panel {
		t.Errorf("unrelated fields lost their defaults: %+v", got)
	}
	if got.Identifier != (IdentifierSettings{}) {
		t.Errorf("legacy identifier settings = %+v, want all switches off", got.Identifier)
	}
	if got.AutoUpdate {
		t.Error("legacy settings should keep automatic updates off")
	}
	if got.MinimalAutoHide {
		t.Error("legacy settings should keep minimal overlays open")
	}
	if got.MinimalTranslation {
		t.Error("legacy settings should use the full translation bubble")
	}
	if got.ProtectClipboard {
		t.Error("legacy settings should allow simulated copy without a backup")
	}
	if got.BodyFontSize != DefaultBodyFontSize {
		t.Errorf("legacy settings body font size = %d, want %d", got.BodyFontSize, DefaultBodyFontSize)
	}
	if got.SelectionButton {
		t.Error("legacy settings should keep the selection button off")
	}
	if got.Services.SiliconFlow.Model != DefaultSiliconFlowModel || got.Services.Zhipu.Model != DefaultZhipuModel {
		t.Errorf("legacy settings lost model defaults: %+v", got.Services)
	}
}

func TestMinimalTranslationRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	for _, on := range []bool{true, false} {
		cfg.MinimalTranslation = on
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		reloaded, err := Load(path)
		if err != nil || reloaded.MinimalTranslation != on {
			t.Fatalf("reloaded mode = %v, want %v, err=%v", reloaded.MinimalTranslation, on, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var stored struct {
			Enabled *bool `json:"minimalTranslation"`
		}
		if err := json.Unmarshal(data, &stored); err != nil {
			t.Fatal(err)
		}
		if stored.Enabled == nil || *stored.Enabled != on {
			t.Fatalf("saved settings should contain minimalTranslation=%v", on)
		}
	}
}

func TestServiceModelsNormalizeAndRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, siliconFlow, zhipu, wantSiliconFlow, wantZhipu string
	}{
		{"missing", "", "", DefaultSiliconFlowModel, DefaultZhipuModel},
		{"whitespace", " \t", "\n ", DefaultSiliconFlowModel, DefaultZhipuModel},
		{"custom", " Qwen/Qwen3-8B ", " glm-4.6 ", "Qwen/Qwen3-8B", "glm-4.6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			cfg.Services.SiliconFlow.Model = tc.siliconFlow
			cfg.Services.Zhipu.Model = tc.zhipu
			cfg = Normalize(cfg)
			if cfg.Services.SiliconFlow.Model != tc.wantSiliconFlow || cfg.Services.Zhipu.Model != tc.wantZhipu {
				t.Fatalf("normalized models = %+v", cfg.Services)
			}
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, cfg) {
				t.Errorf("round trip = %+v, want %+v", got, cfg)
			}
		})
	}
}

func TestOpenAIOptionsNormalizeWhitespace(t *testing.T) {
	cfg := Default()
	cfg.Services.OpenAI = OpenAIOptions{BaseURL: " https://example.com/v1 ", Model: " custom-model "}
	got := Normalize(cfg)
	if got.Services.OpenAI != (OpenAIOptions{BaseURL: "https://example.com/v1", Model: "custom-model"}) {
		t.Errorf("OpenAI options = %+v, want trimmed values", got.Services.OpenAI)
	}

	cfg.Services.OpenAI = OpenAIOptions{BaseURL: " \t", Model: "\n "}
	got = Normalize(cfg)
	if got.Services.OpenAI != Default().Services.OpenAI {
		t.Errorf("blank OpenAI options = %+v, want defaults", got.Services.OpenAI)
	}
}

func TestLegacyOpenAITranslationInstructions(t *testing.T) {
	// A settings file from the OpenAI-only UI keeps its instructions scoped to OpenAI.
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"services":{"openai":{"translationInstructions":" Use the project glossary "}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || !reflect.DeepEqual(cfg.Services.TranslationInstructions, map[string]string{"openai": "Use the project glossary"}) ||
		cfg.Services.OpenAI.LegacyTranslationInstructions != "" {
		t.Fatalf("legacy instructions were not migrated to OpenAI: %+v, err: %v", cfg.Services, err)
	}
	// A cleared override must inherit the global setting even if the old field is present.
	cfg.Services.GlobalTranslationInstructions = "Use a formal tone"
	cfg.Services.OpenAI.LegacyTranslationInstructions = "Use the project glossary"
	cfg.Services.TranslationInstructions = map[string]string{"openai": "  ", "google": "Unused"}
	cfg = Normalize(cfg)
	if len(cfg.Services.TranslationInstructions) != 0 || cfg.Services.TranslationInstructionsFor("openai") != "Use a formal tone" {
		t.Fatalf("normalization restored a cleared or unsupported override: %+v", cfg.Services)
	}
}

func TestHistorySettingsMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hotkeys":{"panel":"Alt+Q"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || !cfg.History.Enabled || cfg.History.RetentionDays != 30 ||
		cfg.Hotkeys.History != defaultHotkeys(runtime.GOOS).History || cfg.Hotkeys.Panel != "Alt+Q" {
		t.Fatalf("legacy settings: %+v, %v", cfg, err)
	}
	cfg.History = HistorySettings{Enabled: false, RetentionDays: 0}
	cfg.Hotkeys.History = "Alt+J"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded.History != cfg.History || loaded.Hotkeys != cfg.Hotkeys {
		t.Fatalf("saved settings: %+v, %v", loaded, err)
	}
}

func TestHistoryShortcutLoadsDefaultFromLegacyEmptyString(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hotkeys":{"panel":"Alt+Q","history":""}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Hotkeys.History != defaultHotkeys(runtime.GOOS).History || cfg.Hotkeys.Panel != "Alt+Q" {
		t.Fatalf("previously unbound settings: %+v, %v", cfg.Hotkeys, err)
	}
}

func TestClearedHotkeysSurviveLoadNormalizeAndSave(t *testing.T) {
	// Defaulting every empty string used to restore shortcuts on restart.
	path := filepath.Join(t.TempDir(), "settings.json")
	const settings = `{"hotkeys":{"panel":null,"ocr":"","selection":null,"history":"Alt+Q"}}`
	if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	want := Default().Hotkeys
	want.Panel, want.Selection, want.History = "", "", "Alt+Q"
	if err != nil || cfg.Hotkeys != want {
		t.Fatalf("loaded hotkeys = %+v, want %+v, error = %v", cfg.Hotkeys, want, err)
	}
	for _, keys := range []HotkeySettings{want, {}} {
		cfg.Hotkeys = keys
		if err := Save(path, Normalize(cfg)); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Hotkeys != keys {
			t.Fatalf("saved hotkeys = %+v, want %+v, error = %v", got.Hotkeys, keys, err)
		}
	}
}

func TestLoadThemeDefaultsToSystem(t *testing.T) {
	// Older settings omit the theme, and invalid values should behave the same way.
	for _, data := range []string{`{}`, `{"theme":""}`, `{"theme":"unknown"}`} {
		t.Run(data, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if err != nil || got.Theme != ThemeSystem {
				t.Fatalf("Load() theme = %q, err = %v, want %q", got.Theme, err, ThemeSystem)
			}
		})
	}
}

func TestTrayClickActionNormalizeAndRoundTrip(t *testing.T) {
	for _, action := range TrayClickActions {
		cfg := Default()
		cfg.TrayClickAction = action
		if got := Normalize(cfg); got.TrayClickAction != action {
			t.Fatalf("Normalize(%q) = %q, want %q", action, got.TrayClickAction, action)
		}
	}
	for _, invalid := range []string{"", "selection", "unknown"} {
		cfg := Default()
		cfg.TrayClickAction = invalid
		if got := Normalize(cfg); got.TrayClickAction != TrayActionPanel {
			t.Fatalf("Normalize(%q) = %q, want %q", invalid, got.TrayClickAction, TrayActionPanel)
		}
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	cfg.TrayClickAction = TrayActionOcr
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.TrayClickAction != TrayActionOcr {
		t.Fatalf("Load() trayClickAction = %q, err = %v", got.TrayClickAction, err)
	}
}

func TestOpenAICompatibleServicesNormalizeAndRemove(t *testing.T) {
	cfg := Default()
	cfg.Services.OpenAI.Name = " 官方 OpenAI "
	cfg.Services.OpenAICompatible = []OpenAIOptions{
		{ID: "openai-1111", Name: " DeepSeek ", BaseURL: " https://api.deepseek.com/v1 ", Model: " deepseek-chat "},
		{ID: "openai-1111", Name: "Duplicate"},
		{ID: "invalid-id", Name: "Invalid"},
		{ID: "openai-2222", Name: " ", BaseURL: "", Model: ""},
	}
	cfg.Services.Enabled = []string{"openai-1111", "openai-stale"}
	cfg.Services.Order = []string{"openai-stale", "openai-1111"}
	cfg.Services.TranslationInstructions = map[string]string{
		"openai-1111":  " 保留代码术语 ",
		"openai-stale": "should drop",
	}

	got := Normalize(cfg)
	if got.Services.OpenAIName("openai") != "官方 OpenAI" {
		t.Fatalf("primary OpenAI name = %q", got.Services.OpenAIName("openai"))
	}
	if len(got.Services.OpenAICompatible) != 2 {
		t.Fatalf("custom count = %d, want 2: %+v", len(got.Services.OpenAICompatible), got.Services.OpenAICompatible)
	}
	if got.Services.OpenAIName("openai-1111") != "DeepSeek" || got.Services.OpenAIName("openai-2222") != "OpenAI 兼容" {
		t.Fatalf("unexpected custom names: %q / %q", got.Services.OpenAIName("openai-1111"), got.Services.OpenAIName("openai-2222"))
	}
	if got.Services.OpenAICompatible[1].BaseURL != Default().Services.OpenAI.BaseURL || got.Services.OpenAICompatible[1].Model != Default().Services.OpenAI.Model {
		t.Fatalf("empty custom options did not default: %+v", got.Services.OpenAICompatible[1])
	}
	if !slices.Equal(got.Services.Enabled, []string{"openai-1111"}) || slices.Contains(got.Services.Order, "openai-stale") {
		t.Fatalf("stale custom ID was not pruned: enabled=%v order=%v", got.Services.Enabled, got.Services.Order)
	}
	if !slices.Contains(got.Services.Order, "openai-2222") {
		t.Fatalf("custom ID missing from order: %v", got.Services.Order)
	}
	if got.Services.TranslationInstructionsFor("openai-1111") != "保留代码术语" || got.Services.TranslationInstructions["openai-stale"] != "" {
		t.Fatalf("unexpected instructions: %+v", got.Services.TranslationInstructions)
	}

	got.Services.RemoveOpenAICompatible("openai-1111")
	if got.Services.IsOpenAICompatible("openai-1111") || slices.Contains(got.Services.Enabled, "openai-1111") ||
		slices.Contains(got.Services.Order, "openai-1111") || got.Services.TranslationInstructions["openai-1111"] != "" {
		t.Fatalf("RemoveOpenAICompatible left state behind: %+v", got.Services)
	}
}

func TestLoadPreservesDamagedSettingsWhenBackupFails(t *testing.T) {
	// A failed diagnostic copy must not destroy the only remaining original.
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".bak", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("ignored backup failure")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "{broken" {
		t.Fatalf("original = %q, %v", content, err)
	}
}
