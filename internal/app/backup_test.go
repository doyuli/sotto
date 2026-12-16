package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/keys"
	"sotto/internal/ui/bubble"
)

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
		for _, credentials := range []bool{false, true} {
			prompt := restoreBackupPrompt(tc.source, tc.target, credentials)
			if prompt.CheckboxChecked != tc.keep {
				t.Errorf("%q to %s, credentials=%t: keep shortcuts = %t", tc.source, tc.target, credentials, prompt.CheckboxChecked)
			}
		}
	}
}

func TestRestoreBackupRequiresCredentialConfirmation(t *testing.T) {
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

			_, err := a.commitSettingsBackup(t.Context(), next, incoming, backupChoices{})
			var conflict backupCredentialConflicts
			if !errors.As(err, &conflict) || !slices.Equal(conflict, []string{"openai"}) {
				t.Fatalf("expected an OpenAI conflict, got %v", err)
			}
			if len(keyring.writes) != 0 || a.settings().Translation.TargetLanguage != current.Translation.TargetLanguage {
				t.Fatal("restore mutated live settings or keys before confirmation")
			}
			if _, err := os.Stat(a.cfgPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("restore persisted settings before confirmation: %v", err)
			}

			if _, err := a.commitSettingsBackup(t.Context(), next, incoming, backupChoices{replace: map[string]bool{"openai": replace}}); err != nil {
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
			original, credentials, err := backup.Decode("")
			if err != nil || original.Translation.TargetLanguage != current.Translation.TargetLanguage || len(credentials) != 0 {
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
	if err := config.SaveBackup(recoveryPath, last, nil, "", "test"); err != nil {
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
	choices := backupChoices{replace: map[string]bool{"openai": true}}
	incoming := map[string]string{keys.OpenAIKey: "backup-openai", keys.DeeplKey: "backup-deepl"}
	if _, err := a.commitSettingsBackup(t.Context(), next, incoming, choices); err == nil {
		t.Fatal("restore accepted an unwritable settings path")
	}
	recovery, err := config.OpenBackup(recoveryPath)
	if err != nil {
		t.Fatal(err)
	}
	settings, _, err := recovery.Decode("")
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
		keys: &serviceTestKeyring{}, bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	next := config.Default()
	next.Services.Find("openai").BaseURL = "https://new.example/v1"
	next.Services.Find("openai").Enabled = true
	if _, err := a.commitSettingsBackup(t.Context(), next, nil, backupChoices{}); err != nil {
		t.Fatal(err)
	}
	got := a.settings()
	if got.Services.Find("openai").BaseURL != next.Services.Find("openai").BaseURL || got.Services.IsEnabled("openai") {
		t.Fatal("restored endpoint must wait for the user to check credentials")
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
		keys: &unusedKeyring{t}, bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	next := current
	next.History.RetentionDays = 30
	next.History.Enabled = false
	next.App.OpenAtLogin = true
	next.Translation.TargetLanguage = "ja"
	if _, err := a.commitSettingsBackup(ctx, next, nil, backupChoices{}); err != nil {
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
	if _, err := a.commitSettingsBackup(t.Context(), cfg, incoming, backupChoices{replace: map[string]bool{"azure": false}}); err != nil {
		t.Fatal(err)
	}
	if local.values[keys.AzureKey] != "local" || local.values[keys.AzureRegion] != "region" {
		t.Fatal("keep split the local credential group")
	}
	if _, err := a.commitSettingsBackup(t.Context(), cfg, incoming, backupChoices{replace: map[string]bool{"azure": true}}); err != nil {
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
	a := &application{cfg: local, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	if _, err := a.commitSettingsBackup(t.Context(), imported, nil, backupChoices{keepHotkeys: true}); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Translation.TargetLanguage != "ja" || saved.Hotkeys != local.Hotkeys {
		t.Fatalf("restore changed local bindings: %+v (%v)", saved.Hotkeys, err)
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
			choices := backupChoices{replace: map[string]bool{"openai": tc.replace}}
			for _, enabled := range []bool{false, true, true} {
				imported.Services.Find("openai").Enabled = enabled
				msg, err := a.commitSettingsBackup(t.Context(), imported, tc.incoming, choices)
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
				} else if !strings.Contains(msg, "跳过") {
					t.Fatalf("missing endpoint notice: %s", msg)
				}
				if saved.Translation.TargetLanguage != "ja" || *saved.Services.Find("openai") != *want.Services.Find("openai") || store.values[keys.OpenAIKey] != key {
					t.Fatalf("wrong service or credentials after restore: %+v", saved.Services.Find("openai"))
				}
				a.cfg = saved
			}
		})
	}
}

func TestRestoreSkipsUnpairedCustomKey(t *testing.T) {
	// Removing an instance from settings can leave its key in the system store.
	const id = "openai-work"
	key := keys.OpenAIKeyFor(id)
	store := &serviceTestKeyring{values: map[string]string{key: "local"}}
	a := &application{cfg: config.Default(), cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: store, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	imported := config.Default()
	imported.Services = append(imported.Services, config.NewOpenAICompatibleService(id))
	imported.Services.Find(id).BaseURL = "https://relay.example/v1"
	store.failRead = key
	if _, err := a.commitSettingsBackup(t.Context(), imported, nil, backupChoices{}); err == nil {
		t.Fatal("restored without verifying the existing key")
	}
	store.failRead = ""
	if _, err := a.commitSettingsBackup(t.Context(), imported, nil, backupChoices{}); err != nil {
		t.Fatal(err)
	}
	if a.settings().Services.Find(id) != nil || len(store.writes) > 0 {
		t.Fatal("an orphaned key was paired with an imported URL")
	}
}

func TestRestoreRejectsInvalidCredentialsBeforeMutation(t *testing.T) {
	// A decryptable backup can still contain a key for an unknown service.
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.sotto-backup")
	next := config.Default()
	next.Translation.TargetLanguage = "ja"
	if err := config.SaveBackup(path, next, map[string]string{"unknown-service-key": "synthetic"}, "sample", "test"); err != nil {
		t.Fatal(err)
	}
	file, err := config.OpenBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	current := config.Default()
	a := &application{cfg: current, cfgPath: filepath.Join(dir, "settings.json"), keys: &unusedKeyring{t}}
	if _, err := a.restoreSettingsBackup(t.Context(), file, "sample"); err == nil {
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
	if _, err := a.commitSettingsBackup(t.Context(), next, map[string]string{keys.OpenAIKey: "synthetic"}, backupChoices{}); !errors.Is(err, config.ErrEmptyCustomPrompt) {
		t.Fatalf("expected unusable snapshot rejection, got %v", err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Translation.TargetLanguage != previous.Translation.TargetLanguage || len(store.writes) != 0 {
		t.Fatalf("failed recovery snapshot changed settings or keys, err=%v", err)
	}
}

func TestRestoreLocalEndpointRespectsExecutionPolicy(t *testing.T) {
	// Keeping the local endpoint must not turn a disabled or manual import into an automatic request.
	for _, policy := range []struct{ enabled, manual, localManual bool }{
		{enabled: false},
		{enabled: true, manual: true},
		{enabled: true, localManual: true},
	} {
		local, imported := config.Default(), config.Default()
		before, next := local.Services.Find("openai"), imported.Services.Find("openai")
		before.BaseURL, before.Enabled = "https://relay.example/v1", true
		before.Manual = policy.localManual
		next.Enabled, next.Manual = policy.enabled, policy.manual
		store := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local"}}
		a := &application{cfg: local, cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: store, bubbles: bubble.NewManager(nil, bubble.Actions{})}
		if _, err := a.commitSettingsBackup(t.Context(), imported, nil, backupChoices{}); err != nil {
			t.Fatal(err)
		}
		got := a.settings().Services.Find("openai")
		if got.BaseURL != before.BaseURL || got.Enabled != next.Enabled || got.RunsFor("") || len(store.writes) != 0 {
			t.Fatalf("restored endpoint or execution policy changed: %+v", got)
		}
	}
}
