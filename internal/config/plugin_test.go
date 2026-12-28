package config

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
)

// A missing package used to look like an account with missing credentials.
// The same saved rows must be reevaluated when the local installation changes.
func TestPluginAccountStatus(t *testing.T) {
	t.Cleanup(plugin.Close)
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "sample.dual", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}},
		Settings: map[string]plugin.Field{"token": {Type: "secret", Required: true}},
	}}
	cfg := Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	txt, ocr := cfg.Services[len(cfg.Services)-1], cfg.OCR.Services[0]
	values := map[string]string{}
	get := func(name string) string { return values[name] }
	check := func(wantText, wantOCR AccountStatus) {
		t.Helper()
		if a, b := txt.AccountStatus(get), ocr.AccountStatus(get); a != wantText || b != wantOCR {
			t.Fatalf("translation and OCR status = %v, %v, want %v, %v", a, b, wantText, wantOCR)
		}
	}
	check(AccountPluginMissing, AccountPluginMissing)
	plugin.Publish(p.Prefix(), p, "")
	check(AccountIncomplete, AccountIncomplete)
	values[txt.CredentialName("token")] = "text"
	check(AccountComplete, AccountIncomplete)
	values[ocr.CredentialName("token")] = "image"
	check(AccountComplete, AccountComplete)
	other := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: p.Manifest}
	plugin.Publish(p.Prefix(), other, "")
	check(AccountPluginMissing, AccountPluginMissing)
}

// Installation permissions stay local, while accounts carry their credential
// field names even when the plugin is missing on the destination machine.
func TestPluginSettingsArrays(t *testing.T) {
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "sample.test", Name: "Example", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}},
		Settings: map[string]plugin.Field{"token": {Type: "secret"}, "appId": {Type: "secret"}},
	}}
	cfg := Default()
	cfg.ChangePlugin(p.Prefix(), p, "https://api.example, https://cdn.example")
	account := cfg.Services[len(cfg.Services)-1]
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Plugins []struct {
			ID, Source, Name, Version string
			Network                   []string
			Prefix, Bob               json.RawMessage
		}
		Services []struct {
			ID      string
			Options struct {
				Plugin struct {
					ID, Source, Digest string
					Name, Version      string
					Secrets            []string
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Plugins) != 1 || !slices.Equal(doc.Plugins[0].Network, []string{"https://api.example", "https://cdn.example"}) {
		t.Fatalf("unexpected permissions: %+v", doc.Plugins)
	}
	if m := doc.Plugins[0]; m.ID != p.ID || m.Source != "sotto" || m.Name != p.Name || m.Version != p.Version || m.Prefix != nil || m.Bob != nil {
		t.Fatalf("unexpected installation: %+v", m)
	}
	var secrets []string
	for _, s := range doc.Services {
		if s.ID == account.ID {
			if b := s.Options.Plugin; b.ID != p.ID || b.Source != "sotto" || b.Digest != p.Digest || b.Name != p.Name || b.Version != p.Version {
				t.Fatalf("unexpected service reference: %+v", b)
			}
			secrets = s.Options.Plugin.Secrets
		}
	}
	if !slices.Equal(secrets, []string{"appId", "token"}) {
		t.Fatalf("unexpected credential fields: %q", secrets)
	}
	var loaded Settings
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	got := loaded.Services.Find(account.ID)
	if !slices.Equal(loaded.Plugins, cfg.Plugins) || got == nil || got.Plugin != account.Plugin {
		t.Fatal("plugin permissions or credential identity changed on reload")
	}
}

// A shared manifest ID and credential name must not cause cross-source updates
// or make one plugin's credentials eligible for removal with another plugin.
func TestPluginSourceIsolation(t *testing.T) {
	manifest := plugin.Manifest{ID: "same", Source: plugin.SourceSotto, Name: "Native", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}, Settings: map[string]plugin.Field{"token": {Type: "secret"}}}
	native := &plugin.Package{Manifest: manifest, Digest: strings.Repeat("a", 64)}
	manifest.Source, manifest.Name = plugin.SourceBob, "Imported"
	bob := &plugin.Package{Manifest: manifest, Digest: strings.Repeat("b", 64)}
	cfg := Default()
	cfg.ChangePlugin(native.Prefix(), native, "https://native.example")
	a := cfg.Services[len(cfg.Services)-1]
	cfg.ChangePlugin(bob.Prefix(), bob, "https://bob.example")
	b := cfg.Services[len(cfg.Services)-1]
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins) != 2 || cfg.PluginInstallation(bob.Prefix()).Source != "bob" || a.CredentialName("token") == b.CredentialName("token") {
		t.Fatal("same-ID imports shared an installation or credentials")
	}
	removed := cfg.ChangePlugin(bob.Prefix(), nil, "")
	if _, ok := removed[b.CredentialName("token")]; !ok || len(removed) != 1 || cfg.Services.Find(a.ID) == nil || cfg.PluginInstallation(native.Prefix()).Network != "https://native.example" {
		t.Fatal("removing the Bob import affected the native account")
	}
}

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
		p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "sample.ocr", Name: "OCR", Version: "1.0", Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}}}}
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
	old := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "sample.dual", Name: "Example", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}}, Settings: map[string]plugin.Field{
		"model": {Type: "text"}, "token": {Type: "secret"},
	}}}
	next := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: old.ID, Name: old.Name, Version: "2", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	cfg := Default()
	prefix := old.Prefix()
	cfg.ChangePlugin(prefix, old, "")
	cfg.OCR.Services[0].Plugin = cfg.OCR.Services[0].Plugin.WithValues(plugin.Encode(map[string]string{"model": "vision"}))
	ocr := cfg.OCR.Services[0]
	cfg.OCR.Engine = ocr.ID
	removed := cfg.ChangePlugin(prefix, next, "https://local.example")
	plugin.Publish(prefix, next, "https://local.example")
	txt := cfg.Services[len(cfg.Services)-1]
	if _, ok := removed[txt.CredentialName("token")]; !ok || len(removed) != 1 || cfg.OCR.Engine == ocr.ID || cfg.OCR.Services[0] != ocr || cfg.OCR.Services[0].AccountStatus(nil) != AccountPluginMissing {
		t.Fatal("update damaged unavailable OCR account")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var stored struct{ Plugins []plugin.Installation }
	if err := json.Unmarshal(raw, &stored); err != nil || !slices.Equal(stored.Plugins, cfg.Plugins) {
		t.Fatalf("missing capability created an extra installation: %+v, %v", stored.Plugins, err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil || len(cfg.Plugins) != 1 || cfg.Plugins[0].Digest != next.Digest || cfg.OCR.Services[0] != ocr {
		t.Fatal("reloading replaced the previous OCR version or granted it access", err)
	}
	for _, scope := range []BackupScope{BackupServices, BackupOCR} {
		raw, err := (BackupData{Settings: cfg, Sections: scope}).marshalSettings()
		if err != nil {
			t.Fatal(err)
		}
		var doc struct{ Plugins json.RawMessage }
		if err := json.Unmarshal(raw, &doc); err != nil || doc.Plugins != nil || bytes.Contains(raw, []byte(`"network"`)) {
			t.Fatalf("backup scope %v included installations or permissions: %s", scope, raw)
		}
		restored, err := (BackupFile{Version: backupVersion}).decodeSections(raw)
		if err != nil || restored.Sections != scope {
			t.Fatalf("restore scope %v: %v", scope, err)
		}
		if scope == BackupServices {
			if got := restored.Settings.Services.Find(txt.ID); got == nil || got.Plugin != txt.Plugin {
				t.Fatal("translation backup lost the installed version")
			}
		} else if got, ok := restored.Settings.OCR.Find(ocr.ID); !ok || got.Plugin != ocr.Plugin {
			t.Fatal("OCR backup lost the missing version")
		}
		// Saving a restored account on a new device must not create an installation.
		saved, err := json.Marshal(restored.Settings)
		if err != nil || bytes.Contains(saved, []byte(`"plugins"`)) {
			t.Fatalf("restored account wrote a local installation: %s, %v", saved, err)
		}
	}
	cfg.ChangePlugin(prefix, old, "")
	plugin.Publish(prefix, old, "")
	if len(cfg.OCR.Services) != 1 || cfg.OCR.Services[0] != ocr || !cfg.OCR.Services[0].Supported() {
		t.Fatal("unable to reattach previous OCR account")
	}
}

func TestSpeechPluginRestorePermissions(t *testing.T) {
	// An imported engine selection cannot grant permission to send speech text.
	defer plugin.Close()
	p := &plugin.Package{Digest: strings.Repeat("e", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "example.voice", Name: "Voice", Version: "1.0", Capabilities: spec.Capabilities{TTS: &spec.TTSCapability{MaxChars: 400}}}}
	p.Permissions.Network = []string{"example.org"}
	cfg := Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	plugin.Publish(p.Prefix(), p, "")
	id := cfg.Speech.Services[0].ID
	cfg.Speech.Engine = id
	cfg.FallbackMissingSpeech(false)
	if cfg.Speech.Engine != id {
		t.Fatal("lost local selection")
	}
	cfg.FallbackMissingSpeech(true)
	if cfg.Speech.Engine != SystemSpeech {
		t.Fatal("restored online selection without grant")
	}
	plugin.Publish(p.Prefix(), p, "example.org")
	cfg.Speech.Engine = id
	cfg.FallbackMissingSpeech(true)
	if cfg.Speech.Engine != id {
		t.Fatal("lost authorized selection")
	}
}

func TestEngineCredentialBinding(t *testing.T) {
	// Editing options on the same instance is distinct from replacing its package or adding an instance.
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "sample.dual", Name: "Example", Version: "1",
		Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}, TTS: &spec.TTSCapability{}},
		Settings:     map[string]plugin.Field{"token": {Type: "secret"}, "model": {Type: "text"}},
	}}
	o, s := NewPluginOCR(p), NewPluginSpeech(p)
	if o.CanReuseCredentials(NewPluginOCR(p)) || s.CanReuseCredentials(NewPluginSpeech(p)) {
		t.Fatal("new instance inherited credentials")
	}
	otherOCR, otherSpeech := o, s
	values := plugin.Encode(map[string]string{"model": "new"})
	otherOCR.Plugin, otherSpeech.Plugin = p.Bind(values), p.Bind(values)
	if !o.CanReuseCredentials(otherOCR) || !s.CanReuseCredentials(otherSpeech) || o.SameEndpoint(otherOCR) || s.SameEndpoint(otherSpeech) {
		t.Fatal("manual option edits and backup destination checks must stay independent")
	}
	p.Digest = strings.Repeat("b", 64)
	otherOCR.Plugin, otherSpeech.Plugin = p.Bind(""), p.Bind("")
	if o.CanReuseCredentials(otherOCR) || s.CanReuseCredentials(otherSpeech) {
		t.Fatal("different plugin package inherited credentials")
	}
}
