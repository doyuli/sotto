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
)

func TestBackupRoundTrip(t *testing.T) {
	// Explicitly cleared shortcuts and custom service IDs must survive a restore.
	cfg := Default()
	cfg.OCR.Engine = EngineWinRT
	vision := NewOCRService(OCROpenAI)
	vision.Name, vision.Model, vision.Prompt.Recognize = "Vision", "image-model", "Keep whitespace"
	cfg.OCR.Services = []OCRService{NewOCRService(OCRBaidu), vision}
	cfg.Translation.TargetLanguage = "ja"
	cfg.Translation.Input = InputSettings{FlattenNewlines: true, StripMarkdown: true}
	cfg.Translation.CopyFormats = []string{"kebab", "snake"}
	cfg.Hotkeys.History = ""
	cfg.Hotkeys.OcrText = "Ctrl+Shift+K"
	cfg.Services = append(cfg.Services, Service{ID: "openai-relay", Provider: "openai-compatible", Name: "Relay", ServiceOptions: ServiceOptions{Model: "custom"}})
	cfg.Services = cfg.Services.WithEnabled("openai-relay")
	cfg.Services.Find("openai-relay").Manual = true
	cfg.Services.Find("openai-relay").Prompt = PromptSettings{Mode: Custom, Translate: "Keep code unchanged", Polish: "Formal", Summarize: "Brief", Custom: "Explain {{text}} in {{target}}"}
	cfg = Normalize(cfg)
	const password = "备份密码六位"
	const secret = "synthetic-service-credential"
	credentials := map[string]string{"openai-relay-key": secret, "ocr-baidu-secret": secret, "ocr-baidu-access": "account", vision.ID + "-secret": secret}

	for _, tc := range []struct {
		name, password string
		credentials    map[string]string
	}{
		{name: "settings only"},
		{name: "encrypted", password: password, credentials: credentials},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "preferences."+BackupExtension)
			if err := SaveBackup(path, cfg, tc.credentials, tc.password, "test"); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte(secret)) {
				t.Fatal("service credential was written in plaintext")
			}
			file, err := OpenBackup(path)
			if err != nil {
				t.Fatal(err)
			}
			if file.CreatedAt.IsZero() || file.AppVersion != "test" {
				t.Fatal("missing backup metadata")
			}
			if file.Platform != runtime.GOOS {
				t.Fatalf("backup platform = %q, want %q", file.Platform, runtime.GOOS)
			}
			got, savedKeys, err := file.Decode(tc.password)
			if err != nil || !reflect.DeepEqual(got, cfg) || !reflect.DeepEqual(savedKeys, tc.credentials) {
				t.Fatalf("backup round trip did not preserve settings and credentials: %v", err)
			}
			if tc.password == "" {
				return
			}
			if _, _, err := file.Decode("incorrect password"); err == nil {
				t.Fatal("opened encrypted backup with a wrong password")
			}
			if file.Platform == "windows" {
				file.Platform = "darwin"
			} else {
				file.Platform = "windows"
			}
			if _, _, err := file.Decode(password); !errors.Is(err, ErrBackupUnlock) {
				t.Fatalf("changed platform was not detected: %v", err)
			}
			file.Platform = runtime.GOOS
			file.AppVersion = "changed"
			if _, _, err := file.Decode(password); !errors.Is(err, ErrBackupUnlock) {
				t.Fatal("accepted modified metadata")
			}
			file.AppVersion = "test"
			file.Ciphertext[len(file.Ciphertext)-1] ^= 1
			if _, _, err := file.Decode(password); err == nil {
				t.Fatal("opened encrypted backup after tampering")
			}
		})
	}
}

func TestBackupRequiresSourcePlatform(t *testing.T) {
	// Reject incomplete headers before offering a password or choosing shortcut defaults.
	path := filepath.Join(t.TempDir(), "missing-platform.sotto-backup")
	for _, password := range []string{"", "sample"} {
		if err := SaveBackup(path, Default(), nil, password, "test"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		for _, platform := range []string{"", `null`, `""`, `"unknown"`} {
			delete(doc, "platform")
			if platform != "" {
				doc["platform"] = json.RawMessage(platform)
			}
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenBackup(path); err == nil {
				t.Fatalf("accepted platform %q (encrypted=%v)", platform, password != "")
			}
		}
	}
}

func TestBackupRejectsInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences."+BackupExtension)
	if err := SaveBackup(path, Default(), map[string]string{"openai-key": "secret"}, "", "test"); err == nil {
		t.Fatal("accepted an unencrypted backup with credentials")
	}
	if err := SaveBackup(path, Default(), nil, "只有五个字", "test"); err == nil {
		t.Fatal("accepted a five-character backup password")
	}
	for _, data := range []string{
		`{"targetLanguage":"ja"}`,
		`{"format":"sotto-settings","version":1,"platform":"windows","settings":{}}`,
		`{"format":"sotto-settings","version":1,"platform":"windows","settings":{"schemaVersion":2}}`,
		`{"format":"sotto-settings","version":1,"platform":"windows","settings":{"schemaVersion":2,"services":[],"hotkeys":{},"History":{}}}`,
		`{"format":"sotto-settings","version":1,"platform":"windows","settings":{"schemaVersion":2,"services":[],"hotkeys":null,"history":{}}}`,
		`{"format":"sotto-settings","version":1,"platform":"windows","settings":{},"ciphertext":"YQ=="}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenBackup(path); err == nil {
			t.Fatalf("accepted invalid document %s", data)
		}
	}
}

func TestPlainBackupEmbedsSettingsFile(t *testing.T) {
	// Users can extract the complete settings object and use it as settings.json.
	dir := t.TempDir()
	cfg := Default()
	cfg.Services.Find("magpie").ServiceOptions = ServiceOptions{Port: 1234, Model: "local"}
	cfg.Translation.TargetLanguage = "ja"
	path := filepath.Join(dir, "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "saved.sotto-backup")
	if err := SaveBackup(backup, cfg, nil, "", "test"); err != nil {
		t.Fatal(err)
	}
	staged, err := StagePreviousSettings(dir, cfg, "test")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{backup, staged} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var b struct {
			Version  int
			Platform string
			Settings map[string]any
		}
		if err := json.Unmarshal(data, &b); err != nil {
			t.Fatal(err)
		}
		if b.Version != 1 || b.Platform != runtime.GOOS || b.Settings["schemaVersion"] != float64(2) || !reflect.DeepEqual(b.Settings, want) {
			t.Fatalf("backup differs from local settings: %s", data)
		}
	}
}

func TestBackupRejectsUnsupportedVersions(t *testing.T) {
	// The envelope version is authenticated independently of the settings schema.
	file, err := newBackup(Default(), "test")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "unsupported.sotto-backup")
	for _, version := range []int{0, 2} {
		file.Version = version
		data, err := file.marshal()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenBackup(path); err == nil {
			t.Fatalf("accepted container version %d", version)
		}
	}

	file.Version = 1
	file.Settings = nil
	file.Salt = []byte("0123456789abcdef")
	const password = "sample"
	aead, err := backupCipher(password, file.Salt)
	if err != nil {
		t.Fatal(err)
	}
	for _, settings := range []string{
		`{"services":{},"hotkeys":{},"history":{}}`,
		`{"schemaVersion":1}`,
		`{"schemaVersion":3}`,
		`{"schemaVersion":2,"services":[],"hotkeys":{},"history":{}}`,
	} {
		file.Ciphertext = aead.Seal(nil, nil, []byte(`{"settings":`+settings+`}`), file.associatedData())
		if _, _, err := file.Decode(password); err == nil || errors.Is(err, ErrBackupUnlock) {
			t.Fatalf("invalid settings after decryption: %s, %v", settings, err)
		}
	}
	file.Version++
	if _, _, err := file.Decode(password); !errors.Is(err, ErrBackupUnlock) {
		t.Fatalf("header tampering: %v", err)
	}
}

func TestBackupRejectsPartialSettings(t *testing.T) {
	// Incomplete backups used to reactivate recording and reset cleared shortcuts.
	cfg := Default()
	cfg.Hotkeys.Panel = ""
	cfg.History = HistorySettings{}
	cfg.Services = cfg.Services.WithEnabled()
	cfg.Translation.CopyFormats = []string{}
	file, err := newBackup(cfg, "test")
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeBackupSettings(file.Settings)
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("explicitly cleared preferences lost: %v", err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"missing version": func(doc map[string]any) { delete(doc, "schemaVersion") },
		"future version":  func(doc map[string]any) { doc["schemaVersion"] = 3 },
		"app":             func(doc map[string]any) { delete(doc, "app") },
		"appearance":      func(doc map[string]any) { doc["appearance"] = nil },
		"selection":       func(doc map[string]any) { doc["selection"] = map[string]any{} },
		"input":           func(doc map[string]any) { delete(doc["translation"].(map[string]any), "input") },
		"services":        func(doc map[string]any) { doc["services"] = []any{} },
		"execution": func(doc map[string]any) {
			delete(doc["services"].([]any)[0].(map[string]any), "manual")
		},
		"endpoint": func(doc map[string]any) {
			for _, raw := range doc["services"].([]any) {
				service := raw.(map[string]any)
				if service["id"] == "openai" {
					service["options"].(map[string]any)["baseURL"] = " "
				}
			}
		},
		"binding":           func(doc map[string]any) { delete(doc["hotkeys"].(map[string]any), "panel") },
		"recording":         func(doc map[string]any) { delete(doc["history"].(map[string]any), "enabled") },
		"retention":         func(doc map[string]any) { doc["history"].(map[string]any)["retentionDays"] = nil },
		"invalid retention": func(doc map[string]any) { doc["history"].(map[string]any)["retentionDays"] = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			var doc map[string]any
			if err := json.Unmarshal(file.Settings, &doc); err != nil {
				t.Fatal(err)
			}
			mutate(doc)
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decodeBackupSettings(data); err == nil {
				t.Fatal("accepted incomplete backup")
			}
		})
	}
}

func TestPlainBackupReturnsIndependentSettings(t *testing.T) {
	// An edit made during a restore attempt must not change a subsequent attempt.
	cfg := Default()
	cfg.Services.Find("openai").Prompt.Translate = "original"
	path := filepath.Join(t.TempDir(), "saved.sotto-backup")
	if err := SaveBackup(path, cfg, nil, "", "test"); err != nil {
		t.Fatal(err)
	}
	file, err := OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	first, _, err := file.Decode("")
	if err != nil {
		t.Fatal(err)
	}
	first.Translation.CopyFormats[0] = "edited"
	first.Services[0].ID = "edited"
	first.Services.Find("openai").Prompt.Translate = ""
	next, _, err := file.Decode("")
	if err != nil || !reflect.DeepEqual(next, cfg) {
		t.Fatalf("restore reused mutable settings: %+v (%v)", next, err)
	}
}

func TestInvalidPromptOnlyBlocksAffectedServiceAndRestore(t *testing.T) {
	// A prompt error in a hand-edited file must not send the entire settings document through damaged-file recovery.
	cfg := Default()
	cfg.Services.Find("openai").Prompt = PromptSettings{Mode: Custom, Translate: "saved"}
	cfg.Translation.TargetLanguage = "de"
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Translation.TargetLanguage != "de" || got.Services.PromptFor("openai").Translate != "saved" || got.Services.Find("openai").ValidatePrompt() == nil {
		t.Fatalf("unexpected load: %v %v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeBackupSettings(data); err == nil {
		t.Fatal("invalid custom prompt accepted for restore")
	}
	if _, err := StagePreviousSettings(t.TempDir(), got, "test"); err == nil {
		t.Fatal("staged an unrestorable snapshot")
	}
	// A failed export must leave the previous recovery point usable.
	backup := filepath.Join(t.TempDir(), "previous."+BackupExtension)
	if err := SaveBackup(backup, Default(), nil, "", "test"); err != nil {
		t.Fatal(err)
	}
	if err := SaveBackup(backup, got, nil, "", "test"); err == nil {
		t.Fatal("exported an unrestorable backup")
	}
	if _, err := OpenBackup(backup); err != nil {
		t.Fatalf("lost the existing backup: %v", err)
	}
}

func TestBackupSurvivesNewDefaults(t *testing.T) {
	// Adding a built-in used to invalidate every previously exported snapshot.
	file, err := newBackup(Default(), "test")
	if err != nil {
		t.Fatal(err)
	}
	old := builtinServiceOrder
	t.Cleanup(func() { builtinServiceOrder = old })
	builtinServiceOrder = append(slices.Clone(old), "future-service")
	var doc map[string]any
	if err := json.Unmarshal(file.Settings, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc["appearance"].(map[string]any), "bodyFontSize")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := decodeBackupSettings(raw)
	if err != nil {
		t.Fatal(err)
	}
	if svc := cfg.Services.Find("future-service"); svc == nil || svc.Enabled || cfg.Appearance.BodyFontSize != DefaultBodyFontSize {
		t.Fatal("new service or preference was not safely defaulted")
	}
}
