package app

import (
	"errors"
	"image"
	"image/color"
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
	edit := settings.OCREdit{Service: s, Access: "example-account", Secret: "example-secret"}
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
	if k.values[names[0]] != edit.Secret || k.values[names[1]] != edit.Access || k.values[keys.BaiduKey] != "translation-only" {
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

func TestOCRBackupEndpoint(t *testing.T) {
	// A restored endpoint must not inherit a saved key or activate an upload.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model = "Example", "model"
	key := keys.ForOCR(s)[0]
	if err := a.saveOCR(settings.OCREdit{Service: s, Secret: "local-key"}); err != nil {
		t.Fatal(err)
	}
	next := a.settings().Clone()
	next.OCR.Engine = s.ID
	if err := a.updateSettings(next); err != nil {
		t.Fatal(err)
	}
	next.OCR.Services[0].BaseURL = "https://new.example/v1"
	edit := settings.OCREdit{Service: next.OCR.Services[0]}
	if _, err := a.ocrCredentials(t.Context(), edit); err == nil {
		t.Fatal("draft probe reused secret across endpoints")
	}
	if err := a.saveOCR(edit); err == nil {
		t.Fatal("changed endpoint without reentering key")
	}
	if !slices.Contains(keys.BackupNames(next), key) {
		t.Fatal("missing backup key")
	}
	if _, err := a.commitSettingsBackup(t.Context(), next, nil, backupChoices{}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine == s.ID || a.cfg.OCR.Services[0] != s {
		t.Fatal("unsafe plain restore")
	}
	incoming := map[string]string{key: "new-key"}
	_, err := a.commitSettingsBackup(t.Context(), next, incoming, backupChoices{})
	var conflicts backupCredentialConflicts
	if !errors.As(err, &conflicts) || !slices.Equal(conflicts, []string{s.ID}) {
		t.Fatalf("expected OCR key conflict, got %v", err)
	}
	if _, err := a.commitSettingsBackup(t.Context(), next, incoming, backupChoices{replace: map[string]bool{s.ID: true}}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine == s.ID || a.cfg.OCR.Services[0] != edit.Service || k.values[key] != "new-key" {
		t.Fatal("approved backup did not restore endpoint with key")
	}
}

func TestOCRChangeEndpoint(t *testing.T) {
	// Re-saving a URL with a trailing slash must not reset the active engine.
	a, k := ocrApp(t)
	s := config.NewOCRService(config.OCROpenAI)
	s.Name, s.Model, s.BaseURL = "Vision", "vl", "https://example.org/v1/"
	if err := a.saveOCR(settings.OCREdit{Service: s, Secret: "example"}); err != nil {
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
	// A keyless local gateway must never receive the previous remote key.
	s.BaseURL = "http://127.0.0.1:3425/v1"
	if err := a.saveOCR(settings.OCREdit{Service: s}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine == s.ID || k.values[keys.ForOCR(s)[0]] != "" {
		t.Fatal("local gateway inherited remote activation or credentials")
	}
}
