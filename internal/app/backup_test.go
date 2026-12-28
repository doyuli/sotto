package app

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/keys"
	"sotto/internal/ui/bubble"
)

func fullBackup(cfg config.Settings, credentials map[string]string) config.BackupData {
	return config.BackupData{Settings: cfg, Sections: config.BackupAll, Credentials: credentials}
}

// Exercise the same snapshot recheck as the native confirmation dialog.
func restoreWithChoice(t *testing.T, a *application, data config.BackupData, scope config.BackupScope, replace bool) (string, error) {
	t.Helper()
	selection := config.BackupSelection{Sections: scope}
	msg, err := a.commitSettingsBackup(t.Context(), data, selection, nil)
	var conflicts serviceConflicts
	if !errors.As(err, &conflicts) {
		return msg, err
	}
	conflicts.replace = replace
	return a.commitSettingsBackup(t.Context(), data, selection, &conflicts)
}

func TestBackupDialogFilename(t *testing.T) {
	// Supplying the suffix in the macOS name field caused the panel to append it twice.
	date := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	for platform, want := range map[string]string{
		"darwin":  "Sotto-2026-12-11-1530",
		"windows": "Sotto-2026-12-11-1530.sotto-backup",
	} {
		if got := backupDialogFilename(date, platform); got != want {
			t.Errorf("%s suggested filename = %q, want %q", platform, got, want)
		}
	}
}

func TestRestoreBackupHotkeyDefault(t *testing.T) {
	// Importing Windows defaults on macOS used to replace Option shortcuts with Ctrl+Option.
	for _, tc := range []struct {
		source, target string
		keep           bool
	}{
		{"windows", "darwin", true}, {"darwin", "windows", true},
		{"windows", "windows", false}, {"darwin", "darwin", false},
	} {
		if keep := fullBackup(config.Default(), nil).DefaultRestore(tc.source, tc.target).KeepHotkeys; keep != tc.keep {
			t.Errorf("%s to %s: keep shortcuts = %t", tc.source, tc.target, keep)
		}
	}
}

func TestRestoreBackupRequiresServiceConfirmation(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "keep"
		if replace {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			// A credential added after the initial restore preview must still require confirmation.
			current := config.Default()
			next := config.Default()
			next.Translation.TargetLanguage = "ja"
			incoming := map[string]string{keys.OpenAIKey: "backup-openai", keys.DeeplKey: "backup-deepl"}
			keyring := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local-openai"}}
			dir := t.TempDir()
			a := &application{cfg: current, cfgPath: filepath.Join(dir, "settings.json"), keys: keyring, bubbles: bubble.NewManager(nil, bubble.Actions{})}

			_, err := a.commitSettingsBackup(t.Context(), fullBackup(next, incoming), config.BackupSelection{Sections: config.BackupAll}, nil)
			var conflict serviceConflicts
			if !errors.As(err, &conflict) || !slices.Equal(conflict.ids, []string{"openai"}) {
				t.Fatalf("expected an OpenAI conflict, got %v", err)
			}
			if len(keyring.writes) != 0 || a.settings().Translation.TargetLanguage != current.Translation.TargetLanguage {
				t.Fatal("restore mutated live settings or keys before confirmation")
			}
			if _, err := os.Stat(a.cfgPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("restore persisted settings before confirmation: %v", err)
			}

			conflict.replace = replace
			if _, err := a.commitSettingsBackup(t.Context(), fullBackup(next, incoming), config.BackupSelection{Sections: config.BackupAll}, &conflict); err != nil {
				t.Fatal(err)
			}
			want := "local-openai"
			if replace {
				want = "backup-openai"
			}
			if keyring.values[keys.OpenAIKey] != want || keyring.values[keys.DeeplKey] != "backup-deepl" {
				t.Fatal("restore ignored the decision or failed to fill an absent credential")
			}
			saved, err := config.Load(a.cfgPath)
			if err != nil || saved.Translation.TargetLanguage != "ja" || a.settings().Translation.TargetLanguage != "ja" {
				t.Fatalf("restore did not publish the committed settings: %v", err)
			}
			backup, err := a.previousBackup(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			key, err := a.undoKey(false)
			if err != nil {
				t.Fatal(err)
			}
			data, err := backup.DecodeUndo(key)
			original, credentials := data.Settings, data.Credentials
			if err != nil || original.Translation.TargetLanguage != current.Translation.TargetLanguage || credentials[keys.OpenAIKey] != "local-openai" {
				t.Fatalf("incorrect settings snapshot before restoring: %v", err)
			}
		})
	}
}

func TestRestoreBackupRollsBackCredentialsAndHotkeys(t *testing.T) {
	// A failed settings replacement must unwind keyring writes and new shortcut registrations.
	current := config.Default()
	keyring := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local-openai"}}
	backend := testShortcutRegistry{held: make(map[string]bool)}
	dir := t.TempDir()
	last := current
	last.Translation.TargetLanguage = "fr"
	recoveryPath := filepath.Join(dir, previousSettingsBackup)
	if _, err := config.SaveUndo(recoveryPath, last, nil, make([]byte, 32), "test"); err != nil {
		t.Fatal(err)
	}
	blockedPath := filepath.Join(dir, "settings.json")
	if err := os.Mkdir(blockedPath, 0700); err != nil {
		t.Fatal(err)
	}
	a := &application{cfg: current, cfgPath: blockedPath, keys: keyring, bubbles: bubble.NewManager(nil, bubble.Actions{}), shortcutBackend: backend}
	if err := a.applyHotkeys(current.Hotkeys); err != nil {
		t.Fatal(err)
	}
	next := current
	next.Hotkeys.OcrText = "Ctrl+Shift+K"
	next.Hotkeys.Panel = ""

	incoming := map[string]string{keys.OpenAIKey: "backup-openai", keys.DeeplKey: "backup-deepl"}
	if _, err := restoreWithChoice(t, a, fullBackup(next, incoming), config.BackupAll, true); err == nil {
		t.Fatal("restore accepted an unwritable settings path")
	}
	recovery, err := config.OpenUndo(recoveryPath)
	if err != nil {
		t.Fatal(err)
	}
	data, err := recovery.DecodeUndo(make([]byte, 32))
	settings := data.Settings
	if err != nil || settings.Translation.TargetLanguage != "fr" {
		t.Fatalf("failed restore replaced previous recovery point: %v", err)
	}
	if a.settings().Hotkeys != current.Hotkeys || !backend.held[current.Hotkeys.Panel] || backend.held[next.Hotkeys.OcrText] {
		t.Fatal("failed restore changed active shortcuts")
	}
	if keyring.values[keys.OpenAIKey] != "local-openai" || keyring.values[keys.DeeplKey] != "" {
		t.Fatal("failed restore did not restore original credentials")
	}
}

func TestRestoreBackupWithoutCredentialsDisablesChangedEndpoint(t *testing.T) {
	// A new endpoint without a key stays disabled until it can be configured.
	current := config.Default()
	a := &application{
		cfg: current, cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		keys: &serviceTestKeyring{values: map[string]string{}}, bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	next := config.Default()
	next.Services.Find("openai").BaseURL = "https://new.example/v1"
	next.Services.Find("openai").Enabled = true
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(next, nil), config.BackupSelection{Sections: config.BackupAll}, nil); err != nil {
		t.Fatal(err)
	}
	got := a.settings()
	if got.Services.Find("openai").BaseURL != next.Services.Find("openai").BaseURL || got.Services.IsEnabled("openai") {
		t.Fatal("restored endpoint must wait for the user to check credentials")
	}
}

func TestRestoreLocalTranslationWithoutKey(t *testing.T) {
	// A local endpoint in a settings-only backup must not inherit a cloud key.
	a, ring := ocrApp(t)
	ring.values[keys.OpenAIKey] = "cloud"
	next := config.Default()
	item := next.Services.Find("openai")
	item.BaseURL, item.Enabled = "http://[::1]:11434/v1", true
	if _, err := restoreWithChoice(t, a, fullBackup(next, nil), config.BackupServices, true); err != nil {
		t.Fatal(err)
	}
	got := a.cfg.Services.Find(item.ID)
	if got.BaseURL != item.BaseURL || !got.Enabled || ring.values[keys.OpenAIKey] != "" {
		t.Fatal("restored local service was disabled or retained the cloud key")
	}
}

func TestRestoreBackupPreservesDevicePreferences(t *testing.T) {
	// Restoring a shorter retention preference must not silently prune local translations.
	ctx := t.Context()
	dir := t.TempDir()
	now := time.Now().AddDate(0, 0, -45)
	store, err := history.Open(ctx, dir, history.Policy{Enabled: true}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	record := store.Begin(history.Key{Text: "old", SourceLang: "en", TargetLang: "ja"}, nil)
	if ok, err := store.Record(ctx, record, history.Task{Provider: "google"}, "古い", history.ResultText); err != nil || !ok {
		t.Fatalf("seed translation: %t, %v", ok, err)
	}
	record.Done()
	now = now.AddDate(0, 0, 45)
	current := config.Default()
	current.History.RetentionDays = 0
	a := &application{
		cfg: current, cfgPath: filepath.Join(dir, "settings.json"), history: store,
		keys: &serviceTestKeyring{values: map[string]string{}}, bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	next := current
	next.History.RetentionDays = 30
	next.History.Enabled = false
	next.App.OpenAtLogin = true
	next.Translation.TargetLanguage = "ja"
	if _, err := a.commitSettingsBackup(ctx, fullBackup(next, nil), config.BackupSelection{Sections: config.BackupAll}, nil); err != nil {
		t.Fatal(err)
	}
	if count, err := store.Count(ctx); err != nil || count != 1 {
		t.Fatalf("restore pruned history: count=%d, err=%v", count, err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []config.Settings{saved, a.settings()} {
		if got.History != current.History || got.App.OpenAtLogin != current.App.OpenAtLogin || got.Translation.TargetLanguage != "ja" {
			t.Fatal("restore changed device preferences or skipped translation preferences")
		}
	}
}

func TestRestoreDoesNotCombineCredentialGroups(t *testing.T) {
	// A saved key without a region must not inherit another account's region after replacement.
	cfg := config.Default()
	local := &serviceTestKeyring{values: map[string]string{keys.AzureKey: "local", keys.AzureRegion: "region"}}
	a := &application{keys: local, cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	incoming := map[string]string{keys.AzureKey: "replacement"}
	if _, err := restoreWithChoice(t, a, fullBackup(cfg, incoming), config.BackupAll, false); err != nil {
		t.Fatal(err)
	}
	if local.values[keys.AzureKey] != "local" || local.values[keys.AzureRegion] != "region" {
		t.Fatal("keep split the local credential group")
	}
	if _, err := restoreWithChoice(t, a, fullBackup(cfg, incoming), config.BackupAll, true); err != nil {
		t.Fatal(err)
	}
	if local.values[keys.AzureKey] != "replacement" || local.values[keys.AzureRegion] != "" {
		t.Fatal("replace mixed credentials from two accounts")
	}
}

func TestBackupHotkeyConflictWithInactiveBinding(t *testing.T) {
	// A shortcut that failed to register at startup still reserves its place in saved preferences.
	cfg := config.Default()
	a := &application{cfg: cfg, shortcutBackend: testShortcutRegistry{held: map[string]bool{}}}
	next := cfg
	next.Hotkeys.OcrText = cfg.Hotkeys.Panel
	if err := a.commitBackupHotkeys(&next, cfg.Hotkeys, func() error { t.Fatal("saved conflicting shortcut"); return nil }); err == nil {
		t.Fatal("accepted duplicate binding")
	}
}

func TestRestoreKeepLocalHotkeys(t *testing.T) {
	local, imported := config.Default(), config.Default()
	local.Hotkeys.Panel = ""
	imported.Translation.TargetLanguage = "ja"
	a := &application{cfg: local, cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: &serviceTestKeyring{values: map[string]string{}}, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(imported, nil), config.BackupSelection{Sections: config.BackupAll, KeepHotkeys: true}, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Translation.TargetLanguage != "ja" || saved.Hotkeys != local.Hotkeys {
		t.Fatalf("restore changed local bindings: %+v (%v)", saved.Hotkeys, err)
	}
}

func TestSettingsOnlyBackupKeepsCompleteLocalService(t *testing.T) {
	// #156: an ordinary update should restore configured services without
	// requiring credentials in the file or modifying the system keyring.
	a, store := ocrApp(t)
	relay := config.NewOpenAICompatibleService(config.NewOpenAICompatibleID())
	relay.BaseURL, relay.Model = "https://relay.example/v1", "new"
	a.cfg.Services = append(a.cfg.Services, relay)
	store.values[keys.OpenAIKeyFor(relay.ID)] = "local"
	store.values[keys.DeeplKey] = "local-deepl"
	saved := a.cfg.Clone()
	saved.Services = saved.Services.WithEnabled(relay.ID, "deepl").Reorder(relay.ID, "deepl")
	saved.Services.Find(relay.ID).Model = "original"
	saved.Appearance.Theme = config.ThemeDark
	path := filepath.Join(t.TempDir(), "update.sotto-backup")
	if err := config.SaveBackup(path, saved, config.BackupSelection{Sections: config.BackupAll}, nil, "", "test"); err != nil {
		t.Fatal(err)
	}
	file, err := config.OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := file.Decode("")
	if err != nil || len(data.Credentials) != 0 {
		t.Fatal("expected settings only", err)
	}
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupAll}); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(a.cfgPath)
	if err != nil || *got.Services.Find(relay.ID) != relay || got.Services[0].ID != relay.ID || got.Appearance.Theme != config.ThemeDark || store.values[keys.OpenAIKeyFor(relay.ID)] != "local" || store.values[keys.DeeplKey] != "local-deepl" {
		t.Fatal("settings-only restore lost preferences, services or local credentials", err)
	}
}

func TestRestoreKeepsEndpointWithLocalKey(t *testing.T) {
	// Restoring twice used to enable the new URL with the retained local key.
	for _, tc := range []struct {
		name     string
		incoming map[string]string
		replace  bool
	}{
		{"settings only", nil, false},
		{"keep local", map[string]string{keys.OpenAIKey: "imported"}, false},
		{"replace", map[string]string{keys.OpenAIKey: "imported"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, imported := config.Default(), config.Default()
			local.Services.Find("openai").Name = "local service"
			imported.Services.Find("openai").BaseURL = "https://relay.example/v1"
			imported.Translation.TargetLanguage = "ja"
			store := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local"}}
			a := &application{cfg: local, cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: store, bubbles: bubble.NewManager(nil, bubble.Actions{})}

			for _, enabled := range []bool{false, true, true} {
				imported.Services.Find("openai").Enabled = enabled
				_, err := restoreWithChoice(t, a, fullBackup(imported, tc.incoming), config.BackupAll, tc.replace)
				if err != nil {
					t.Fatal(err)
				}
				saved, err := config.Load(a.cfgPath)
				if err != nil {
					t.Fatal(err)
				}
				want, key := local, "local"
				if tc.replace {
					want, key = imported, "imported"
				}
				if saved.Translation.TargetLanguage != "ja" || *saved.Services.Find("openai") != *want.Services.Find("openai") || store.values[keys.OpenAIKey] != key {
					t.Fatalf("wrong service or credentials after restore: %+v", saved.Services.Find("openai"))
				}
				a.cfg = saved
			}
		})
	}
}

func TestRestoreRejectsInvalidCredentialsBeforeMutation(t *testing.T) {
	// A decryptable backup can still contain a key for an unknown service.
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.sotto-backup")
	next := config.Default()
	next.Translation.TargetLanguage = "ja"
	err := config.SaveBackup(path, next, config.BackupSelection{Sections: config.BackupAll, Credentials: true}, map[string]string{"unknown-service-key": "synthetic"}, "password", "test")
	if err != nil {
		t.Fatal(err)
	}
	file, err := config.OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	current := config.Default()
	a := &application{cfg: current, cfgPath: filepath.Join(dir, "settings.json"), keys: &unusedKeyring{t}}
	data, err := file.Decode("password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupAll}); err == nil {
		t.Fatal("accepted an unknown key")
	}
	if a.settings().Translation.TargetLanguage != current.Translation.TargetLanguage {
		t.Fatal("changed current preferences")
	}
	for _, name := range []string{a.cfgPath, filepath.Join(dir, previousSettingsBackup)} {
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected write to %s: %v", name, err)
		}
	}
}

func TestRestoreRequiresUsableRecoveryPoint(t *testing.T) {
	// A local prompt can load but fail restore validation. Never commit a rollback file we cannot read.
	dir := t.TempDir()
	previous := config.Default()
	previous.Services.Find("openai").Prompt = config.PromptSettings{Mode: config.Custom}
	store := &serviceTestKeyring{values: map[string]string{}}
	a := &application{cfg: previous, cfgPath: filepath.Join(dir, "settings.json"), keys: store}
	if err := config.Save(a.cfgPath, previous); err != nil {
		t.Fatal(err)
	}
	next := config.Default()
	next.Translation.TargetLanguage = "ja"
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(next, map[string]string{keys.OpenAIKey: "synthetic"}), config.BackupSelection{Sections: config.BackupAll}, nil); !errors.Is(err, config.ErrEmptyCustomPrompt) {
		t.Fatalf("expected unusable snapshot rejection, got %v", err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Translation.TargetLanguage != previous.Translation.TargetLanguage || store.values[keys.OpenAIKey] != "" {
		t.Fatalf("failed recovery snapshot changed settings or keys, err=%v", err)
	}
}

func TestRestoreLocalEndpointRespectsExecutionPolicy(t *testing.T) {
	// Keeping a complete local service preserves its own execution policy.
	for _, policy := range []struct{ enabled, manual, localManual bool }{
		{enabled: false},
		{enabled: true, manual: true},
		{enabled: true, localManual: true},
	} {
		local, imported := config.Default(), config.Default()
		before, next := local.Services.Find("openai"), imported.Services.Find("openai")
		before.BaseURL, before.Enabled = "https://relay.example/v1", true
		before.Manual = policy.localManual
		next.Enabled, next.Manual, next.HasAccount = policy.enabled, policy.manual, true
		store := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local"}}
		a := &application{cfg: local, cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: store, bubbles: bubble.NewManager(nil, bubble.Actions{})}
		if _, err := a.commitSettingsBackup(t.Context(), fullBackup(imported, nil), config.BackupSelection{Sections: config.BackupAll}, nil); err != nil {
			t.Fatal(err)
		}
		got := a.settings().Services.Find("openai")
		if *got != *before || store.values[keys.OpenAIKey] != "local" {
			t.Fatalf("restored endpoint or execution policy changed: %+v", got)
		}
	}
}

func TestRestoreCredentialScope(t *testing.T) {
	// A full undo snapshot reads local accounts, but only the selected
	// service groups may import credentials from an encrypted file.
	cfg := config.Default()
	service := config.NewOCRService(config.OCRBaidu)
	cfg.OCR.Services = []config.OCRService{service}
	key := keys.ForOCR(service)[0]
	store := &serviceTestKeyring{values: map[string]string{keys.DeeplKey: "same"}, failRead: key}
	a := &application{cfg: config.Default(), cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: store, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	data := config.BackupData{Sections: config.BackupAll, Settings: cfg, Credentials: map[string]string{keys.DeeplKey: "same", keys.OpenAIKey: "new", key: "ocr"}}
	choice := config.BackupSelection{Sections: config.BackupServices}
	if _, err := a.restoreSettingsBackup(t.Context(), data, choice); err != nil {
		t.Fatal(err)
	}
	if store.values[keys.OpenAIKey] != "new" || store.values[key] != "" || store.values[keys.DeeplKey] != "same" {
		t.Fatal("wrong credential write or false conflict")
	}
	choice.Sections = config.BackupPreferences
	data.Settings.Translation.TargetLanguage = "ja"
	data.Credentials[keys.OpenAIKey] = "unselected"
	if _, err := a.restoreSettingsBackup(t.Context(), data, choice); err != nil {
		t.Fatal(err)
	}
	if a.settings().Translation.TargetLanguage != "ja" || store.values[keys.OpenAIKey] != "new" || store.values[key] != "" {
		t.Fatal("restoring preferences changed service credentials")
	}
}

func TestRestoreReleasedV1Backups(t *testing.T) {
	// Keep these SaveBackup exports from the named release tags frozen. Generating
	// them with today's Settings would hide incompatible changes to the format.
	for _, tc := range []struct {
		file, password string
	}{
		{"v0.4.0.sotto-backup", ""},
		{"v0.4.2-encrypted.sotto-backup", "sample"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			f, err := config.OpenBackup(filepath.Join("..", "config", "testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			data, err := f.Decode(tc.password)
			if err != nil {
				t.Fatal(err)
			}
			a, store := ocrApp(t)
			a.cfg.Translation.TargetLanguage = "fr"
			a.cfg.History.RetentionDays = 0
			local := config.NewOCRService(config.OCRTencent)
			a.cfg.OCR = config.OCRSettings{Engine: local.ID, Services: []config.OCRService{local}}
			for _, name := range keys.ForOCR(local) {
				store.values[name] = "local"
			}
			a.shortcutBackend = testShortcutRegistry{held: make(map[string]bool)}
			if err := a.applyHotkeys(a.cfg.Hotkeys); err != nil {
				t.Fatal(err)
			}
			sel := data.DefaultRestore(f.Platform, runtime.GOOS)
			if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err != nil {
				t.Fatal(err)
			}
			got, err := config.Load(a.cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if got.Translation.TargetLanguage != "ja" || got.History.RetentionDays != 0 || !got.Services.IsEnabled("google") {
				t.Fatal("expected restored language and Google translation with local history retention")
			}
			if !sel.KeepHotkeys && got.Hotkeys.Panel != "" {
				t.Fatal("lost explicitly cleared panel shortcut")
			}
			if _, ok := got.OCR.Find(local.ID); !ok {
				t.Fatal("lost local OCR service")
			}
			if tc.password == "" {
				// v0.4.0 predates OCR and this export has no DeepL credentials.
				if got.OCR.Engine != local.ID || got.Services.IsEnabled("deepl") {
					t.Fatal("changed local OCR engine or enabled DeepL without credentials")
				}
				return
			}
			if !got.Services.IsEnabled("deepl") || store.values[keys.DeeplKey] != "fake-deepl" {
				t.Fatal("failed to restore DeepL account")
			}
			baidu, ok := got.OCR.Find(got.OCR.Engine)
			if !ok || baidu.Provider != config.OCRBaidu ||
				store.values[baidu.CredentialName(config.OCRAccess)] != "fake-access" ||
				store.values[baidu.CredentialName(config.OCRSecret)] != "fake-secret" {
				t.Fatal("failed to restore active Baidu OCR account")
			}
		})
	}
}

func sparseBackup(t *testing.T, raw string) config.BackupData {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sparse.sotto-backup")
	file := `{"format":"sotto-settings","version":2,"platform":"windows","settings":` + raw + `}`
	if err := os.WriteFile(path, []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := config.OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := f.Decode("")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRestoreOmittedFields(t *testing.T) {
	// Neither a missing nor an empty list should remove local services.
	dir := t.TempDir()
	local := config.Default()
	local.Translation.Input = config.InputSettings{FlattenNewlines: true, StripMarkdown: true}
	local.Translation.TargetLanguage = "ja"
	local.OCR.Services = []config.OCRService{config.NewOCRService(config.OCRBaidu)}
	a := &application{cfg: local, cfgPath: filepath.Join(dir, "settings.json"), keys: &serviceTestKeyring{values: map[string]string{}}, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	data := sparseBackup(t, `{"schemaVersion":2,"ocr":{"engine":"vision"},"translation":{"input":{"stripMarkdown":false}}}`)
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: data.Sections}); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(a.cfgPath)
	if err != nil || !slices.Equal(got.OCR.Services, local.OCR.Services) || got.Translation.Input.StripMarkdown || !got.Translation.Input.FlattenNewlines || got.Translation.TargetLanguage != "ja" {
		t.Fatalf("restore changed omitted settings: %v", err)
	}
	// A list-only restore used to keep an unusable engine selected.
	service := local.OCR.Services[0]
	raw, err := json.Marshal(service)
	if err != nil {
		t.Fatal(err)
	}
	data = sparseBackup(t, `{"schemaVersion":2,"ocr":{"services":[`+string(raw)+`]}}`)
	for _, complete := range []bool{false, true} {
		app, store := ocrApp(t)
		app.cfg.OCR = config.OCRSettings{Engine: service.ID, Services: local.OCR.Services}
		want := config.Default().OCR.Engine
		if complete {
			want = service.ID
			for _, name := range keys.ForOCR(service) {
				store.values[name] = "saved"
			}
		}
		if _, err := app.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupOCR}); err != nil {
			t.Fatal(err)
		}
		if got := app.settings().OCR; got.Engine != want || !slices.Equal(got.Services, local.OCR.Services) {
			t.Fatalf("complete=%v, restored %+v", complete, got)
		}
	}
	data = sparseBackup(t, `{"schemaVersion":2,"ocr":{"services":[]}}`)
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: data.Sections}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.settings().OCR.Services, local.OCR.Services) {
		t.Fatal("empty list removed local services")
	}
}

func TestRestoreIncompleteCredentials(t *testing.T) {
	// A partial account must not erase its local partner field, even if
	// replacement was approved for another account in the same backup.
	a, store := ocrApp(t)
	cloud := config.NewOCRService(config.OCRBaidu)
	ocr := keys.ForOCR(cloud)
	a.cfg.OCR.Services = []config.OCRService{cloud}
	a.cfg.Services.Find("baidu").Enabled = true
	store.values = map[string]string{keys.BaiduAppID: "id", keys.BaiduKey: "secret", ocr[0]: "ocr-secret", ocr[1]: "ocr-id"}
	next := a.cfg.Clone()
	next.OCR.Engine = cloud.ID
	data := fullBackup(next, map[string]string{keys.BaiduKey: "different", ocr[1]: "new-id", keys.DeeplKey: "complete"})
	sel := config.BackupSelection{Sections: config.BackupKeyGroups}
	if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err != nil {
		t.Fatal(err)
	}
	if store.values[keys.BaiduKey] != "secret" || store.values[ocr[1]] != "ocr-id" || store.values[keys.DeeplKey] != "complete" {
		t.Fatal("partial account replaced complete local credentials")
	}
	if !a.settings().Services.IsEnabled("baidu") || a.settings().OCR.Engine != cloud.ID {
		t.Fatal("incomplete credentials deactivated working accounts")
	}
}

func TestBackupConflictNames(t *testing.T) {
	// Paths, user info and queries can all carry secrets. Even an address-only
	// conflict must identify the account without including any URL component.
	local := config.Default()
	relay := config.NewOpenAICompatibleService("openai-work")
	relay.Name, relay.BaseURL = "工作", "https://user:secret@relay.example/secret?key=secret"
	local.Services = append(local.Services, relay)
	vision := config.NewOCRService(config.OCROpenAI)
	vision.Name, vision.BaseURL = "自定义视觉模型", "https://vision.example/secret"
	local.OCR.Services = []config.OCRService{vision}
	incoming := local.Clone()
	incoming.Services.Find(relay.ID).BaseURL = "https://backup.example/secret"
	incoming.OCR.Services[0].BaseURL = "https://new.example/secret"
	other := relay
	other.ID = "openai-another"
	local.Services = append(local.Services, other)
	incoming.Services = append(incoming.Services, other)
	detail := backupConflictPrompt(local, incoming, []string{"deepl", "deeplx", relay.ID, other.ID, vision.ID})
	for _, name := range []string{"DeepL", "DeepLX", "工作（2）", "文字识别 · 自定义视觉模型"} {
		if !strings.Contains(detail, name) {
			t.Fatalf("missing account %q in %q", name, detail)
		}
	}
	if strings.Contains(detail, "example") || strings.Contains(detail, "secret") || strings.Contains(detail, "user:") {
		t.Fatalf("sensitive address in prompt: %q", detail)
	}
}

func TestRestoreOptionalTokenWithChangedEndpoint(t *testing.T) {
	// Even a query-only address change must not inherit a local optional token.
	for _, tc := range []struct {
		token   string
		replace bool
	}{{"local", false}, {"", false}, {"", true}} {
		replace := tc.replace
		a, store := ocrApp(t)
		old := a.cfg.Services.Find("deeplx")
		old.Enabled, old.HasAccount, old.BaseURL = true, true, "https://relay.example/translate?route=local"
		store.values[keys.DeeplxToken] = "local"
		incoming := a.cfg.Clone()
		incoming.Services.Find(old.ID).BaseURL = "https://relay.example/translate?route=backup"
		sel := config.BackupSelection{Sections: config.BackupServices}
		data := fullBackup(incoming, nil)
		if tc.token != "" {
			data.Credentials = map[string]string{keys.DeeplxToken: tc.token}
		}
		_, err := a.commitSettingsBackup(t.Context(), data, sel, nil)
		var conflicts serviceConflicts
		if !errors.As(err, &conflicts) || !slices.Equal(conflicts.ids, []string{old.ID}) || len(store.writes) != 0 {
			t.Fatalf("expected conflict before writes: %v", err)
		}
		conflicts.replace = replace
		if _, err := a.commitSettingsBackup(t.Context(), data, sel, &conflicts); err != nil {
			t.Fatal(err)
		}
		want, key := *old, "local"
		if replace {
			want, key = *incoming.Services.Find(old.ID), ""
		}
		if *a.cfg.Services.Find(old.ID) != want || store.values[keys.DeeplxToken] != key {
			t.Fatal("address and optional token were split")
		}
		if replace {
			snapshot, err := a.previousBackup(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.undoSettingsBackup(t.Context(), snapshot); err != nil {
				t.Fatal(err)
			}
			if *a.cfg.Services.Find(old.ID) != *old || store.values[keys.DeeplxToken] != "local" {
				t.Fatal("undo did not restore the whole account")
			}
		}
	}
}

func TestBackupReplaceUnusedTemplate(t *testing.T) {
	// Fresh installs export the built-in template even when OpenAI was never set up.
	a, store := ocrApp(t)
	old := a.cfg.Services.Find("openai")
	old.BaseURL, old.Enabled = "https://work.example/v1", true
	store.values[keys.OpenAIKey] = "local"
	sel := config.BackupSelection{Sections: config.BackupServices}
	if _, err := a.restoreSettingsBackup(t.Context(), fullBackup(config.Default(), nil), sel); err != nil {
		t.Fatal(err)
	}
	if got := a.settings().Services.Find("openai"); !got.Enabled || got.BaseURL != old.BaseURL || store.values[keys.OpenAIKey] != "local" {
		t.Fatal("unused template activated or redirected a local key")
	}
}

func TestBackupSameCredentialAfterReinstall(t *testing.T) {
	// Reinstalling can remove the settings but leave identical keyring entries.
	a, store := ocrApp(t)
	cfg := config.Default()
	s := config.NewOpenAICompatibleService(config.NewOpenAICompatibleID())
	s.BaseURL, s.Model, s.Enabled = "https://custom.example/v1", "model", true
	cfg.Services = append(cfg.Services, s)
	v := config.NewOCRService(config.OCROpenAI)
	v.Model = "vision"
	cfg.OCR = config.OCRSettings{Engine: v.ID, Services: []config.OCRService{v}}
	incoming := map[string]string{keys.OpenAIKeyFor(s.ID): "same", keys.ForOCR(v)[0]: "same-vision"}
	for name, value := range incoming {
		store.values[name] = value
	}
	sel := config.BackupSelection{Sections: config.BackupKeyGroups}
	if msg, err := a.restoreSettingsBackup(t.Context(), fullBackup(cfg, incoming), sel); err != nil || msg == "" {
		t.Fatalf("unexpected conflict: %v", err)
	}
	if !a.settings().Services.IsEnabled(s.ID) || a.settings().OCR.Engine != v.ID || len(store.writes) != 1 || store.values[undoKeyName] == "" {
		t.Fatal("identical account required a repair or credential write")
	}
}

func TestBackupCredentialFeedback(t *testing.T) {
	// One saved field previously made an entire feature look fully backed up.
	a, store := ocrApp(t)
	cfg := config.Default()
	cfg.Services.Find("baidu").Enabled, cfg.Services.Find("deepl").HasAccount = true, true
	cfg.Services.Find("azure").Enabled = true
	vision := config.NewOCRService(config.OCROpenAI)
	vision.BaseURL, vision.Model = "http://localhost:9800/v1", "vision"
	cfg.OCR.Services = []config.OCRService{vision, config.NewOCRService(config.OCRBaidu)}
	credentials := map[string]string{keys.BaiduAppID: "id", keys.AzureKey: "global"}
	if n := countIncompleteAccounts(cfg, config.BackupKeyGroups, credentials); n != 3 {
		t.Fatalf("got %d incomplete services", n)
	}
	store.failRead = keys.DeeplKey
	data := fullBackup(cfg, nil)
	_, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupServices})
	if err == nil || !strings.Contains(err.Error(), "凭证") {
		t.Fatalf("missing affected account: %v", err)
	}
	store.failRead = ""
	data.Settings.Appearance.Theme = config.ThemeDark
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupPreferences}); err != nil || a.settings().Appearance.Theme != config.ThemeDark {
		t.Fatalf("unselected credentials blocked restore: %v", err)
	}
}

func TestBackupEncryptionChoice(t *testing.T) {
	// An empty keyring must not silently turn an encrypted export into plaintext.
	a, store := ocrApp(t)
	path := filepath.Join(t.TempDir(), "settings.sotto-backup")
	selection := config.BackupSelection{Sections: config.BackupServices}
	if _, err := a.saveSettingsBackup(t.Context(), path, selection, ""); err != nil {
		t.Fatal(err)
	}
	selection.Credentials = true
	clear(store.values)
	if _, err := a.saveSettingsBackup(t.Context(), path, selection, "password"); err != nil {
		t.Fatal(err)
	}
	file, err := config.OpenBackup(path)
	if err != nil || !file.Encrypted() {
		t.Fatalf("unexpected plaintext: %v", err)
	}
	data, err := file.Decode("password")
	if err != nil || len(data.Credentials) != 0 {
		t.Fatalf("expected settings only: %v", err)
	}
	store.values[keys.DeeplKey] = "fixture"
	if _, err := a.saveSettingsBackup(t.Context(), path, selection, "password"); err != nil {
		t.Fatal(err)
	}
	file, err = config.OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err = file.Decode("password")
	if err != nil || data.Credentials[keys.DeeplKey] != "fixture" || len(store.writes) != 0 {
		t.Fatalf("export must read credentials without writing to the keyring: %v", err)
	}
}

// A portable import must merge by ID even when two accounts share a name and URL.
// Repeating it after restart must leave the first undo point intact.
func TestBackupMergeAndUndoAfterRestart(t *testing.T) {
	a, store := ocrApp(t)
	a.cfg.Selection.Actions[0], a.cfg.Selection.Actions[3] = a.cfg.Selection.Actions[3], a.cfg.Selection.Actions[0]
	a.cfg.Selection.Actions[0].Enabled = true
	previousActions := slices.Clone(a.cfg.Selection.Actions)
	local := config.NewOpenAICompatibleService("openai-local")
	local.BaseURL, local.Model, local.Name = "https://relay.example/v1", "model", "Work"
	a.cfg.Services = append(a.cfg.Services, local)
	other := local
	other.ID = "openai-import"
	vision := config.NewOCRService(config.OCROpenAI)
	vision.Model = "vision"
	cloud := config.NewOCRService(config.OCRBaidu)
	a.cfg.OCR.Services = []config.OCRService{cloud}
	store.values[keys.OpenAIKeyFor(local.ID)] = "local-secret"
	incoming := config.Default()
	incoming.Services = append(incoming.Services, other)
	incoming.OCR = config.OCRSettings{Engine: vision.ID, Services: []config.OCRService{vision}}
	incoming.Translation.TargetLanguage = "ja"
	values := map[string]string{keys.OpenAIKeyFor(other.ID): "new-secret", keys.ForOCR(vision)[0]: "new-vision"}
	data := fullBackup(incoming, values)
	sel := config.BackupSelection{Sections: config.BackupAll}
	for range 2 {
		if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err != nil {
			t.Fatal(err)
		}
		saved, err := config.Load(a.cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(saved.Services.OpenAICompatibleIDs(), []string{other.ID, local.ID}) || !slices.Equal(saved.OCR.Services, []config.OCRService{vision, cloud}) || saved.OCR.Engine != vision.ID || saved.Translation.TargetLanguage != "ja" {
			t.Fatal("merge lost a service, changed IDs or chose the wrong engine")
		}
		if !slices.Equal(saved.Selection.Actions, incoming.Selection.Actions) {
			t.Fatal("restore skipped toolbar actions")
		}
		a.cfg = saved
	}
	path := filepath.Join(filepath.Dir(a.cfgPath), previousSettingsBackup)
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "local-secret") || strings.Contains(string(raw), "relay.example") {
		t.Fatal("local snapshot exposed service data", err)
	}
	if _, err := config.OpenBackup(path); err == nil {
		t.Fatal("opened local undo as portable backup")
	}
	snapshot, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), snapshot); err != nil {
		t.Fatal(err)
	}
	got := a.settings()
	if !slices.Equal(got.Services.OpenAICompatibleIDs(), []string{local.ID}) || !slices.Equal(got.OCR.Services, []config.OCRService{cloud}) || got.Translation.TargetLanguage == "ja" || store.values[keys.OpenAIKeyFor(local.ID)] != "local-secret" {
		t.Fatal("undo did not restore local state")
	}
	if !slices.Equal(got.Selection.Actions, previousActions) {
		t.Fatal("undo lost toolbar actions")
	}
	for name := range values {
		if store.values[name] != "" {
			t.Fatal("undo left an imported key")
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("undo was not consumed")
	}
}

// #156: the old key may outlive its service. Never attach it to an incoming
// address, and keep the original ID available for a later repair.
func TestRestoreDetachedCredentials(t *testing.T) {
	a, store := ocrApp(t)
	cfg := config.Default()
	s := config.NewOpenAICompatibleService("openai-original")
	s.BaseURL, s.Model, s.Enabled = "https://other.example/v1", "model", true
	cfg.Services = append(cfg.Services, s)
	vision := config.NewOCRService(config.OCROpenAI)
	vision.Model = "vision"
	cfg.OCR = config.OCRSettings{Engine: vision.ID, Services: []config.OCRService{vision}}
	names := []string{keys.OpenAIKeyFor(s.ID), keys.ForOCR(vision)[0]}
	for _, name := range names {
		store.values[name] = "old"
	}
	data := fullBackup(cfg, nil)
	sel := config.BackupSelection{Sections: config.BackupKeyGroups}
	store.fail = names[1]
	if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err == nil || a.cfg.Services.Find(s.ID) != nil || store.values[names[0]] != "old" {
		t.Fatal("failed cleanup changed local state")
	}
	store.fail = ""
	for range 2 {
		if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err != nil {
			t.Fatal(err)
		}
		got := a.cfg.Services.Find(s.ID)
		if got == nil || got.Enabled || !got.HasAccount || len(a.cfg.OCR.Services) != 1 || a.cfg.OCR.Services[0].ID != vision.ID || a.cfg.OCR.Engine == vision.ID {
			t.Fatal("unconfigured service lost or enabled")
		}
		for _, name := range names {
			if store.values[name] != "" {
				t.Fatal("inherited detached credential")
			}
		}
	}
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Services.Find(s.ID) != nil || len(a.cfg.OCR.Services) != 0 || store.values[names[0]] != "old" || store.values[names[1]] != "old" {
		t.Fatal("undo did not restore detached keys")
	}
}

func TestRestoreWholeAccount(t *testing.T) {
	// Prefer the complete side. Equal completeness requires an explicit
	// choice even when the difference is only a model or an optional field.
	for _, tc := range []struct {
		local, backup string
		conflict      bool
		replace       bool
	}{
		{"", "new", false, true}, {"old", "", false, false}, {"", "", true, false}, {"", "", true, true}, {"old", "new", true, false}, {"old", "new", true, true}, {"same", "same", true, true},
	} {
		a, store := ocrApp(t)
		svc := config.NewOpenAICompatibleService("openai-account")
		svc.BaseURL, svc.Model, svc.HasAccount = "https://relay.example/v1", "local", true
		a.cfg.Services = append(a.cfg.Services, svc)
		key := keys.OpenAIKeyFor(svc.ID)
		store.values[key] = tc.local
		incoming := a.cfg.Clone()
		incoming.Services.Find(svc.ID).Model = "imported"
		data := fullBackup(incoming, map[string]string{key: tc.backup})
		selection := config.BackupSelection{Sections: config.BackupServices}
		_, err := a.commitSettingsBackup(t.Context(), data, selection, nil)
		if tc.conflict {
			var conflicts serviceConflicts
			if !errors.As(err, &conflicts) || !slices.Equal(conflicts.ids, []string{svc.ID}) || len(store.writes) > 0 {
				t.Fatalf("missing conflict for %+v: %v", tc, err)
			}
			conflicts.replace = tc.replace
			_, err = a.commitSettingsBackup(t.Context(), data, selection, &conflicts)
		}
		model, secret := "local", tc.local
		if tc.replace {
			model, secret = "imported", tc.backup
		}
		if err != nil || a.cfg.Services.Find(svc.ID).Model != model || store.values[key] != secret {
			t.Fatalf("split account for %+v: %v", tc, err)
		}
	}
}

func TestBackupCredentialOnlyUndo(t *testing.T) {
	// A key-only change must be undoable. A missing device key must never
	// cause a new key to be generated while attempting to decrypt the file.
	a, store := ocrApp(t)
	a.cfg.Services.Find("deepl").HasAccount = true
	store.values[keys.DeeplKey] = "original"
	data := fullBackup(a.cfg.Clone(), map[string]string{keys.DeeplKey: "replacement"})

	store.fail = undoKeyName
	if _, err := restoreWithChoice(t, a, data, config.BackupServices, true); err == nil || store.values[keys.DeeplKey] != "original" {
		t.Fatal("overwrote without a protected backup")
	}
	store.fail = ""
	if _, err := restoreWithChoice(t, a, data, config.BackupServices, true); err != nil {
		t.Fatal(err)
	}
	f, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	key := store.values[undoKeyName]
	delete(store.values, undoKeyName)
	if file, err := a.previousBackup(t.Context()); err == nil || file != nil {
		t.Fatal("offered an unreadable snapshot after losing the key")
	}
	store.values[undoKeyName] = strings.Repeat("A", 43) + "="
	if file, err := a.previousBackup(t.Context()); err == nil || file != nil {
		t.Fatal("offered an unauthenticated snapshot with a different key")
	}
	delete(store.values, undoKeyName)
	if _, err := a.undoSettingsBackup(t.Context(), f); err == nil || store.values[undoKeyName] != "" || store.values[keys.DeeplKey] != "replacement" {
		t.Fatal("lost key changed state")
	}
	store.values[undoKeyName] = key
	if _, err := a.undoSettingsBackup(t.Context(), f); err != nil || store.values[keys.DeeplKey] != "original" {
		t.Fatal("failed credential-only undo", err)
	}
}

func TestBackupCorruptUndoKeyIsReplaced(t *testing.T) {
	// A malformed device key used to block every restore permanently; only
	// creating a new snapshot may replace it.
	a, store := ocrApp(t)
	a.cfg.Services.Find("deepl").HasAccount = true
	store.values[keys.DeeplKey] = "original"
	data := fullBackup(a.cfg.Clone(), map[string]string{keys.DeeplKey: "replacement"})
	if _, err := restoreWithChoice(t, a, data, config.BackupServices, true); err != nil {
		t.Fatal(err)
	}
	store.values[undoKeyName] = "not-a-valid-key"
	if file, err := a.previousBackup(t.Context()); err == nil || file != nil {
		t.Fatal("offered a snapshot with a corrupt device key")
	}
	if _, err := a.undoKey(false); err == nil || store.values[undoKeyName] != "not-a-valid-key" {
		t.Fatal("reading a snapshot replaced the corrupt key")
	}
	second := fullBackup(a.cfg.Clone(), map[string]string{keys.DeeplKey: "second"})
	if _, err := restoreWithChoice(t, a, second, config.BackupServices, true); err != nil {
		t.Fatalf("restore stayed blocked by the corrupt key: %v", err)
	}
	key, err := base64.StdEncoding.DecodeString(store.values[undoKeyName])
	if err != nil || len(key) != 32 || store.values[keys.DeeplKey] != "second" {
		t.Fatalf("corrupt key was not replaced: %q", store.values[undoKeyName])
	}
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil || store.values[keys.DeeplKey] != "replacement" {
		t.Fatalf("undo with the replaced key failed: %v", err)
	}
}

func TestRestoreOverwritesLegacyAutomaticBackup(t *testing.T) {
	// Upgrading left the old settings-only snapshot in place. Reusing its name
	// lets the next restore replace it instead of keeping an unreadable file.
	a, _ := ocrApp(t)
	path := filepath.Join(filepath.Dir(a.cfgPath), "settings-before-restore.sotto-backup")
	legacy := config.Default()
	legacy.Translation.TargetLanguage = "fr"
	settings, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"format":"sotto-settings","version":1,"platform":"` + runtime.GOOS + `","settings":` + string(settings) + `}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if file, err := a.previousBackup(t.Context()); err == nil || file != nil {
		t.Fatal("offered a legacy settings-only snapshot as an encrypted undo")
	}
	before := a.cfg.Translation.TargetLanguage
	next := a.cfg.Clone()
	next.Translation.TargetLanguage = "ja"
	if _, err := restoreWithChoice(t, a, fullBackup(next, nil), config.BackupPreferences, false); err != nil {
		t.Fatal(err)
	}
	file, err := config.OpenUndo(path)
	if err != nil {
		t.Fatalf("legacy snapshot was not replaced: %v", err)
	}
	if _, err := config.OpenBackup(path); err == nil {
		t.Fatal("automatic snapshot opened as a portable backup")
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil || a.settings().Translation.TargetLanguage != before {
		t.Fatalf("snapshot did not restore the pre-import state: %v", err)
	}
}

func TestBackupUndoFailsClosed(t *testing.T) {
	// A stale confirmation or a failed second key write must leave the entire
	// imported account and its undo point intact for a later retry.
	a, store := ocrApp(t)
	store.values[keys.AzureKey] = "old"
	store.values[keys.AzureRegion] = "before"
	current := a.settings().Clone()
	current.Services.Find("azure").HasAccount = true
	data := fullBackup(current, map[string]string{keys.AzureKey: "new", keys.AzureRegion: "after"})

	if _, err := restoreWithChoice(t, a, data, config.BackupServices, true); err != nil {
		t.Fatal(err)
	}
	preview, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stale := *preview
	stale.Ciphertext = slices.Clone(preview.Ciphertext)
	stale.Ciphertext[0] ^= 1
	if _, err := a.undoSettingsBackup(t.Context(), &stale); err == nil {
		t.Fatal("ignored a changed preview")
	}
	store.fail = keys.AzureRegion
	if _, err := a.undoSettingsBackup(t.Context(), preview); err == nil || store.values[keys.AzureKey] != "new" || store.values[keys.AzureRegion] != "after" {
		t.Fatal("failed undo split an account")
	}
	store.fail = ""
	if _, err := a.undoSettingsBackup(t.Context(), preview); err != nil || store.values[keys.AzureKey] != "old" || store.values[keys.AzureRegion] != "before" {
		t.Fatal("could not retry undo", err)
	}
}

func TestRestoreRejectsStaleConflictDecision(t *testing.T) {
	// A provider can rotate its key while the confirmation dialog is open.
	a, store := ocrApp(t)
	store.values[keys.DeeplKey] = "before"
	data := fullBackup(a.cfg.Clone(), map[string]string{keys.DeeplKey: "incoming"})
	selection := config.BackupSelection{Sections: config.BackupServices}
	_, err := a.commitSettingsBackup(t.Context(), data, selection, nil)
	var conflicts serviceConflicts
	if !errors.As(err, &conflicts) {
		t.Fatal("expected conflict", err)
	}
	conflicts.replace = true
	store.values[keys.DeeplKey] = "changed"
	if _, err := a.commitSettingsBackup(t.Context(), data, selection, &conflicts); err == nil || store.values[keys.DeeplKey] != "changed" || len(store.writes) != 0 {
		t.Fatal("a stale decision replaced a newly saved credential")
	}
}

// Defaults appended when loading old settings used to disable and reorder
// local built-ins that the file never contained.
func TestRestoreOnlyDeclaredServices(t *testing.T) {
	for _, version := range []string{"1", "2"} {
		t.Run("v"+version, func(t *testing.T) {
			a, _ := ocrApp(t)
			a.cfg.Services = a.cfg.Services.WithEnabled("youdaoweb").Reorder("youdaoweb", "index-translate")
			before := a.cfg.Services.Clone()
			for _, list := range []string{"[]", `[{"id":"google","provider":"google","enabled":true}]`} {
				path := filepath.Join(t.TempDir(), "sparse.sotto-backup")
				raw := `{"format":"sotto-settings","version":` + version + `,"platform":"windows","settings":{"schemaVersion":2,"services":` + list + `}}`
				if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				f, err := config.OpenBackup(path)
				if err != nil {
					t.Fatal(err)
				}
				data, err := f.Decode("")
				if err != nil {
					t.Fatal(err)
				}
				msg, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupServices})
				if err != nil {
					t.Fatal(err)
				}
				want := before.Clone()
				wantMsg := "本机设置未变"
				if list != "[]" {
					want = want.Reorder("google")
					want.Find("google").Enabled = true
					wantMsg = "已恢复设置"
				}
				if !slices.Equal(a.settings().Services, want) {
					t.Fatalf("importing %s changed unrelated services", list)
				}
				// Local-only services should not appear in the change summary.
				if msg != wantMsg {
					t.Fatalf("importing %s reported %q, want %q", list, msg, wantMsg)
				}
			}
		})
	}
}

type rollbackFailureStore struct{ *serviceTestKeyring }

func (s rollbackFailureStore) Set(name, value string) error {
	if name == keys.AzureKey && value == "old" {
		return keys.ErrUnavailable
	}
	return s.serviceTestKeyring.Set(name, value)
}

func TestRestoreRetainsUndoOnRollbackFailure(t *testing.T) {
	// If both the second write and the rollback fail, the new encrypted
	// snapshot holds the only remaining copy of the first credential.
	a, store := ocrApp(t)
	a.keys = rollbackFailureStore{store}
	store.values[keys.AzureKey] = "old"
	store.values[keys.AzureRegion] = "original"
	store.fail = keys.AzureRegion
	data := fullBackup(a.cfg.Clone(), map[string]string{keys.AzureKey: "new", keys.AzureRegion: "replacement"})
	if _, err := restoreWithChoice(t, a, data, config.BackupServices, true); err == nil || store.values[keys.AzureKey] != "new" {
		t.Fatal("expected a partial credential rollback", err)
	}
	a.keys = store
	store.fail = ""
	f, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), f); err != nil || store.values[keys.AzureKey] != "old" || store.values[keys.AzureRegion] != "original" {
		t.Fatal("lost the pre-restore credentials", err)
	}
}

func TestRestoreSnapshotRemovesLaterCredentials(t *testing.T) {
	// Services added after a preferences import were removed without their keys.
	a, store := ocrApp(t)
	before := a.cfg.Clone()
	next := before.Clone()
	next.Translation.TargetLanguage = "ja"
	store.values[keys.DeeplKey] = "original"
	if _, err := restoreWithChoice(t, a, fullBackup(next, nil), config.BackupPreferences, false); err != nil {
		t.Fatal(err)
	}
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	service := config.NewOpenAICompatibleService(config.NewOpenAICompatibleID())
	ocr := config.NewOCRService(config.OCRBaidu)
	a.cfg.Services = append(a.cfg.Services, service)
	a.cfg.OCR.Services = append(a.cfg.OCR.Services, ocr)
	added := append(keys.ForOCR(ocr), keys.OpenAIKeyFor(service.ID))
	for _, name := range added {
		store.values[name] = "later"
	}
	store.values[keys.DeeplKey] = "updated"
	store.values["unrelated"] = "keep"
	store.fail = keys.OpenAIKeyFor(service.ID)
	if _, err := a.undoSettingsBackup(t.Context(), file); err == nil || a.cfg.Services.Find(service.ID) == nil || store.values[keys.DeeplKey] != "updated" {
		t.Fatal("failed cleanup did not roll back")
	}
	for _, name := range added {
		if store.values[name] != "later" {
			t.Fatal("failed cleanup lost a credential")
		}
	}
	store.fail = ""
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Services.Find(service.ID) != nil || len(a.cfg.OCR.Services) != 0 || a.cfg.Translation.TargetLanguage != before.Translation.TargetLanguage || store.values[keys.DeeplKey] != "original" || store.values["unrelated"] != "keep" {
		t.Fatal("snapshot did not restore the original settings and credentials")
	}
	for _, name := range added {
		if store.values[name] != "" {
			t.Fatal("removed service left a credential")
		}
	}
}

func TestRestoreTemplateWithoutDestination(t *testing.T) {
	// A token left in the vault after reinstall must not turn an empty template
	// into a saved account that fails the next automatic backup.
	a, store := ocrApp(t)
	sel := config.BackupSelection{Sections: config.BackupServices}
	data := fullBackup(config.Default(), map[string]string{keys.DeeplxToken: "detached"})
	if _, err := a.restoreSettingsBackup(t.Context(), data, sel); err != nil {
		t.Fatal(err)
	}
	if !a.cfg.Services.Find("deeplx").Unconfigured() || store.values[keys.DeeplxToken] != "" {
		t.Fatal("restored a credential without a destination")
	}
	if err := config.SaveBackup(filepath.Join(t.TempDir(), "again.sotto-backup"), a.cfg, sel, nil, "", "test"); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRepairsIncompleteLocalAccountsAndCanUndo(t *testing.T) {
	// A local draft used to fail the portable export checks while creating
	// the undo point, blocking even a backup that would repair that draft.
	a, store := ocrApp(t)
	relay := config.NewOpenAICompatibleService("openai-work")
	vision := config.NewOCRService(config.OCROpenAI)
	a.cfg.Services = append(a.cfg.Services, relay)
	a.cfg.OCR.Services = []config.OCRService{vision}
	a.cfg = config.Normalize(a.cfg)
	key := keys.OpenAIKeyFor(relay.ID)
	store.values[key] = "old"
	fixed := a.cfg.Clone()
	fixed.Services.Find(relay.ID).BaseURL = "https://work.example/v1"
	fixed.OCR.Services[0].Model = "vision"
	visionKey := vision.CredentialName(config.OCRSecret)
	data := fullBackup(fixed, map[string]string{key: "new", visionKey: "vision-key"})
	if _, err := a.restoreSettingsBackup(t.Context(), data, config.BackupSelection{Sections: config.BackupKeyGroups}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Services.Find(relay.ID).ValidateEndpoint() != nil || a.cfg.OCR.Services[0].Validate() != nil || store.values[key] != "new" || store.values[visionKey] != "vision-key" {
		t.Fatal("restore did not repair both connections")
	}
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Services.Find(relay.ID).BaseURL != "" || saved.OCR.Services[0] != vision || store.values[key] != "old" || store.values[visionKey] != "" {
		t.Fatal("undo lost local drafts or credentials", err)
	}
}

func TestUnknownServicesAreNotCredentialRepairTasks(t *testing.T) {
	// A newer provider cannot be repaired by entering a key in this build.
	a, _ := ocrApp(t)
	cfg := config.Default()
	cfg.Services = append(cfg.Services, config.Service{ID: "future", Provider: "future"})
	cfg.OCR.Services = []config.OCRService{config.NewOCRService("future")}
	cfg.Speech.Services = []config.SpeechService{config.NewProviderSpeech("future")}
	msg, err := a.restoreSettingsBackup(t.Context(), fullBackup(cfg, nil), config.BackupSelection{Sections: config.BackupKeyGroups})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg, "future") || countIncompleteAccounts(a.cfg, config.BackupKeyGroups, nil) != 0 {
		t.Errorf("requested credentials for an unsupported provider: %s", msg)
	}
	if s := a.cfg.Services.Find("future"); s == nil || s.HasAccount || s.Enabled || len(a.cfg.OCR.Services) != 1 || len(a.cfg.Speech.Services) != 1 {
		t.Fatal("unknown service identities were changed")
	}
}

func TestRestoreSpeechListOnly(t *testing.T) {
	// Updating an active account through a list-only restore must not
	// authorize a new destination, even if the new service is keyless.
	a, k := ocrApp(t)
	s := config.NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://voice.example/v1", "model", "old"
	a.cfg.Speech.Engine = s.ID
	a.cfg.Speech.Services = []config.SpeechService{s}
	k.values[s.KeyName()] = "local"
	list := func(s config.SpeechService) config.BackupData {
		t.Helper()
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return sparseBackup(t, `{"schemaVersion":2,"speech":{"services":[`+string(raw)+`]}}`)
	}
	if _, err := restoreWithChoice(t, a, list(s), config.BackupSpeech, true); err != nil || a.cfg.Speech.Engine != s.ID || k.values[s.KeyName()] != "local" {
		t.Fatal("lost complete local account", err)
	}
	s.BaseURL = "http://127.0.0.1:8000/v1"
	if _, err := restoreWithChoice(t, a, list(s), config.BackupSpeech, true); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Speech.Engine != config.SystemSpeech || !a.cfg.Speech.Services[0].Equal(s) || k.values[s.KeyName()] != "" {
		t.Fatal("list change transferred playback or credentials")
	}
}
