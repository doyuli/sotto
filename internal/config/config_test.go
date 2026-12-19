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
	if s.Translation.TargetLanguage != "zh-HANS" {
		t.Errorf("default target = %q, want zh-HANS", s.Translation.TargetLanguage)
	}
	if s.App.TrayClickAction != TrayActionPanel {
		t.Errorf("default tray click action = %q, want %q", s.App.TrayClickAction, TrayActionPanel)
	}
	if s.Appearance.Theme != ThemeSystem {
		t.Errorf("default theme = %q, want %q", s.Appearance.Theme, ThemeSystem)
	}
	if s.Hotkeys != defaultHotkeys(runtime.GOOS) {
		t.Errorf("default hotkeys = %+v", s.Hotkeys)
	}
	if !s.Translation.Input.SplitIdentifiers || !s.Translation.Bubble.AutoHide {
		t.Errorf("autoSplit/autoHide should default to on")
	}
	if s.Translation.Input.StripCommentMarkers || s.Translation.Input.FlattenNewlines || s.Translation.Input.StripMarkdown {
		t.Error("source cleanup should default to off")
	}
	if s.Translation.Minimal.AutoHide {
		t.Error("minimal overlays should stay open by default")
	}
	if s.App.AutoUpdate {
		t.Error("automatic updates should default to off")
	}
	if len(s.Translation.CopyFormats) == 0 {
		t.Error("copy formats must default to a list")
	}
	if want := []string{"index-translate", "youdaoweb"}; !slices.Equal(s.Services.EnabledIDs(), want) {
		t.Errorf("enabled = %v, want %v", s.Services.EnabledIDs(), want)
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

func TestMigratePreservesHotkeys(t *testing.T) {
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
			var header struct{ SchemaVersion int }
			if err := json.Unmarshal(data, &header); err != nil || header.SchemaVersion != 2 {
				t.Fatalf("migration did not write v2: %s", data)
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
	s.Translation.TargetLanguage = "en"
	s.App.AutoUpdate = true
	s.Translation.CopyFormats = []string{"snake", "kebab"}
	s.Services = s.Services.WithEnabled("deepl", "google")
	s.Services = s.Services.Reorder("deepl", "google")
	s.Translation.Input = InputSettings{StripCommentMarkers: true, FlattenNewlines: true, StripMarkdown: true}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Translation.TargetLanguage != "en" {
		t.Errorf("target = %q, want en", got.Translation.TargetLanguage)
	}
	if !got.App.AutoUpdate {
		t.Error("automatic update preference was not saved")
	}
	if !reflect.DeepEqual(got.Translation.CopyFormats, []string{"snake", "kebab"}) {
		t.Errorf("copy formats = %v", got.Translation.CopyFormats)
	}
	if !reflect.DeepEqual(got.Services.EnabledIDs(), []string{"deepl", "google"}) {
		t.Errorf("enabled = %v", got.Services.EnabledIDs())
	}
	if !slices.Contains(got.Services.IDs(), "index-translate") {
		t.Errorf("Index-Translate should be available to enable in existing settings: %v", got.Services.IDs())
	}
	if !reflect.DeepEqual(got.Translation.Input, s.Translation.Input) {
		t.Errorf("identifier settings = %+v, want %+v", got.Translation.Input, s.Translation.Input)
	}
}

func TestAllServicesDisabledRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	s.Services = s.Services.WithEnabled()
	if err := Save(path, Normalize(s)); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Services.EnabledIDs(), []string{}) {
		t.Errorf("enabled = %#v, want an empty list", got.Services.EnabledIDs())
	}
}

func TestAllCopyFormatsDisabledRoundTrip(t *testing.T) {
	// Normalization used to re-enable every format when the last one was disabled.
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Default()
	s.Translation.CopyFormats = []string{}
	if err := Save(path, Normalize(s)); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Translation.CopyFormats == nil || len(got.Translation.CopyFormats) != 0 {
		t.Fatalf("copy formats = %#v, want an empty list", got.Translation.CopyFormats)
	}
}

func TestLoadDamagedKeepsBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, reset, err := LoadWithStatus(path)
	if !reset {
		t.Fatal("reset was not reported")
	}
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
	reloaded, reset, err := LoadWithStatus(path)
	if reset {
		t.Fatal("reset reported twice")
	}
	if err != nil || !reflect.DeepEqual(reloaded.History, want.History) {
		t.Fatalf("reloaded policy = %+v, %v", reloaded.History, err)
	}
}

func TestNormalizeFillsAndDrops(t *testing.T) {
	s := Default()
	s.Translation.TargetLanguage = "klingon" // invalid → default
	s.Translation.CopyFormats = []string{"snake", "bogus", "snake", ""}
	s.Services = ServiceSettings{{ID: "deepl", Provider: "deepl", Enabled: true}, {ID: "potato", Provider: "potato", Enabled: true}}
	got := Normalize(s)
	if got.Translation.TargetLanguage != "zh-HANS" {
		t.Errorf("target = %q, want default", got.Translation.TargetLanguage)
	}
	if !reflect.DeepEqual(got.Translation.CopyFormats, []string{"snake"}) {
		t.Errorf("copy formats = %v, want [snake]", got.Translation.CopyFormats)
	}
	// Unknown entries keep their position when new built-ins are added.
	if !reflect.DeepEqual(got.Services.EnabledIDs(), []string{"deepl", "potato"}) {
		t.Errorf("enabled = %v", got.Services.EnabledIDs())
	}
	if !reflect.DeepEqual(got.Services.IDs(), []string{"deepl", "potato", "index-translate", "google", "siliconflow", "zhipu", "baidu", "volcengine", "deeplx", "openai", "tencent", "youdao", "youdaoweb", "azure", "dictionary", "magpie"}) {
		t.Errorf("order = %v, want enabled and built-in services appended", got.Services.IDs())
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
	if got.Translation.TargetLanguage != "ja" {
		t.Errorf("target = %q, want ja", got.Translation.TargetLanguage)
	}
	if !slices.Equal(got.Translation.CopyFormats, Default().Translation.CopyFormats) {
		t.Errorf("legacy settings lost default copy formats: %v", got.Translation.CopyFormats)
	}
	if got.Hotkeys.Panel != Default().Hotkeys.Panel {
		t.Errorf("unrelated fields lost their defaults: %+v", got)
	}
	if !reflect.DeepEqual(got.Translation.Input, (InputSettings{})) {
		t.Errorf("legacy identifier settings = %+v, want all switches off", got.Translation.Input)
	}
	if got.App.AutoUpdate {
		t.Error("legacy settings should keep automatic updates off")
	}
	if got.Translation.Minimal.AutoHide {
		t.Error("legacy settings should keep minimal overlays open")
	}
	if got.Translation.IsMinimal() {
		t.Error("legacy settings should use the full translation bubble")
	}
	if got.Selection.ProtectClipboard {
		t.Error("legacy settings should allow simulated copy without a backup")
	}
	if got.Appearance.BodyFontSize != DefaultBodyFontSize {
		t.Errorf("legacy settings body font size = %d, want %d", got.Appearance.BodyFontSize, DefaultBodyFontSize)
	}
	if got.Selection.ShowButton {
		t.Error("legacy settings should keep the selection button off")
	}
	if got.Services.Find("siliconflow").Model != DefaultSiliconFlowModel || got.Services.Find("zhipu").Model != DefaultZhipuModel {
		t.Errorf("legacy settings lost model defaults: %+v", got.Services)
	}
}

func TestMinimalTranslationRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	for _, on := range []bool{true, false} {
		cfg.Translation.SetMinimal(on)
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		reloaded, err := Load(path)
		if err != nil || reloaded.Translation.IsMinimal() != on {
			t.Fatalf("reloaded mode = %v, want %v, err=%v", reloaded.Translation.IsMinimal(), on, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var stored struct {
			Translation struct{ DisplayMode string }
		}
		if err := json.Unmarshal(data, &stored); err != nil {
			t.Fatal(err)
		}
		want := "bubble"
		if on {
			want = "minimal"
		}
		if stored.Translation.DisplayMode != want {
			t.Fatalf("saved translation mode = %q, want %q", stored.Translation.DisplayMode, want)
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
			cfg.Services.Find("siliconflow").Model = tc.siliconFlow
			cfg.Services.Find("zhipu").Model = tc.zhipu
			cfg = Normalize(cfg)
			if cfg.Services.Find("siliconflow").Model != tc.wantSiliconFlow || cfg.Services.Find("zhipu").Model != tc.wantZhipu {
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
	cfg.Services.Find("openai").ServiceOptions = ServiceOptions{BaseURL: " https://example.com/v1 ", Model: " custom-model "}
	got := Normalize(cfg)
	if got.Services.Find("openai").ServiceOptions != (ServiceOptions{BaseURL: "https://example.com/v1", Model: "custom-model"}) {
		t.Errorf("OpenAI options = %+v, want trimmed values", got.Services.Find("openai").ServiceOptions)
	}

	cfg.Services.Find("openai").ServiceOptions = ServiceOptions{BaseURL: " \t", Model: "\n "}
	got = Normalize(cfg)
	if got.Services.Find("openai").ServiceOptions != Default().Services.Find("openai").ServiceOptions {
		t.Errorf("blank OpenAI options = %+v, want defaults", got.Services.Find("openai").ServiceOptions)
	}
}

func TestLegacyOpenAITranslationInstructions(t *testing.T) {
	// A settings file from the OpenAI-only UI keeps its instructions scoped to OpenAI.
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"services":{"openai":{"translationInstructions":" Use the project glossary "}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Services.PromptFor("openai").Translate != "Use the project glossary" {
		t.Fatalf("legacy instructions were not migrated to OpenAI: %+v, err: %v", cfg.Services, err)
	}
	// A cleared override must inherit the global setting even if the old field is present.
	legacy := `{"services":{"globalTranslationInstructions":"Use a formal tone","openai":{"translationInstructions":"Use the project glossary"},"translationInstructions":{"openai":"  ","google":"Unused"}}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Services.PromptFor("openai").Translate != "" || cfg.Services.PromptFor("google").Translate != "" || cfg.TranslationInstructionsFor("openai") != "Use a formal tone" {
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
	if err != nil || !reflect.DeepEqual(loaded.History, cfg.History) || loaded.Hotkeys != cfg.Hotkeys {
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
			if err != nil || got.Appearance.Theme != ThemeSystem {
				t.Fatalf("Load() theme = %q, err = %v, want %q", got.Appearance.Theme, err, ThemeSystem)
			}
		})
	}
}

func TestTrayClickActionNormalizeAndRoundTrip(t *testing.T) {
	for _, action := range TrayClickActions {
		cfg := Default()
		cfg.App.TrayClickAction = action
		if got := Normalize(cfg); got.App.TrayClickAction != action {
			t.Fatalf("Normalize(%q) = %q, want %q", action, got.App.TrayClickAction, action)
		}
	}
	for _, invalid := range []string{"", "selection", "unknown"} {
		cfg := Default()
		cfg.App.TrayClickAction = invalid
		if got := Normalize(cfg); got.App.TrayClickAction != TrayActionPanel {
			t.Fatalf("Normalize(%q) = %q, want %q", invalid, got.App.TrayClickAction, TrayActionPanel)
		}
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	cfg.App.TrayClickAction = TrayActionOcr
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.App.TrayClickAction != TrayActionOcr {
		t.Fatalf("Load() trayClickAction = %q, err = %v", got.App.TrayClickAction, err)
	}
}

func TestOpenAICompatibleServicesNormalizeAndRemove(t *testing.T) {
	got, _, err := decodeSettings([]byte(`{"services":{
		"openai":{"name":" 官方 OpenAI "},
		"openaiCompatible":[
			{"id":"openai-1111","name":" DeepSeek ","baseURL":" https://api.deepseek.com/v1 ","model":" deepseek-chat "},
			{"id":"openai-1111","name":"Duplicate"},{"id":"invalid-id"},{"id":"openai-2222","name":" "}
		],
		"enabled":["openai-1111","openai-stale"],"order":["openai-stale","openai-1111"],
		"translationInstructions":{"openai-1111":" 保留代码术语 ","openai-stale":"should drop"}
	}}`))
	if err != nil {
		t.Fatal(err)
	}

	if got.Services.OpenAIName("openai") != "官方 OpenAI" {
		t.Fatalf("primary OpenAI name = %q", got.Services.OpenAIName("openai"))
	}
	if len(got.Services.OpenAICompatibleIDs()) != 2 {
		t.Fatalf("custom count = %d, want 2: %+v", len(got.Services.OpenAICompatibleIDs()), got.Services)
	}
	if got.Services.OpenAIName("openai-1111") != "DeepSeek" || got.Services.OpenAIName("openai-2222") != "OpenAI 兼容" {
		t.Fatalf("unexpected custom names: %q / %q", got.Services.OpenAIName("openai-1111"), got.Services.OpenAIName("openai-2222"))
	}
	if got.Services.Find("openai-2222").BaseURL != Default().Services.Find("openai").BaseURL || got.Services.Find("openai-2222").Model != Default().Services.Find("openai").Model {
		t.Fatalf("empty custom options did not default: %+v", got.Services.Find("openai-2222"))
	}
	if !slices.Equal(got.Services.EnabledIDs(), []string{"openai-1111"}) || slices.Contains(got.Services.IDs(), "openai-stale") {
		t.Fatalf("stale custom ID was not pruned: enabled=%v order=%v", got.Services.EnabledIDs(), got.Services.IDs())
	}
	if !slices.Contains(got.Services.IDs(), "openai-2222") {
		t.Fatalf("custom ID missing from order: %v", got.Services.IDs())
	}
	if got.TranslationInstructionsFor("openai-1111") != "保留代码术语" || got.Services.PromptFor("openai-stale").Translate != "" {
		t.Fatalf("unexpected instructions: %+v", got.Services)
	}

	got.Services.RemoveOrReset("openai-1111")
	if got.Services.IsOpenAICompatible("openai-1111") || got.Services.IsEnabled("openai-1111") ||
		slices.Contains(got.Services.IDs(), "openai-1111") || got.Services.PromptFor("openai-1111").Translate != "" {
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

func TestApplyLayoutPreservesServiceMembership(t *testing.T) {
	// A stale form can refer to a deleted endpoint and omit one added since it opened.
	current := ServiceSettings{{ID: "google"}, {ID: "openai-work", Name: "Updated"}, {ID: "openai-new", Enabled: true}}
	layout := ServiceSettings{{ID: "openai-deleted"}, {ID: "openai-work", Name: "Stale", Enabled: true}, {ID: "openai-work"}}
	got := current.ApplyLayout(layout)
	if !slices.Equal(got.IDs(), []string{"openai-work", "google", "openai-new"}) ||
		!slices.Equal(got.EnabledIDs(), []string{"openai-work", "openai-new"}) || got[0].Name != "Updated" || current[1].Enabled {
		t.Fatalf("applied stale layout: %+v, current: %+v", got, current)
	}
}

func TestDeepLAndDeepLXEndpoints(t *testing.T) {
	freeDefault := Service{ID: "deepl", Provider: "deepl"}
	if u, err := freeDefault.DeepLEndpoint(false); err != nil || u.String() != "https://api-free.deepl.com/v2/translate" {
		t.Fatalf("free default = %v, %v", u, err)
	}
	if u, err := freeDefault.DeepLEndpoint(true); err != nil || u.String() != "https://api.deepl.com/v2/translate" {
		t.Fatalf("pro default = %v, %v", u, err)
	}
	if u, ok := freeDefault.DeepLUsageEndpoint(false); !ok || u.String() != "https://api-free.deepl.com/v2/usage" {
		t.Fatalf("free usage = %v, %v", u, ok)
	}

	deeplCases := []struct {
		base      string
		wantTrans string
		wantUsage string
		hasUsage  bool
	}{
		{"https://proxy.example", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/prefix/v2", "https://proxy.example/prefix/v2/translate", "https://proxy.example/prefix/v2/usage", true},
		{"https://proxy.example/a%2Fb/v2", "https://proxy.example/a%2Fb/v2/translate", "https://proxy.example/a%2Fb/v2/usage", true},
		{"https://proxy.example/v2/translate", "https://proxy.example/v2/translate", "https://proxy.example/v2/usage", true},
		{"https://proxy.example/a%2Fb/v2/translate/", "https://proxy.example/a%2Fb/v2/translate", "https://proxy.example/a%2Fb/v2/usage", true},
		{"https://proxy.example/a%2Fv2", "https://proxy.example/a%2Fv2", "", false},
		{"https://proxy.example/deepl", "https://proxy.example/deepl", "", false},
	}
	for _, tc := range deeplCases {
		svc := Service{ID: "deepl", Provider: "deepl", ServiceOptions: ServiceOptions{BaseURL: tc.base}}
		u, err := svc.DeepLEndpoint(true)
		if err != nil || u.String() != tc.wantTrans {
			t.Fatalf("DeepLEndpoint(%q) = %v, %v, want %q", tc.base, u, err, tc.wantTrans)
		}
		usage, ok := svc.DeepLUsageEndpoint(true)
		if ok != tc.hasUsage || (ok && usage.String() != tc.wantUsage) {
			t.Fatalf("DeepLUsageEndpoint(%q) = %v, %v, want (%q, %v)", tc.base, usage, ok, tc.wantUsage, tc.hasUsage)
		}
	}
	if _, err := (Service{ID: "deepl", ServiceOptions: ServiceOptions{BaseURL: "ftp://bad"}}).DeepLEndpoint(false); err == nil {
		t.Fatal("accepted invalid deepl scheme")
	}

	deeplxCases := []struct {
		base string
		want string
	}{
		{"http://127.0.0.1:1188", "http://127.0.0.1:1188/translate"},
		{"http://127.0.0.1:1188/?token=abc", "http://127.0.0.1:1188/translate?token=abc"},
		{"https://example.com/deeplx?token=abc", "https://example.com/deeplx?token=abc"},
	}
	for _, tc := range deeplxCases {
		svc := Service{ID: "deeplx", Provider: "deeplx", ServiceOptions: ServiceOptions{BaseURL: tc.base}}
		u, err := svc.DeepLXEndpoint()
		if err != nil || u.String() != tc.want {
			t.Fatalf("DeepLXEndpoint(%q) = %v, %v, want %q", tc.base, u, err, tc.want)
		}
	}
	if _, err := (Service{ID: "deeplx"}).DeepLXEndpoint(); err == nil {
		t.Fatal("accepted empty deeplx url")
	}
}
