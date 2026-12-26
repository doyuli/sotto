package app

import (
	"archive/zip"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
)

func testPlugin(t *testing.T, code string) *plugin.Package {
	t.Helper()
	name := filepath.Join(t.TempDir(), "sample.sottoplugin")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for filename, content := range map[string]string{
		"manifest.json": `{"id":"test.local","name":"Demo","version":"1.0.0","apiVersion":1,"capabilities":["translate","ocr"],"settings":{"apiKey":{"type":"secret","label":"Key","required":true},"model":{"type":"text","label":"模型"}}}`,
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
	must(a.changePlugin(prefix, pack, "api.example.com"))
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
	must(a.changePlugin(prefix, pack, "api.example.com"))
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
	if loaded.Services.Find(s.ID) == nil || loaded.Services.Find(s.ID).Plugin.Data().Values != values || loaded.OCR.Engine != o.ID || len(loaded.PluginGrants) != 1 {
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
		if len(restored.Settings.PluginGrants) != 0 || password == "" && len(restored.Credentials) != 0 {
			t.Fatal("portable backup includes local trust or secrets")
		}
	}
	must(a.changePlugin(prefix, nil, ""))
	if a.settings().Services.Find(s.ID) != nil || a.settings().OCR.Engine == o.ID || ring.values[key] != "" || ring.values[o.CredentialName("apiKey")] != "" {
		t.Fatal("uninstall incomplete")
	}
	_, err = a.commitSettingsBackup(ctx, restored, config.BackupSelection{Sections: config.BackupKeyGroups}, nil)
	must(err)
	cfg = a.settings()
	if cfg.Services.Find(s.ID) == nil || !cfg.Services.Find(s.ID).PluginMissing() || cfg.OCR.Engine == o.ID || ring.values[key] != "text-secret" || slices.Contains(cfg.Services.ActiveIDs(), s.ID) {
		t.Fatal("missing plugin restore")
	}
	wrong := testPlugin(t, code+"\n// changed")
	plugin.Publish(prefix, wrong, "")
	if cfg.Services.Find(s.ID).Supported() || translate.Test(ctx, s.ID, cfg, ring.Snapshot([]string{key})) == nil {
		t.Fatal("mismatched package obtained credentials")
	}
	plugin.Close()
	must(a.changePlugin(prefix, pack, ""))
	if got := run(s.ID, "test"); got[s.ID] != "model:text-secrettest" {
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
	if err := a.changePlugin(old.Prefix(), old, "example.com"); err != nil {
		t.Fatal(err)
	}
	cfg := a.settings()
	s := cfg.Services[len(cfg.Services)-1]
	key := s.CredentialName("apiKey")
	ring.values[key] = "original"
	a.cfgPath = filepath.Join(dir, "plugins")
	for _, p := range []*plugin.Package{update, nil} {
		if err := a.changePlugin(old.Prefix(), p, ""); err == nil {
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
	if err := a.changePlugin(p.Prefix(), p, "example.com"); err != nil {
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
	if err := a.savePluginNetwork(old, "changed.example"); err == nil {
		t.Fatal("accepted stale dialog")
	}
	if err := a.savePluginNetwork(p, "changed.example"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(a.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PluginGrants[0].Network != "https://changed.example" || len(loaded.OCR.Services) != 0 || ring.values[key] != "previous" || loaded.Services.Find(s.ID).Plugin != s.Plugin || loaded.Services.Find(s.ID).Supported() {
		t.Fatal("grant edit relinked a restored account or recreated a service")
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
	if err := a.changePlugin(p.Prefix(), p, "one.example"); err != nil {
		t.Fatal(err)
	}
	selected := a.settings().Clone()
	s := selected.OCR.Services[0]
	ring.values[s.CredentialName("apiKey")] = "test"
	selected.OCR.Engine = s.ID
	if err := a.updateSettings(selected); err != nil {
		t.Fatal(err)
	}
	if err := a.savePluginNetwork(p, "two.example"); err != nil {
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

// Changing an OCR plugin option used to report an API address change.
// A failed edit must leave the running engine and both secrets intact.
func TestPluginOCRCredentialChange(t *testing.T) {
	t.Cleanup(plugin.Close)
	a, ring := ocrApp(t)
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		ID: "test.reader", Name: "Reader", Version: "1.0", Capabilities: []string{"ocr"},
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
	if err := a.saveOCR(edit); err == nil || !strings.Contains(err.Error(), "插件配置") {
		t.Fatalf("expected plugin credential warning, got %v", err)
	}
	if a.cfg.OCR.Engine != s.ID || ring.values[required] != "old" || ring.values[optional] != "extra" {
		t.Fatal("rejected edit changed activation or stored secrets")
	}
	edit.Credentials = map[string]string{"token": "replacement"}
	if err := a.saveOCR(edit); err != nil {
		t.Fatal(err)
	}
	if a.cfg.OCR.Engine != config.Default().OCR.Engine || ring.values[required] != "replacement" || ring.values[optional] != "" {
		t.Fatal("saved plugin edit did not reset activation and clear omitted secrets")
	}
}
