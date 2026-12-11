package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/keys"
	"sotto/internal/ui/bubble"
)

func TestBackupDialogFilename(t *testing.T) {
	// Supplying the suffix in the macOS name field caused the panel to append it twice.
	date := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for platform, want := range map[string]string{
		"darwin":  "Sotto-2026-12-11",
		"windows": "Sotto-2026-12-11.sotto-backup",
	} {
		if got := backupDialogFilename(date, platform); got != want {
			t.Errorf("%s suggested filename = %q, want %q", platform, got, want)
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
			next.TargetLanguage = "ja"
			incoming := map[string]string{keys.OpenAIKey: "backup-openai", keys.DeeplKey: "backup-deepl"}
			keyring := &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "local-openai"}}
			dir := t.TempDir()
			a := &application{cfg: current, cfgPath: filepath.Join(dir, "settings.json"), keys: keyring, bubbles: bubble.NewManager(nil, bubble.Actions{})}

			_, err := a.commitSettingsBackup(t.Context(), next, incoming, backupChoices{})
			var conflict backupCredentialConflicts
			if !errors.As(err, &conflict) || !slices.Equal(conflict, []string{"openai"}) {
				t.Fatalf("expected an OpenAI conflict, got %v", err)
			}
			if len(keyring.writes) != 0 || a.settings().TargetLanguage != current.TargetLanguage {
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
			if err != nil || saved.TargetLanguage != "ja" || a.settings().TargetLanguage != "ja" {
				t.Fatalf("restore did not publish the committed settings: %v", err)
			}
			backup, err := config.OpenBackup(filepath.Join(dir, previousSettingsBackup))
			if err != nil {
				t.Fatal(err)
			}
			original, credentials, err := backup.Decode("")
			if err != nil || original.TargetLanguage != current.TargetLanguage || len(credentials) != 0 {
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
	last.TargetLanguage = "fr"
	recoveryPath := filepath.Join(dir, previousSettingsBackup)
	if err := config.SaveBackup(recoveryPath, last, nil, ""); err != nil {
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
	if err != nil || settings.TargetLanguage != "fr" {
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
	// A portable backup must not send a retained local key to a newly imported endpoint.
	current := config.Default()
	a := &application{
		cfg: current, cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		keys: &unusedKeyring{t}, bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	next := config.Default()
	next.Services.OpenAI.BaseURL = "https://new.example/v1"
	next.Services.Enabled = append(next.Services.Enabled, "openai")
	if _, err := a.commitSettingsBackup(t.Context(), next, nil, backupChoices{}); err != nil {
		t.Fatal(err)
	}
	got := a.settings()
	if got.Services.OpenAI.BaseURL != next.Services.OpenAI.BaseURL || slices.Contains(got.Services.Enabled, "openai") {
		t.Fatal("restored endpoint must wait for the user to check credentials")
	}
}

func TestRestoreBackupRequiresHistoryDeletionApproval(t *testing.T) {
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
	if ok, err := store.Record(ctx, record, "google", "古い", history.ResultTranslation); err != nil || !ok {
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
	_, err = a.commitSettingsBackup(ctx, next, nil, backupChoices{})
	var confirmation *history.Confirmation
	if !errors.As(err, &confirmation) || confirmation.Count != 1 {
		t.Fatalf("expected confirmation for one record, got %v", err)
	}
	if count, err := store.Count(ctx); err != nil || count != 1 || a.settings().History != current.History {
		t.Fatalf("unapproved restore mutated history: count=%d, err=%v", count, err)
	}
	if _, err := a.commitSettingsBackup(ctx, next, nil, backupChoices{history: confirmation.Count}); err != nil {
		t.Fatal(err)
	}
	if count, err := store.Count(ctx); err != nil || count != 0 || a.settings().History != next.History {
		t.Fatalf("approved restore did not apply retention: count=%d, err=%v", count, err)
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
