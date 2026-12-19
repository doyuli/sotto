package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestSettingsMigrationWritesOnce(t *testing.T) {
	// Legacy enablement order is independent of card order. Both loads must
	// select the same first provider and retain explicitly disabled defaults.
	for _, version := range []string{"", `"schemaVersion":1,`} {
		path := filepath.Join(t.TempDir(), "settings.json")
		old := `{` + version + `"minimalTranslation":true,"minimalAutoHide":true,"bubble":{"autoHide":false},
			"bodyFontSize":19,"theme":"dark","targetLanguage":"ja","copyFormats":[],
			"protectClipboard":true,"selectionButton":true,"autoUpdate":true,"openAtLogin":true,
			"identifier":{"autoSplit":false,"stripCodeComments":true,"flattenNewlines":true,"stripMarkdown":true},
			"hotkeys":{"panel":null},"history":{"enabled":false,"retentionDays":0},
			"services":{"order":["openai-custom","google"],"enabled":["google","","openai-custom"],
			"openaiCompatible":[{"id":"openai-custom","name":"Relay","baseURL":"https://example.com","model":"model"}],
			"openai":{"translationInstructions":"legacy"},"globalTranslationInstructions":"global",
			"translationInstructions":{"openai-custom":"override"}}}`
		if err := os.WriteFile(path, []byte(old), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		services := got.Services
		if !got.Translation.IsMinimal() || !got.Translation.Minimal.AutoHide || got.Translation.Bubble.AutoHide || got.Appearance.BodyFontSize != 19 ||
			got.Appearance.Theme != "dark" || got.Translation.TargetLanguage != "ja" || got.Translation.CopyFormats == nil || len(got.Translation.CopyFormats) != 0 ||
			!got.Selection.ProtectClipboard || !got.Selection.ShowButton || !got.App.AutoUpdate || !got.App.OpenAtLogin ||
			!reflect.DeepEqual(got.Translation.Input, (InputSettings{StripCommentMarkers: true, FlattenNewlines: true, StripMarkdown: true})) ||
			got.Hotkeys.Panel != "" || !reflect.DeepEqual(got.History, (HistorySettings{})) ||
			!slices.Equal(services.EnabledIDs(), []string{"openai-custom", "google"}) ||
			got.TranslationInstructionsFor("openai") != "legacy" || got.TranslationInstructionsFor("openai-custom") != "override" ||
			got.Translation.Instructions != "global" || services.Find("openai-custom").DisplayName() != "Relay" {
			t.Fatalf("lost migrated preferences: %+v", got)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			SchemaVersion int
			Services      []Service
		}
		if err := json.Unmarshal(raw, &doc); err != nil || doc.SchemaVersion != 2 || len(doc.Services) < 2 ||
			doc.Services[0].ID != "openai-custom" || doc.Services[0].Provider != "openai-compatible" || doc.Services[0].Model != "model" {
			t.Fatalf("unexpected migrated file: %s (%v)", raw, err)
		}
		stamp := time.Unix(1000000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		next, err := Load(path)
		if err != nil || !reflect.DeepEqual(got, next) {
			t.Fatalf("second load changed settings: %+v (%v)", next, err)
		}
		stat, err := os.Stat(path)
		if err != nil || !stat.ModTime().Equal(stamp) {
			t.Fatal("second load rewrote v2", err)
		}
	}
}

func TestUnsupportedSettingsVersionPreservesFile(t *testing.T) {
	for _, version := range []string{"3", "0", "-1", "null", `"2"`, "2.5"} {
		path := filepath.Join(t.TempDir(), "settings.json")
		original := []byte(`{"schemaVersion":` + version + `,"history":{"enabled":false}}`)
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); !errors.Is(err, errSettingsVersion) {
			t.Fatalf("version %s: %v", version, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, original) {
			t.Fatalf("version %s overwritten: %s (%v)", version, raw, err)
		}
	}
}

func TestSettingsIgnoreUnknownFields(t *testing.T) {
	// Unknown fields must not be copied into a settings-only backup.
	var cfg Settings
	raw := `{"schemaVersion":2,"future":1,"translation":{"input":{"future":true}},
		"hotkeys":{"future":"Alt+J","panel":null},"services":[
		{"id":"openai-work","provider":"openai-compatible","future":2,"options":{"model":"work","future":3}}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(cfg)
	if err != nil || bytes.Contains(data, []byte("future")) || cfg.Hotkeys.Panel != "" || cfg.Services.ModelName("openai-work") != "work" {
		t.Fatalf("unexpected settings after decoding extensions: %s (%v)", data, err)
	}
}

func TestFailedLegacyConversionKeepsOriginal(t *testing.T) {
	// An incompatible field in a valid legacy document used to reset all preferences.
	path := filepath.Join(t.TempDir(), "settings.json")
	const legacy = `{"targetLanguage":"ja","services":{"enabled":"google"}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("failed migration returned writable defaults")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != legacy {
		t.Fatalf("legacy document overwritten: %s (%v)", raw, err)
	}
}

func TestMigrationWriteFailureKeepsOriginal(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires POSIX directory permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	const legacy = `{"targetLanguage":"ja"}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	})
	if _, err := Load(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected migration write failure: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != legacy {
		t.Fatalf("failed migration changed original: %s (%v)", raw, err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Translation.TargetLanguage != "ja" {
		t.Fatalf("migration retry failed: %+v (%v)", cfg, err)
	}
}

func TestV2ExplicitEmptyPreferences(t *testing.T) {
	var cfg Settings
	if err := json.Unmarshal([]byte(`{"schemaVersion":2,"services":[],"translation":{"copyFormats":[]},"hotkeys":{"panel":null}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Services.EnabledIDs()) != 0 || !slices.Equal(cfg.Services.IDs(), builtinServiceOrder) ||
		len(cfg.Translation.CopyFormats) != 0 || cfg.Translation.CopyFormats == nil || cfg.Hotkeys.Panel != "" || cfg.Hotkeys.Selection != Default().Hotkeys.Selection {
		t.Fatalf("empty preferences were replaced by defaults: %+v", cfg)
	}
}

func TestV2DoesNotApplyLegacySettings(t *testing.T) {
	// The same shortcut string only receives the old default during migration.
	var current Settings
	data := []byte(`{"schemaVersion":2,"targetLanguage":"ja","minimalTranslation":true,
		"hotkeys":{"panel":""},"services":[{"id":"openai","provider":"openai-compatible",
		"options":{"translationInstructions":"old instructions"}}]}`)
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatal(err)
	}
	if current.Translation.TargetLanguage != Default().Translation.TargetLanguage ||
		current.Translation.IsMinimal() || current.Hotkeys.Panel != "" ||
		current.TranslationInstructionsFor("openai") != "" {
		t.Fatalf("v2 interpreted legacy fields: %+v", current)
	}

	migrated, err := migrateV1ToV2([]byte(`{"targetLanguage":"ja","minimalTranslation":true,
		"hotkeys":{"panel":""},"services":{"openai":{"translationInstructions":"old instructions"}}}`))
	if err != nil || migrated.Translation.TargetLanguage != "ja" ||
		!migrated.Translation.IsMinimal() || migrated.Hotkeys.Panel != Default().Hotkeys.Panel ||
		migrated.TranslationInstructionsFor("openai") != "old instructions" {
		t.Fatalf("v1 conversion lost settings: %+v (%v)", migrated, err)
	}
}

func TestMigrateNullHotkeySectionKeepsDefaults(t *testing.T) {
	// V1 treated a null section as missing, whereas null actions clear bindings.
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hotkeys":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	for load := 1; load <= 2; load++ {
		cfg, err := Load(path)
		if err != nil || cfg.Hotkeys != defaultHotkeys(runtime.GOOS) {
			t.Fatalf("load %d: hotkeys = %+v, err = %v", load, cfg.Hotkeys, err)
		}
	}
}

func TestSaveInvalidServicePreservesSettings(t *testing.T) {
	// A service list accepted on write but rejected on read used to reset preferences at startup.
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	cfg.Translation.TargetLanguage = "ja"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	for _, extra := range []Service{cfg.Services[0], {ID: "openai-work", Provider: "google"}} {
		invalid := cfg.Clone()
		invalid.Services = append(invalid.Services, extra)
		if err := Save(path, invalid); err == nil {
			t.Fatalf("saved invalid service %q", extra.ID)
		}
		got, err := Load(path)
		if err != nil || !reflect.DeepEqual(got, cfg) {
			t.Fatalf("failed save changed previous settings: %+v, %v", got, err)
		}
	}
}

func TestServiceExecutionRoundTrip(t *testing.T) {
	// Enabling and reordering services must preserve their independent execution choices.
	cfg := Default()
	cfg.Services = append(cfg.Services, NewOpenAICompatibleService("openai-alt"))
	cfg.Services.Find("openai").Prompt.Mode = Summarize
	cfg.Services.Find("openai-alt").Manual = true
	cfg.Services.Find("google").Manual = true
	cfg.Services = cfg.Services.WithEnabled("openai", "openai-alt").Reorder("openai-alt")
	cfg = Normalize(cfg)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := Load(path)
	if err != nil || !slices.Equal(saved.Services, cfg.Services) {
		t.Fatalf("execution preferences lost on reload: %v, %v", saved.Services, err)
	}
	auto, manual := saved.Services.RunIDs("")
	if !slices.Equal(auto, []string{"openai"}) || !slices.Equal(manual, []string{"openai-alt"}) {
		t.Fatalf("automatic=%v manual=%v", auto, manual)
	}
	if running, waiting := saved.Services.RunIDs("google"); len(running)+len(waiting) != 0 {
		t.Fatal("disabled service was available for an explicit request")
	}
}

func TestOCREngineCompatibility(t *testing.T) {
	// Missing preferences and engines from a different desktop must never disable screenshots.
	for _, tt := range []struct{ goos, engine, want string }{
		{"windows", "", EnginePPOCR},
		{"windows", EngineWinRT, EngineWinRT},
		{"windows", EngineVision, EnginePPOCR},
		{"windows", "missing", EnginePPOCR},
		{"darwin", "", EngineVision},
		{"darwin", EngineWinRT, EngineVision},
		{"darwin", EnginePPOCR, EngineVision},
	} {
		if got := ocrEngineFor(tt.goos, tt.engine); got != tt.want {
			t.Errorf("%s: %q became %q, want %q", tt.goos, tt.engine, got, tt.want)
		}
	}
	for _, doc := range []string{`{}`, `{"schemaVersion":2}`, `{"schemaVersion":2,"ocr":{"engine":"missing"}}`} {
		var cfg Settings
		if err := json.Unmarshal([]byte(doc), &cfg); err != nil || cfg.OCR.Engine != ocrEngineFor(runtime.GOOS, "") {
			t.Errorf("load %s: OCR=%+v, err=%v", doc, cfg.OCR, err)
		}
	}
}
