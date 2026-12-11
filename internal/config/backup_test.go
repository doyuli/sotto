package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBackupRoundTrip(t *testing.T) {
	// Explicitly cleared shortcuts and custom service IDs must survive migration.
	cfg := Default()
	cfg.TargetLanguage = "ja"
	cfg.Identifier = IdentifierSettings{FlattenNewlines: true, StripMarkdown: true}
	cfg.CopyFormats = []string{"kebab", "snake"}
	cfg.Hotkeys.History = ""
	cfg.Hotkeys.OcrText = "Ctrl+Shift+K"
	cfg.Services.OpenAICompatible = []OpenAIOptions{{ID: "openai-relay", Name: "Relay", Model: "custom"}}
	cfg.Services.Enabled = []string{"openai-relay"}
	cfg.Services.TranslationInstructions = map[string]string{"openai-relay": "Keep code unchanged"}
	cfg = Normalize(cfg)
	const password = "备份密码六位"
	const secret = "synthetic-service-credential"
	credentials := map[string]string{"openai-relay-key": secret}

	for _, tc := range []struct {
		name, password string
		credentials    map[string]string
	}{
		{name: "settings only"},
		{name: "encrypted", password: password, credentials: credentials},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "preferences."+BackupExtension)
			if err := SaveBackup(path, cfg, tc.credentials, tc.password); err != nil {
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
			file.Ciphertext[len(file.Ciphertext)-1] ^= 1
			if _, _, err := file.Decode(password); err == nil {
				t.Fatal("opened encrypted backup after tampering")
			}
		})
	}
}

func TestBackupRejectsInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences."+BackupExtension)
	if err := SaveBackup(path, Default(), map[string]string{"openai-key": "secret"}, ""); err == nil {
		t.Fatal("accepted an unencrypted backup with credentials")
	}
	if err := SaveBackup(path, Default(), nil, "只有五个字"); err == nil {
		t.Fatal("accepted a five-character backup password")
	}
	for _, data := range []string{
		`{"targetLanguage":"ja"}`,
		`{"format":"sotto-settings","version":2,"settings":{}}`,
		`{"format":"sotto-settings","version":1}`,
		`{"format":"sotto-settings","version":1,"settings":{}}`,
		`{"format":"sotto-settings","version":1,"settings":{},"ciphertext":"YQ=="}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenBackup(path); err == nil {
			t.Fatalf("accepted invalid document %s", data)
		}
	}
}
