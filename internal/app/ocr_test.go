package app

import (
	"errors"
	"image"
	"image/color"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
)

func ocrApp(t *testing.T) (*application, *serviceTestKeyring) {
	k := &serviceTestKeyring{values: map[string]string{keys.BaiduKey: "translation-only"}}
	return &application{cfg: config.Default(), cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: k, bubbles: bubble.NewManager(nil, bubble.Actions{})}, k
}

func TestOCRCredentialTransaction(t *testing.T) {
	a, k := ocrApp(t)
	original := a.cfg.OCR.Engine
	s := config.NewOCRService(config.OCRBaidu)
	names := keys.ForOCR(s)
	edit := settings.OCREdit{Service: s, Credentials: map[string]string{config.OCRAccess: "example-account", config.OCRSecret: "example-secret"}}
	k.fail = names[0]
	if err := a.saveOCR(edit); err == nil || len(k.values) != 1 || len(a.cfg.OCR.Services) != 0 {
		t.Fatal("partial keyring writes survived")
	}
	k.fail = ""
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(a.cfgPath)
	if err != nil || strings.Contains(string(data), "example-") || a.cfg.OCR.Engine != original {
		t.Fatal("credentials persisted or online implicitly enabled")
	}
	if k.values[names[0]] != edit.Credentials[config.OCRSecret] || k.values[names[1]] != edit.Credentials[config.OCRAccess] || k.values[keys.BaiduKey] != "translation-only" {
		t.Fatal("OCR credentials mixed with translation")
	}
	next := a.settings().Clone()
	next.OCR.Engine = s.ID
	if err := a.updateSettings(next); err != nil {
		t.Fatal(err)
	}
	shot := a.screenshotEngine(a.cfg.OCR)
	if err := a.deleteOCR(s.ID); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != original || len(k.values) != 1 {
		t.Fatal("active service deletion must restore local and remove both keys")
	}
	if err := a.updateSettings(next); err == nil {
		t.Fatal("stale settings resurrected deleted engine")
	}
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	img.Set(1, 2, color.White)
	if _, err := shot.Recognize(t.Context(), img); err == nil {
		t.Fatal("obsolete selection should fail closed")
	}
}

func TestSavePendingOCRRequiresCredentials(t *testing.T) {
	// A UI mock accepted a model edit that left a restored cloud account unusable.
	a, store := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model = "Work", "original"
	a.cfg.OCR.Services = []config.OCRService{s}
	edit := settings.OCREdit{Service: s}
	edit.Service.Model = "updated"
	if err := a.saveOCR(edit); err == nil {
		t.Fatal("saved a cloud model change without the required key")
	}
	if a.cfg.OCR.Services[0] != s || len(store.writes) != 0 {
		t.Fatal("failed save changed the account or credentials")
	}
	edit.Credentials = map[string]string{config.OCRSecret: "sample-key"}
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Services[0] != edit.Service || store.values[s.CredentialName(config.OCRSecret)] != "sample-key" || a.cfg.OCR.Engine == s.ID {
		t.Fatal("repair must save the model and key without activating the account")
	}
}

func TestOCRBackupEndpoint(t *testing.T) {
	// An imported URL must not inherit the local key, even though manual edits can.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model = "Example", "model"
	key := keys.ForOCR(s)[0]
	if err := a.saveOCR(settings.OCREdit{Service: s, Credentials: map[string]string{config.OCRSecret: "local-key"}}); err != nil {
		t.Fatal(err)
	}
	next := a.settings().Clone()
	next.OCR.Engine = s.ID
	if err := a.updateSettings(next); err != nil {
		t.Fatal(err)
	}
	next.OCR.Services[0].BaseURL = "https://new.example/v1"
	if keys.BackupKeysFor(next, config.BackupAll)[key] != config.BackupOCR {
		t.Fatal("missing backup key")
	}
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(next, nil), config.BackupSelection{Sections: config.BackupAll}, nil); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != s.ID || len(a.cfg.OCR.Services) != 1 || a.cfg.OCR.Services[0] != s || k.values[key] != "local-key" {
		t.Fatal("incomplete backup changed a complete local service")
	}
	incoming := map[string]string{key: "new-key"}
	_, err := a.commitSettingsBackup(t.Context(), fullBackup(next, incoming), config.BackupSelection{Sections: config.BackupAll}, nil)
	var conflicts serviceConflicts
	if !errors.As(err, &conflicts) || !slices.Equal(conflicts.ids, []string{s.ID}) {
		t.Fatalf("expected OCR key conflict, got %v", err)
	}
	conflicts.replace = true
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(next, incoming), config.BackupSelection{Sections: config.BackupAll}, &conflicts); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != s.ID || a.cfg.OCR.Services[0] != next.OCR.Services[0] || k.values[key] != "new-key" {
		t.Fatal("approved backup did not restore endpoint with key")
	}
	if len(a.cfg.OCR.Services) != 1 {
		t.Fatal("duplicated service")
	}
}

func TestRestoreSelectedOCR(t *testing.T) {
	// Restoring always reset the engine, even with complete credentials.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCRBaidu)
	names := keys.ForOCR(s)
	local := a.cfg.OCR.Engine
	cfg := config.Default()
	cfg.OCR = config.OCRSettings{Engine: s.ID, Services: []config.OCRService{s}}
	data := fullBackup(cfg, map[string]string{names[0]: "secret", names[1]: "account"})
	choice := config.BackupSelection{Sections: config.BackupOCR}
	restore := func(data config.BackupData, want string) {
		t.Helper()
		if _, err := a.restoreSettingsBackup(t.Context(), data, choice); err != nil {
			t.Fatal(err)
		}
		saved, err := config.Load(a.cfgPath)
		if err != nil || saved.OCR.Engine != want || a.settings().OCR.Engine != want {
			t.Fatalf("engine on disk %q, in memory %q, want %q: %v", saved.OCR.Engine, a.settings().OCR.Engine, want, err)
		}
	}
	k.values[names[0]] = "incomplete"
	restore(fullBackup(cfg, nil), local)
	delete(k.values, names[0])

	restore(data, s.ID)

	restore(fullBackup(config.Default(), nil), local)
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	writes := len(k.writes)
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil || a.settings().OCR.Engine != s.ID || len(k.writes) != writes {
		t.Fatal("undo changed matching credentials or lost the original engine", err)
	}
}

func TestOCRChangeEndpoint(t *testing.T) {
	// Re-saving a URL with a trailing slash must not reset the active engine.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model, s.BaseURL = "Vision", "vl", "https://example.org/v1/"
	if err := a.saveOCR(settings.OCREdit{Service: s, Credentials: map[string]string{config.OCRSecret: "example"}}); err != nil {
		t.Fatal(err)
	}
	next := a.settings().Clone()
	next.OCR.Engine = s.ID
	if err := a.updateSettings(next); err != nil {
		t.Fatal(err)
	}
	s.BaseURL = "https://example.org/v1"
	if err := a.saveOCR(settings.OCREdit{Service: s}); err != nil || a.cfg.OCR.Engine != s.ID || len(k.writes) != 1 {
		t.Fatalf("unnecessary reactivation or key change: %v", err)
	}
	// Testing an edited address should reuse the account key without committing the draft.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	var target, auth string
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		target, auth = r.URL.String(), r.Header.Get("Authorization")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}]}`))}, nil
	})
	for _, url := range []string{"https://new.example/v2", "http://127.0.0.1:3425/v1"} {
		before := a.cfg.OCR.Services[0]
		s.BaseURL = url
		edit := settings.OCREdit{Service: s}
		if err := a.testOCR(t.Context(), edit); err != nil || target != url+"/chat/completions" || auth != "Bearer example" || a.cfg.OCR.Services[0] != before {
			t.Fatal("probe lost the saved key or committed the draft", err)
		}
		if err := a.saveOCR(edit); err != nil || a.cfg.OCR.Engine != s.ID || a.cfg.OCR.Services[0] != s || len(k.writes) != 1 {
			t.Fatal("editing the address changed selection or rewrote the key", err)
		}
	}
	edit := settings.OCREdit{Service: s, Credentials: map[string]string{config.OCRSecret: "replacement"}}
	edit.Service.BaseURL = "https://other.example/v1"
	if err := a.saveOCR(edit); err != nil || a.cfg.OCR.Engine != s.ID || k.values[keys.ForOCR(s)[0]] != "replacement" {
		t.Fatal("explicit key replacement lost the selection or key", err)
	}
	// A draft moved to loopback may drop authentication without losing selection.
	localEdit := settings.OCREdit{Service: s, Cleared: map[string]bool{config.OCRSecret: true}}
	localEdit.Service.BaseURL = "http://localhost:8787/v1"
	if len(a.ocrCredentialIssues()[s.ID].Stored) != 1 {
		t.Fatal("missing saved credential in editor")
	}
	auth = "unexpected"
	if err := a.testOCR(t.Context(), localEdit); err != nil || auth != "" || k.values[s.CredentialName(config.OCRSecret)] != "replacement" {
		t.Fatal("draft removal sent or deleted the saved key", err)
	}
	if err := a.saveOCR(localEdit); err != nil || a.cfg.OCR.Engine != s.ID || k.values[s.CredentialName(config.OCRSecret)] != "" || len(a.ocrCredentialIssues()[s.ID].Stored) != 0 {
		t.Fatal("clearing an optional key changed selection or left a saved key", err)
	}
	localEdit.Cleared = nil
	localEdit.Credentials = map[string]string{config.OCRSecret: "local-key"}
	if err := a.saveOCR(localEdit); err != nil {
		t.Fatal(err)
	}
	if status := a.ocrCredentialIssues()[s.ID]; status.Issue != "" || len(status.Stored) != 1 || status.Stored[0] != config.OCRSecret {
		t.Fatal("saved optional key cannot be cleared from the local account")
	}
}

func TestOCRCredentialIssues(t *testing.T) {
	// Missing credentials after restore and transient keyring errors are distinct.
	a, store := ocrApp(t)
	cloud := config.NewOCRService(config.OCRBaidu)
	local := config.NewOCRService(config.OCROpenAI)
	local.BaseURL, local.Model = "http://localhost:8787/v1", "vision"
	other := config.NewOCRService(config.OCRTencent)
	a.cfg.OCR.Services = []config.OCRService{cloud, local, other}
	names := keys.ForOCR(cloud)
	store.values[names[0]] = "secret"
	store.failRead = keys.ForOCR(other)[0]
	issues := a.ocrCredentialIssues()
	if len(issues) != 2 || !strings.Contains(issues[cloud.ID].Issue, "待配置") || !strings.Contains(issues[other.ID].Issue, "无法读取") {
		t.Fatalf("unexpected credential status: %v", issues)
	}
	store.values[names[1]] = "account"
	if a.ocrCredentialIssues()[cloud.ID].Issue != "" {
		t.Fatal("complete service still pending")
	}
}

func TestOCRClearCredential(t *testing.T) {
	// Removing one credential must leave the other field and account available for repair.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCRBaidu)
	a.cfg.OCR.Services, a.cfg.OCR.Engine = []config.OCRService{s}, s.ID
	access, secret := s.CredentialName(config.OCRAccess), s.CredentialName(config.OCRSecret)
	k.values[access], k.values[secret] = "account", "secret"
	edit := settings.OCREdit{Service: s, Cleared: map[string]bool{config.OCRSecret: true}}
	if _, err := a.ocrCredentials(t.Context(), edit); err == nil || k.values[secret] != "secret" {
		t.Fatal("probe used or deleted a credential marked for removal")
	}
	k.fail = secret
	if err := a.saveOCR(edit); err == nil || a.cfg.OCR.Engine != s.ID || k.values[secret] != "secret" {
		t.Fatal("failed removal changed the selected engine or credential")
	}
	k.fail = ""
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	status := a.ocrCredentialIssues()[s.ID]
	if a.cfg.OCR.Engine != config.Default().OCR.Engine || status.Issue == "" || !slices.Equal(status.Stored, []string{config.OCRAccess}) || k.values[access] != "account" || k.values[secret] != "" {
		t.Fatal("removal did not leave a pending account with its other credential intact")
	}
}

func TestIncompleteAccountCredentialRemoval(t *testing.T) {
	// A missing model after restore must not force users to repair the account to revoke a key.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.BaseURL += "/"
	a.cfg.OCR.Services = []config.OCRService{s}
	key := s.CredentialName(config.OCRSecret)
	k.values[key] = "saved"
	edit := settings.OCREdit{Service: s, Cleared: map[string]bool{config.OCRSecret: true}}
	// A slash-only address edit still permits revocation, a rename does not.
	edit.Service.BaseURL = strings.TrimRight(s.BaseURL, "/")
	edit.Service.Name = "modified"
	if err := a.saveOCR(edit); err == nil || k.values[key] != "saved" {
		t.Fatal("revocation bypassed validation of other edits")
	}
	edit.Service.Name = s.Name
	if err := a.saveOCR(edit); err != nil || k.values[key] != "" || a.cfg.OCR.Services[0] != s {
		t.Fatal("could not revoke key on an incomplete account", err)
	}
}

func TestOCRNewAccountIgnoresDetachedKey(t *testing.T) {
	// Recreating an account must never attach a leftover key, even if it has the same ID.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Model = "vision"
	key := s.CredentialName(config.OCRSecret)
	k.values[key] = "detached"
	edit := settings.OCREdit{Service: s, Cleared: map[string]bool{config.OCRSecret: true}}
	if err := a.saveOCR(edit); err == nil || k.values[key] != "detached" {
		t.Fatal("new account bypassed required credentials")
	}
	edit.Service.BaseURL = "http://localhost:8787/v1"
	edit.Cleared = nil
	if creds, err := a.ocrCredentials(t.Context(), edit); err != nil || creds[config.OCRSecret] != "" {
		t.Fatal("local draft inherited a detached key", err)
	}
	if err := a.saveOCR(edit); err != nil || k.values[key] != "" || a.cfg.OCR.Engine == s.ID {
		t.Fatal("new local account kept an orphan key or became selected", err)
	}
}
