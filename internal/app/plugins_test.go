package app

import (
	"archive/zip"
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
)

func testPlugin(t *testing.T, code string) *plugin.Package {
	t.Helper()
	return testPluginCapabilities(t, code, `["translate","ocr"]`)
}

func testPluginCapabilities(t *testing.T, code, capabilities string) *plugin.Package {
	t.Helper()
	name := filepath.Join(t.TempDir(), "sample.sottoplugin")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for filename, content := range map[string]string{
		"manifest.json": `{"id":"test.local","name":"Demo","version":"1.0.0","apiVersion":1,"capabilities":` + capabilities + `,"settings":{"apiKey":{"type":"secret","label":"Key","required":true},"model":{"type":"text","label":"模型"}}}`,
		"index.js":      code,
	} {
		entry, err := w.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := plugin.Read(name, "0.4.5")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A settings restore must retain credentials even when the package is absent,
// without giving a different archive with the same ID access to those keys.
func TestPluginAccountLifecycle(t *testing.T) {
	t.Cleanup(plugin.Close)
	dir := t.TempDir()
	ring := &serviceTestKeyring{values: map[string]string{}}
	a := &application{cfg: config.Default(), cfgPath: filepath.Join(dir, "settings.json"), keys: ring, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	svc := ConfigSvc{a}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code := `export function translate({text},ctx){ctx.emit(ctx.settings.model);ctx.emit(ctx.settings.apiKey+text)}
 export function ocr({image},ctx){if(ctx.settings.apiKey!=="image-secret"||image.width<1||!image.base64.startsWith("iVBOR")) throw Error()
 if(image.width===231&&image.height===112)return {lines:[{text:"First",box:[10,10,75,28]},{text:"Second",box:[10,55,97,55,97,70,10,70]}]}
 return "sample"}`
	pack := testPlugin(t, code)
	prefix := pack.Prefix()
	must(a.changePlugin(prefix, pack, plugin.NetworkEdit{Value: "api.example.com"}))
	cfg := a.settings()
	s := cfg.Services[len(cfg.Services)-1]
	o := cfg.OCR.Services[0]
	if !s.Supported() || !o.Supported() || s.Enabled || cfg.OCR.Engine == o.ID {
		t.Fatal("incorrect plugin activation")
	}
	values := plugin.Encode(map[string]string{"model": "model:"})
	key := s.CredentialName("apiKey")
	_, err := svc.SaveService(s.ID, settings.ServiceChanges{PluginValues: &values, Credentials: map[string]string{key: "text-secret"}})
	must(err)
	other := config.NewInstanceID(prefix)
	_, err = svc.SaveService(other, settings.ServiceChanges{Create: true, Credentials: map[string]string{config.Service{ID: other}.CredentialName("apiKey"): "second"}})
	must(err)
	must(a.saveOCR(settings.OCREdit{Service: o, Credentials: map[string]string{"apiKey": "image-secret"}}))
	must(a.testOCR(ctx, settings.OCREdit{Service: o}))
	cfg = a.settings().Clone()
	cfg.Services = cfg.Services.WithEnabled(s.ID, other)
	manual := true
	_, err = svc.SaveService(other, settings.ServiceChanges{Manual: &manual})
	must(err)
	cfg.OCR.Engine = o.ID
	must(svc.Set(cfg))
	must(a.changePlugin(prefix, pack, plugin.NetworkEdit{Value: "api.example.com"}))
	if len(a.settings().Services) != len(cfg.Services) || len(a.settings().OCR.Services) != 1 {
		t.Fatal("duplicate instances")
	}
	must(svc.Set(cfg))
	img := image.NewRGBA(image.Rect(0, 0, 231, 112))
	for y := range 112 {
		for x := range 231 {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	recognized, err := a.screenshotEngine(a.settings().OCR).Recognize(ctx, img)
	must(err)
	if len(recognized.Lines) != 2 || recognized.Lines[0].Quad[0].X != 10 || recognized.Lines[1].Quad[2].Y != 70 || !strings.Contains(recognized.Text, "Second") {
		t.Fatalf("lost OCR layout: %+v", recognized)
	}
	loaded, err := config.Load(a.cfgPath)
	must(err)
	if loaded.Services.Find(s.ID) == nil || loaded.Services.Find(s.ID).Plugin.Data().Values != values || loaded.OCR.Engine != o.ID || len(loaded.Plugins) != 1 {
		t.Fatalf("settings reload failed: %+v", loaded.Services.Find(s.ID))
	}
	run := func(only, text string) map[string]string {
		cfg := a.settings()
		req := translate.Request{OnlyService: only, Text: text, SourceLang: "en", TargetLang: "zh-HANS"}
		plan, creds, err := a.translationPlan(ctx, &cfg, req)
		must(err)
		results := map[string]string{}
		plan.Run(ctx, cfg, creds, func(r translate.Result) {
			if !r.Streaming {
				results[r.Service] = r.Text + r.Err
			}
		})
		return results
	}
	if got := run("", "hello"); got[s.ID] != "model:text-secrethello" || len(got) != 1 {
		t.Fatal(got)
	}
	if got := run(other, "test"); got[other] != "secondtest" {
		t.Fatal(got)
	}
	if got := run(s.ID, strings.Repeat("x", 3000)); strings.Count(got[s.ID], "model:text-secret") < 2 {
		t.Fatal("chunk credential snapshot missing")
	}
	must(svc.DeleteService(other))
	if len(keys.BackupKeysFor(a.settings(), config.BackupAll)) == 0 || ring.values[key] != "text-secret" {
		t.Fatal("removed wrong credential")
	}
	var restored config.BackupData
	for _, password := range []string{"", "sample-password"} {
		file := filepath.Join(dir, "backup.sotto-backup")
		_, err := a.saveSettingsBackup(ctx, file, config.BackupSelection{Sections: config.BackupKeyGroups, Credentials: password != ""}, password)
		must(err)
		for _, path := range []string{file, a.cfgPath} {
			raw, err := os.ReadFile(path)
			must(err)
			if strings.Contains(string(raw), "-secret") || strings.Contains(string(raw), "export function") {
				t.Fatal("credential or script leaked")
			}
		}
		doc, err := config.OpenBackup(file)
		must(err)
		restored, err = doc.Decode(password)
		must(err)
		must(restored.Validate(config.BackupKeyGroups))
		if len(restored.Settings.Plugins) != 0 || password == "" && len(restored.Credentials) != 0 {
			t.Fatal("portable backup includes local trust or secrets")
		}
	}
	must(a.changePlugin(prefix, nil, plugin.NetworkEdit{}))
	if a.settings().Services.Find(s.ID) != nil || a.settings().OCR.Engine == o.ID || ring.values[key] != "" || ring.values[o.CredentialName("apiKey")] != "" {
		t.Fatal("uninstall incomplete")
	}
	msg, err := a.commitSettingsBackup(ctx, restored, config.BackupSelection{Sections: config.BackupKeyGroups}, nil)
	must(err)
	if !strings.Contains(msg, "2 个服务需要重新导入插件") || strings.Contains(msg, "待配置") {
		t.Fatal("missing plugin accounts were not reported separately", msg)
	}
	cfg = a.settings()
	if cfg.Services.Find(s.ID) == nil || !cfg.Services.Find(s.ID).PluginMissing() || cfg.OCR.Engine == o.ID || ring.values[key] != "text-secret" || slices.Contains(cfg.Services.ActiveIDs(), s.ID) {
		t.Fatal("missing plugin restore")
	}
	// A leftover archive must not be authorized by a restored display record.
	must(pack.Store(filepath.Join(dir, "plugins")))
	loaded, err = config.Load(a.cfgPath)
	must(err)
	loadPlugins(dir, &loaded)
	account := loaded.Services.Find(s.ID)
	ocr, ok := loaded.OCR.Find(o.ID)
	if len(loaded.Plugins) != 0 || plugin.Lookup(prefix) != nil || account == nil || !ok ||
		account.DisplayName() != pack.Name || ocr.DisplayName() != pack.Name || ocr.Plugin.Data().Version != pack.Version {
		t.Fatal("restart lost plugin metadata or trusted the restored archive")
	}
	wrong := testPlugin(t, code+"\n// changed")
	plugin.Publish(prefix, wrong, "")
	if cfg.Services.Find(s.ID).Supported() || translate.Test(ctx, s.ID, cfg, ring.Snapshot([]string{key})) == nil {
		t.Fatal("mismatched package obtained credentials")
	}
	plugin.Close()
	must(a.changePlugin(prefix, pack, plugin.NetworkEdit{}))
	if got := run("", "test"); got[s.ID] != "model:text-secrettest" {
		t.Fatalf("relink failed: %v", got)
	}
	plugin.Close()
	loaded, err = config.Load(a.cfgPath)
	must(err)
	loadPlugins(dir, &loaded)
	if !loaded.Services.Find(s.ID).Supported() {
		t.Fatal("plugin not rediscovered")
	}
	previous, err := a.previousBackup(context.Background())
	must(err)
	_, err = a.undoSettingsBackup(ctx, previous)
	must(err)
	if a.settings().Services.Find(s.ID) != nil || ring.values[key] != "" {
		t.Fatal("undo left imported account")
	}
}

// An unavailable account may still own credentials. Only a complete account
// should replace it automatically, for both translation and OCR.
func TestPluginRestoreAccountConflicts(t *testing.T) {
	t.Cleanup(plugin.Close)
	p := testPlugin(t, `export function translate(){} export function ocr(){}`)
	other := testPlugin(t, `export function translate(){return "old"} export function ocr(){}`)
	plugin.Publish(p.Prefix(), p, "")
	base := config.Default()
	base.ChangePlugin(p.Prefix(), p, "")
	txt := base.Services[len(base.Services)-1]
	ocr := base.OCR.Services[0]
	txtKey, ocrKey := txt.CredentialName("apiKey"), ocr.CredentialName("apiKey")
	account := func(pack *plugin.Package, label string) config.Settings {
		cfg := base.Clone()
		binding := pack.Bind(plugin.Encode(map[string]string{"model": label}))
		cfg.Services.Find(txt.ID).Plugin = binding
		cfg.OCR.Services[0].Plugin = binding
		return cfg
	}
	for _, tc := range []struct {
		name                  string
		local, incoming       *plugin.Package
		localKey, incomingKey string
		conflict, replace     bool
	}{
		{"complete beats missing", p, other, "local", "backup", false, false},
		{"missing yields to complete", other, p, "local", "backup", false, true},
		{"keep missing over incomplete", other, p, "local", "", true, false},
		{"replace missing with incomplete", other, p, "local", "", true, true},
		{"incomplete versus missing", p, other, "", "backup", true, true},
		{"both missing", other, other, "local", "backup", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, store := ocrApp(t)
			local, incoming := account(tc.local, "local"), account(tc.incoming, "backup")
			a.cfg = local
			store.values[txtKey], store.values[ocrKey] = tc.localKey, tc.localKey
			creds := map[string]string{}
			if tc.incomingKey != "" {
				creds[txtKey], creds[ocrKey] = tc.incomingKey, tc.incomingKey
			}
			data := fullBackup(incoming, creds)
			sel := config.BackupSelection{Sections: config.BackupKeyGroups}
			msg, err := a.commitSettingsBackup(t.Context(), data, sel, nil)
			if tc.conflict {
				var conflict serviceConflicts
				if !errors.As(err, &conflict) || !slices.Contains(conflict.ids, txt.ID) || !slices.Contains(conflict.ids, ocr.ID) || len(store.writes) != 0 {
					t.Fatalf("expected both accounts to wait for a decision, got %v", err)
				}
				conflict.replace = tc.replace
				msg, err = a.commitSettingsBackup(t.Context(), data, sel, &conflict)
			}
			if err != nil {
				t.Fatal(err)
			}
			want, key := local, tc.localKey
			if tc.replace {
				want, key = incoming, tc.incomingKey
			}
			if a.cfg.Services.Find(txt.ID).Plugin != want.Services.Find(txt.ID).Plugin || a.cfg.OCR.Services[0].Plugin != want.OCR.Services[0].Plugin ||
				store.values[txtKey] != key || store.values[ocrKey] != key {
				t.Fatal("restore split settings from credentials or chose the wrong account")
			}
			if strings.Contains(msg, "重新导入插件") != (tc.replace && tc.incoming == other) ||
				strings.Contains(msg, "待配置") != (tc.replace && tc.incoming == p && key == "") {
				t.Fatalf("unexpected restore summary: %s", msg)
			}
		})
	}
}

// Relinking a settings-only backup used to reactivate a translator without
// its required key. An unreadable key must abort the change instead.
func TestPluginRelinkCredentials(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, store := ocrApp(t)
	p := testPlugin(t, `export function translate(){} export function ocr(){}`)
	cfg := config.Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	txt := &cfg.Services[len(cfg.Services)-1]
	txt.Enabled = true
	ocr := cfg.OCR.Services[0]
	cfg.OCR.Engine = ocr.ID
	sel := config.BackupSelection{Sections: config.BackupKeyGroups}
	if _, err := a.commitSettingsBackup(t.Context(), fullBackup(cfg, nil), sel, nil); err != nil {
		t.Fatal(err)
	}
	if !a.cfg.Services.IsEnabled(txt.ID) || a.cfg.OCR.Engine == ocr.ID {
		t.Fatal("restore lost the translation preference or selected a missing OCR service")
	}
	store.failRead = txt.CredentialName("apiKey")
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{}); err == nil || plugin.Lookup(p.Prefix()) != nil || !a.cfg.Services.IsEnabled(txt.ID) {
		t.Fatal("keyring failure changed the installation or saved preference")
	}
	store.failRead = ""
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{}); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Services.IsEnabled(txt.ID) || !saved.Services.KnowsService(txt.ID) || a.cfg.Services.IsEnabled(txt.ID) {
		t.Fatal("incomplete translator was reactivated", err)
	}
}

// Before publication the old manifest can still consider both accounts
// complete, even though the update adds a required field.
func TestPluginUpdateRequiresNewCredential(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, store := ocrApp(t)
	next := testPlugin(t, `export function translate(){} export function ocr(){}`)
	old := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: next.Manifest}
	old.Settings = nil
	a.cfg.ChangePlugin(old.Prefix(), old, "")
	plugin.Publish(old.Prefix(), old, "")
	txt := &a.cfg.Services[len(a.cfg.Services)-1]
	txt.Enabled = true
	ocr := a.cfg.OCR.Services[0]
	a.cfg.OCR.Engine = ocr.ID
	if err := a.changePlugin(next.Prefix(), next, plugin.NetworkEdit{}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Services.IsEnabled(txt.ID) || a.cfg.OCR.Engine != config.Default().OCR.Engine {
		t.Fatal("the old manifest kept incomplete services active")
	}
	if _, ok := a.cfg.OCR.Find(ocr.ID); !ok || a.cfg.Services.Find(txt.ID) == nil || len(store.writes) != 0 {
		t.Fatal("upgrade removed an account or changed credentials")
	}
}

// A preferences-only import and its local undo used to reset an OCR plugin
// selected on this device with ask-on-use network access.
func TestPluginOCRBackupSelection(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, _ := ocrApp(t)
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.reader", Name: "Reader", Version: "1", Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}},
	}}
	p.Permissions.Network = []string{"example.com"}
	a.cfg.ChangePlugin(p.Prefix(), p, "")
	plugin.Publish(p.Prefix(), p, "")
	id := a.cfg.OCR.Services[0].ID
	a.cfg.OCR.Engine = id
	check := func(want string) {
		t.Helper()
		saved, err := config.Load(a.cfgPath)
		if err != nil || saved.OCR.Engine != want || a.settings().OCR.Engine != want {
			t.Fatalf("engine on disk %q, in memory %q, want %q: %v", saved.OCR.Engine, a.settings().OCR.Engine, want, err)
		}
	}

	incoming := config.Default()
	incoming.Appearance.Theme = config.ThemeDark
	selection := config.BackupSelection{Sections: config.BackupPreferences, KeepHotkeys: true}
	if _, err := a.restoreSettingsBackup(t.Context(), fullBackup(incoming, nil), selection); err != nil {
		t.Fatal(err)
	}
	check(id)

	// An explicit portable selection still requires a local grant.
	incoming.OCR = a.settings().OCR
	selection = config.BackupSelection{Sections: config.BackupOCR}
	if _, err := a.restoreSettingsBackup(t.Context(), fullBackup(incoming, nil), selection); err != nil {
		t.Fatal(err)
	}
	check(config.Default().OCR.Engine)
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	check(id)
}

// An archive can be staged successfully even when the settings write fails.
// Neither an update nor an uninstall may break the previous accounts then.
func TestPluginUpdateRollback(t *testing.T) {
	t.Cleanup(plugin.Close)
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	ring := &serviceTestKeyring{values: map[string]string{}}
	a := &application{cfg: config.Default(), cfgPath: path, keys: ring, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	old := testPlugin(t, `export function translate(_,ctx){return ctx.settings.apiKey} export function ocr(){return "sample"}`)
	update := testPlugin(t, `export function translate(){return "updated"} export function ocr(){return "sample"}`)
	if err := a.changePlugin(old.Prefix(), old, plugin.NetworkEdit{Value: "example.com"}); err != nil {
		t.Fatal(err)
	}
	cfg := a.settings()
	s := cfg.Services[len(cfg.Services)-1]
	key := s.CredentialName("apiKey")
	ring.values[key] = "original"
	a.cfgPath = filepath.Join(dir, "plugins")
	// A failed permission save must not revoke access or cancel live requests.
	ctx, stop := plugin.Watch(t.Context(), s.ID)
	defer stop()
	grant := cfg.PluginInstallation(old.Prefix())
	if err := a.savePluginNetwork(old, plugin.NetworkEdit{Original: grant.Network}); err == nil ||
		!old.NetworkAllowed() || ctx.Err() != nil || a.settings().PluginInstallation(old.Prefix()) != grant {
		t.Fatal("failed save changed permissions")
	}
	for _, p := range []*plugin.Package{update, nil} {
		if err := a.changePlugin(old.Prefix(), p, plugin.NetworkEdit{}); err == nil {
			t.Fatal("expected save error")
		}
		if plugin.Lookup(s.ID) != old || ring.values[key] != "original" || a.settings().Services.Find(s.ID) == nil {
			t.Fatal("active account damaged")
		}
	}
	plugin.Close()
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	loadPlugins(dir, &cfg)
	result, err := cfg.Services.Find(s.ID).Plugin.Run(t.Context(), "translate", nil, map[string]string{"apiKey": ring.values[key]}, nil)
	if err != nil || result.Text != "original" {
		t.Fatal(result, err)
	}
}

// A permission edit must never revive a deleted account or release restored
// credentials to an installed archive with a different fingerprint.
func TestPluginNetworkKeepsAccounts(t *testing.T) {
	t.Cleanup(plugin.Close)
	dir := t.TempDir()
	ring := &serviceTestKeyring{values: map[string]string{}}
	a := &application{cfg: config.Default(), cfgPath: filepath.Join(dir, "settings.json"), keys: ring, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	p := testPlugin(t, `export function translate(){return "one"} export function ocr(){return "one"}`)
	old := testPlugin(t, `export function translate(){return "old"} export function ocr(){return "old"}`)
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{Value: "example.com"}); err != nil {
		t.Fatal(err)
	}
	cfg := a.settings().Clone()
	s := &cfg.Services[len(cfg.Services)-1]
	s.Plugin = old.Bind("")
	key := s.CredentialName("apiKey")
	ring.values[key] = "previous"
	cfg.OCR.Services = nil
	if err := a.saveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	edit := plugin.NetworkEdit{Original: cfg.PluginInstallation(p.Prefix()).Network, Value: "changed.example"}
	if err := a.savePluginNetwork(old, edit); err == nil {
		t.Fatal("accepted stale dialog")
	}
	if err := a.savePluginNetwork(p, edit); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(a.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Plugins[0].Network != "https://changed.example" || len(loaded.OCR.Services) != 0 || ring.values[key] != "previous" || loaded.Services.Find(s.ID).Plugin != s.Plugin || loaded.Services.Find(s.ID).Supported() {
		t.Fatal("grant edit relinked a restored account or recreated a service")
	}
}

// Saving a permissions draft used to remove a permanent approval made while
// the editor was open. Only the explicitly removed destination should go.
func TestPluginNetworkConcurrentEdit(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, _ := ocrApp(t)
	p := testPlugin(t, `export function translate(){} export function ocr(){}`)
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{Value: "old.example"}); err != nil {
		t.Fatal(err)
	}
	edit := plugin.NetworkEdit{Original: a.cfg.PluginInstallation(p.Prefix()).Network, Value: "https://new.example/v1"}
	if ok, err := a.rememberPluginOrigin(t.Context(), p, "https://download.example"); !ok || err != nil {
		t.Fatal(err)
	}
	if err := a.savePluginNetwork(p, edit); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(a.cfgPath)
	if err != nil || cfg.PluginInstallation(p.Prefix()).Network != "https://download.example, https://new.example" {
		t.Fatal(cfg.Plugins, err)
	}
}

// Restore and undo share this transaction with ordinary edits. A credential
// change can invalidate a job even when its entire settings row stays equal.
func TestPluginCredentialCommitCancelsOnlyOwner(t *testing.T) {
	p := testPlugin(t, `export function translate(){} export function ocr(){}`)
	cfg := config.Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	txt := cfg.Services[len(cfg.Services)-1]
	ocr := cfg.OCR.Services[0]
	name := txt.CredentialName("apiKey")
	ring := &serviceTestKeyring{values: map[string]string{name: "old"}}
	a := &application{keys: ring}
	original := ring.Snapshot([]string{name})
	edit := map[string]string{name: "new"}
	ctx, stop := plugin.Watch(t.Context(), txt.ID)
	defer stop()
	other, end := plugin.Watch(t.Context(), ocr.ID)
	defer end()
	err := a.writeCredentials(original, edit, func() error { return context.Canceled })
	if err == nil || ctx.Err() != nil || ring.values[name] != "old" {
		t.Fatal("failed commit invalidated active request")
	}
	err = a.writeCredentials(original, edit, func() error { return nil })
	if err != nil || ctx.Err() != context.Canceled || other.Err() != nil {
		t.Fatal(err, ctx.Err(), other.Err())
	}
}

// A queued selection from before a permission change must not re-enable
// screenshot uploads to the newly approved destinations.
func TestPluginOCRRejectsStaleNetworkSelection(t *testing.T) {
	t.Cleanup(plugin.Close)
	ring := &serviceTestKeyring{values: map[string]string{}}
	a := &application{cfg: config.Default(), cfgPath: filepath.Join(t.TempDir(), "settings.json"), keys: ring, bubbles: bubble.NewManager(nil, bubble.Actions{})}
	p := testPlugin(t, `export function translate(){} export function ocr(){return "ok"}`)
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{Value: "one.example"}); err != nil {
		t.Fatal(err)
	}
	selected := a.settings().Clone()
	s := selected.OCR.Services[0]
	ring.values[s.CredentialName("apiKey")] = "test"
	selected.OCR.Engine = s.ID
	if err := a.updateSettings(selected); err != nil {
		t.Fatal(err)
	}
	if err := a.savePluginNetwork(p, plugin.NetworkEdit{Original: a.cfg.PluginInstallation(p.Prefix()).Network, Value: "two.example"}); err != nil {
		t.Fatal(err)
	}
	if a.settings().OCR.Engine != s.ID {
		t.Fatal("editing permissions disabled OCR")
	}
	off := a.settings().Clone()
	off.OCR.Engine = config.Default().OCR.Engine
	if err := a.updateSettings(off); err != nil {
		t.Fatal(err)
	}
	if err := a.updateSettings(selected); err == nil || a.settings().OCR.Engine == s.ID {
		t.Fatal("stale selection re-enabled OCR after a permission change")
	}
	current := a.settings().Clone()
	current.OCR.Engine = s.ID
	if err := a.updateSettings(current); err != nil || a.settings().OCR.Engine != s.ID {
		t.Fatal("fresh selection failed", err)
	}
}

// Model changes used to drop saved credentials and disable the selected plugin.
func TestPluginOCRCredentialChange(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, ring := ocrApp(t)
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.reader", Name: "Reader", Version: "1.0", Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}},
		Settings: map[string]plugin.Field{
			"token": {Type: "secret", Label: "Token", Required: true},
			"extra": {Type: "secret", Label: "Extra"},
			"model": {Type: "text", Label: "Model", Default: ""},
		},
	}}
	a.cfg.ChangePlugin(p.Prefix(), p, "")
	plugin.Publish(p.Prefix(), p, "")
	s := a.cfg.OCR.Services[0]
	a.cfg.OCR.Engine = s.ID
	required, optional := s.CredentialName("token"), s.CredentialName("extra")
	ring.values[required], ring.values[optional] = "old", "extra"
	s.Plugin = s.Plugin.WithValues(plugin.Encode(map[string]string{"model": "new"}))
	edit := settings.OCREdit{Service: s}
	creds, err := a.ocrCredentials(t.Context(), edit)
	if err != nil || creds["token"] != "old" || creds["extra"] != "extra" {
		t.Fatalf("draft lost credentials: %v", err)
	}
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != s.ID || ring.values[required] != "old" || ring.values[optional] != "extra" {
		t.Fatal("model change reset account")
	}
	edit.Credentials = map[string]string{"token": "replacement"}
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != s.ID || ring.values[required] != "replacement" || ring.values[optional] != "extra" {
		t.Fatal("key rotation reset account")
	}
	// The editor uses local field names, even for encoded plugin keys.
	edit.Credentials = nil
	edit.Cleared = map[string]bool{"extra": true}
	creds, err = a.ocrCredentials(t.Context(), edit)
	if err != nil || creds["extra"] != "" || creds["token"] != "replacement" {
		t.Fatal("plugin draft retained a cleared credential or lost another", err)
	}
	if err := a.saveOCR(edit); err != nil || a.cfg.OCR.Engine != s.ID || ring.values[required] != "replacement" || ring.values[optional] != "" {
		t.Fatal("optional plugin key removal affected the account", err)
	}
}

// Saving a URL or testing an OCR draft used to silently grant its origin.
// Only an actual request should prompt, even for a familiar field name.
func TestPluginEditedEndpoints(t *testing.T) {
	t.Cleanup(plugin.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	a, ring := ocrApp(t)
	p := testPlugin(t, `export function translate(){return "ok"}
 export async function ocr(_,ctx){return (await ctx.http.get(ctx.settings.apiBaseUrl)).text}`)
	p.Settings["apiBaseUrl"] = plugin.Field{Type: "text", Label: "API 地址", Default: ""}
	prefix := p.Prefix()
	if err := a.changePlugin(prefix, p, plugin.NetworkEdit{}); err != nil {
		t.Fatal(err)
	}
	s := a.cfg.Services[len(a.cfg.Services)-1]
	o := a.cfg.OCR.Services[0]
	ring.values[o.CredentialName("apiKey")] = "original"
	a.cfg.OCR.Engine = o.ID
	v := plugin.Encode(map[string]string{"apiBaseUrl": "https://api.example/v1"})
	if _, err := (ConfigSvc{a}).SaveService(s.ID, settings.ServiceChanges{PluginValues: &v}); err != nil {
		t.Fatal(err)
	}
	if p.NetworkAllowed() || a.cfg.PluginInstallation(prefix).Network != "" {
		t.Fatal("translation URL became a permission")
	}
	o.Plugin = o.Plugin.WithValues(plugin.Encode(map[string]string{"apiBaseUrl": server.URL + "/ocr"}))
	prompted := make(chan string, 1)
	plugin.SetNetworkPrompt(func(_ context.Context, _ *plugin.Package, origin string) (bool, error) {
		prompted <- origin
		return true, nil
	})
	if err := a.testOCR(t.Context(), settings.OCREdit{Service: o}); err != nil {
		t.Fatal(err)
	}
	select {
	case origin := <-prompted:
		if origin != server.URL {
			t.Fatal(origin)
		}
	default:
		t.Fatal("draft URL bypassed the permission prompt")
	}
	if err := a.saveOCR(settings.OCREdit{Service: o}); err != nil {
		t.Fatal(err)
	}
	if p.NetworkAllowed() || a.cfg.PluginInstallation(prefix).Network != "" || a.cfg.OCR.Engine != o.ID || ring.values[o.CredentialName("apiKey")] != "original" {
		t.Fatal("saving OCR persisted a one-time grant or changed activation or credentials")
	}
	if err := a.savePluginNetwork(p, plugin.NetworkEdit{Value: "api.example, http://localhost:1188"}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := plugin.Watch(t.Context(), o.ID)
	defer stop()
	edit := plugin.NetworkEdit{Original: a.cfg.PluginInstallation(prefix).Network, Value: "https://api.example/v1, http://localhost:1188/translate"}
	if err := a.savePluginNetwork(p, edit); err != nil {
		t.Fatal(err)
	}
	o.Name = "new"
	if err := a.saveOCR(settings.OCREdit{Service: o}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("reordering or renaming canceled the job")
	}
	edit.Value = "api.example"
	if err := a.savePluginNetwork(p, edit); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || a.cfg.OCR.Engine != o.ID {
		t.Fatal("revocation should retire the call and preserve selection")
	}
}

// Mixed rules must survive an update and restart. Removing the global
// wildcard must preserve named hosts and subdomains without retyping them.
func TestPluginWildcardLifecycle(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, _ := ocrApp(t)
	p := testPlugin(t, `export function translate(){return "ok"} export function ocr(){return "ok"}`)
	prefix := p.Prefix()
	for _, grant := range []string{"*", "api.example, *", "*.example.com"} {
		if err := a.changePlugin(prefix, p, plugin.NetworkEdit{Value: grant}); err == nil {
			t.Fatal("installer granted wildcard", grant)
		}
	}
	if err := a.changePlugin(prefix, p, plugin.NetworkEdit{Value: "api.example"}); err != nil {
		t.Fatal(err)
	}
	const named = "https://*.example.com, https://api.example"
	const all = "*, " + named
	if err := a.savePluginNetwork(p, plugin.NetworkEdit{Original: "https://api.example", Value: "api.example, *.example.com, *"}); err != nil {
		t.Fatal(err)
	}
	next := testPlugin(t, `export function translate(){return "new"} export function ocr(){return "new"}`)
	if err := a.changePlugin(prefix, next, plugin.NetworkEdit{Original: all, Value: all + ", *.new.example"}); err == nil {
		t.Fatal("update introduced a new wildcard")
	}
	if err := a.changePlugin(prefix, next, plugin.NetworkEdit{Original: all, Value: all}); err != nil {
		t.Fatal(err)
	}
	plugin.Close()
	cfg, err := config.Load(a.cfgPath)
	if err != nil || cfg.PluginInstallation(prefix).Network != all {
		t.Fatal(cfg.Plugins, err)
	}
	a.cfg = cfg
	loadPlugins(filepath.Dir(a.cfgPath), &a.cfg)
	loaded := plugin.Lookup(prefix)
	if loaded == nil || !loaded.NetworkAllowed() {
		t.Fatal("wildcard lost after restart")
	}
	if err := a.savePluginNetwork(loaded, plugin.NetworkEdit{Original: all, Value: named}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.PluginInstallation(prefix).Network != named {
		t.Fatal("removing wildcard changed other permissions")
	}
	if err := a.savePluginNetwork(loaded, plugin.NetworkEdit{Original: named}); err != nil {
		t.Fatal(err)
	}
	if loaded.NetworkAllowed() || a.cfg.PluginInstallation(prefix).Network != "" {
		t.Fatal("wildcard survived revocation")
	}
}

// Saving a prompted origin must survive restart and must not replace grants
// made while the question was open. A stale package cannot receive consent.
func TestRememberPluginOrigin(t *testing.T) {
	t.Cleanup(plugin.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") != "sample" {
			t.Error("probe lost the saved credential")
		}
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	a, ring := ocrApp(t)
	code := `export function translate(){return "a"}
export async function ocr(_,ctx){return (await ctx.http.get("` + server.URL + `/read",{headers:{"X-Key":ctx.settings.apiKey}})).text}`
	p := testPlugin(t, code)
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{Value: "one.example"}); err != nil {
		t.Fatal(err)
	}
	current := a.cfg.OCR.Services[0]
	ring.values[current.CredentialName("apiKey")] = "sample"
	a.cfg.OCR.Engine = current.ID
	plugin.SetNetworkPrompt(a.rememberPluginOrigin)
	if err := a.testOCR(t.Context(), settings.OCREdit{Service: current}); err != nil {
		t.Fatal(err)
	}
	other := testPlugin(t, code+"\n// updated")
	if err := a.changePlugin(p.Prefix(), other, plugin.NetworkEdit{Value: a.cfg.PluginInstallation(p.Prefix()).Network}); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != current.ID {
		t.Fatal("confirmed upgrade disabled the service")
	}
	if ok, err := a.rememberPluginOrigin(t.Context(), p, "https://three.example"); ok || err == nil {
		t.Fatal("stale prompt granted access")
	}
	plugin.Close()
	cfg, err := config.Load(a.cfgPath)
	if err != nil || cfg.PluginInstallation(p.Prefix()).Network != server.URL+", https://one.example" {
		t.Fatal(cfg.Plugins, err)
	}
	loadPlugins(filepath.Dir(a.cfgPath), &cfg)
	a.cfg = cfg
	loaded, ok := cfg.OCR.Find(cfg.OCR.Engine)
	if !ok || loaded.ID != current.ID || loaded.Plugin.Data().Digest != other.Digest {
		t.Fatal("restart lost the selected plugin update")
	}
	// No prompt is registered after Close. The reloaded grant must suffice.
	if err := a.testOCR(t.Context(), settings.OCREdit{Service: loaded}); err != nil {
		t.Fatal(err)
	}
}

// A one-time approval on retry used to leave the next chunk permanently blocked.
func TestPluginRetryAcrossChunks(t *testing.T) {
	t.Cleanup(plugin.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	p := testPlugin(t, `export async function translate(_,ctx){
		return (await ctx.http.get("`+server.URL+`/translate?key=private")).text
	}
	export function ocr(){return "ok"}`)
	plugin.Publish(p.Prefix(), p, "")
	cfg := config.Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	s := cfg.Services[len(cfg.Services)-1]
	cfg.Services = cfg.Services.WithEnabled(s.ID)
	keys := testCredentialSnapshot{values: map[string]string{s.CredentialName("apiKey"): "sample"}}
	var questions int
	plugin.SetNetworkPrompt(func(context.Context, *plugin.Package, string) (bool, error) {
		questions++
		return questions > 1, nil
	})
	run := func(only, retryOrigin string) (result translate.Result) {
		req := translate.Request{
			OnlyService: only, RetryOrigin: retryOrigin,
			Text: strings.Repeat("x", 3000), SourceLang: "en", TargetLang: "zh-HANS",
		}
		translate.Run(t.Context(), cfg, keys, nil, req, func(r translate.Result) { result = r })
		return result
	}
	denied := run("", "")
	if denied.DeniedOrigin != server.URL || strings.Contains(denied.Err, "private") {
		t.Fatalf("unexpected denial: %+v", denied)
	}
	result := run(s.ID, denied.DeniedOrigin)
	if result.Err != "" || result.Text != "ok\nok" || questions != 3 {
		t.Fatalf("retry result = %+v, prompts = %d", result, questions)
	}
	if again := run("", denied.DeniedOrigin); again.DeniedOrigin != server.URL || questions != 3 {
		t.Fatalf("automatic run inherited the retry: %+v, prompts = %d", again, questions)
	}
}
