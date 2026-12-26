package config

import (
	"strings"
	"testing"

	"sotto/internal/plugin"
)

// Restoring an online engine with no authorized destination must keep the
// account for later editing without routing the next screenshot to it.
func TestPluginOCRRestorePermissions(t *testing.T) {
	t.Cleanup(plugin.Close)
	for _, tc := range []struct {
		declared []string
		allowed  string
		local    bool
	}{
		{[]string{"example.com"}, "", true},
		{[]string{"example.com"}, "api.example.com", false},
		{nil, "", false},
	} {
		p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{ID: "sample.ocr", Name: "OCR", Version: "1.0", Capabilities: []string{"ocr"}}}
		p.Permissions.Network = tc.declared
		cfg := Default()
		cfg.ChangePlugin(p.Prefix(), p, tc.allowed)
		plugin.Publish(p.Prefix(), p, tc.allowed)
		id := cfg.OCR.Services[0].ID
		cfg.OCR.Engine = id
		// A local selection should survive restart in ask-on-use mode.
		cfg.FallbackMissingOCR(false)
		if cfg.OCR.Engine != id {
			t.Fatal("restart reset the local selection")
		}
		cfg.FallbackMissingOCR(true)
		want := id
		if tc.local {
			want = Default().OCR.Engine
		}
		if _, ok := cfg.OCR.Find(id); !ok || cfg.OCR.Engine != want {
			t.Fatalf("selection after restore: %v, want %s", cfg.OCR, want)
		}
	}
}

// Losing one capability in an upgrade used to erase that account's fields
// and keyring entries even though the service itself stayed in the list.
func TestPluginUpdateKeepsMissingCapability(t *testing.T) {
	t.Cleanup(plugin.Close)
	old := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{ID: "sample.dual", Name: "Example", Version: "1", Capabilities: []string{"translate", "ocr"}, Settings: map[string]plugin.Field{
		"model": {Type: "text"}, "token": {Type: "secret"},
	}}}
	next := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: plugin.Manifest{ID: old.ID, Name: old.Name, Version: "2", Capabilities: []string{"translate"}}}
	cfg := Default()
	prefix := old.Prefix()
	cfg.ChangePlugin(prefix, old, "")
	cfg.OCR.Services[0].Plugin = cfg.OCR.Services[0].Plugin.WithValues(plugin.Encode(map[string]string{"model": "vision"}))
	ocr := cfg.OCR.Services[0]
	cfg.OCR.Engine = ocr.ID
	removed := cfg.ChangePlugin(prefix, next, "")
	plugin.Publish(prefix, next, "")
	txt := cfg.Services[len(cfg.Services)-1]
	if _, ok := removed[txt.CredentialName("token")]; !ok || len(removed) != 1 || cfg.OCR.Engine == ocr.ID || cfg.OCR.Services[0] != ocr || cfg.OCR.Services[0].Supported() {
		t.Fatal("update damaged unavailable OCR account")
	}
	cfg.ChangePlugin(prefix, old, "")
	plugin.Publish(prefix, old, "")
	if len(cfg.OCR.Services) != 1 || cfg.OCR.Services[0] != ocr || !cfg.OCR.Services[0].Supported() {
		t.Fatal("unable to reattach previous OCR account")
	}
}
