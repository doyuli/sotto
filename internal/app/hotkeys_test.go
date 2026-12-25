package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/hotkey"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
	"sotto/resources"
)

type failingShortcutBackend struct {
	hotkey.Backend
	shortcut string
	err      error
}

func (b failingShortcutBackend) Register(shortcut string, _ func()) error {
	if shortcut == b.shortcut {
		return b.err
	}
	return nil
}

type testShortcutRegistry struct {
	hotkey.Backend
	held map[string]bool
}

func (b testShortcutRegistry) Register(shortcut string, _ func()) error {
	if shortcut == "" || b.held[shortcut] {
		return hotkey.ErrSystemRegistration
	}
	b.held[shortcut] = true
	return nil
}

func (b testShortcutRegistry) Unregister(shortcut string) { delete(b.held, shortcut) }

func TestTranslateReplaceShortcut(t *testing.T) {
	// Recording the selection hotkey must not trigger a read or take its binding.
	cfg := config.Default()
	backend := testShortcutRegistry{held: map[string]bool{}}
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		bubbles: bubble.NewManager(nil, bubble.Actions{}), shortcutBackend: backend}
	if err := a.applyHotkeys(cfg.Hotkeys); err != nil || a.hotkeys["translateReplace"] != "" {
		t.Fatalf("initial hotkeys = %v, err = %v", a.hotkeys, err)
	}
	v := a.settingsController()
	defer v.Dispose()
	v.SetActiveTab(settings.TabHotkeys)
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译并替换快捷键"); err != nil {
		t.Fatal(err)
	}
	a.onShortcut(a.hotkeys["selection"])()
	tt.Frame()
	if !tt.HasText("该组合键已用于划词翻译，请换一个组合键") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	// Quit immediately after recording. The pending binding must survive restart.
	done := make(chan struct{})
	if !v.PrepareQuit(func() { close(done) }) {
		<-done
	}
	const key = "Ctrl+Shift+K"
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Hotkeys.TranslateReplace != key || !backend.held[key] {
		t.Fatalf("saved = %+v, held = %v, err = %v", saved.Hotkeys, backend.held, err)
	}
	if err := a.updateHotkey("translateReplace", ""); err != nil {
		t.Fatal(err)
	}
	saved, err = config.Load(a.cfgPath)
	if err != nil || saved.Hotkeys != cfg.Hotkeys || backend.held[key] || !backend.held[cfg.Hotkeys.Selection] {
		t.Fatalf("cleared = %+v, held = %v, err = %v", saved.Hotkeys, backend.held, err)
	}
}

func TestOCRTextShortcutPersistsIndependently(t *testing.T) {
	// An older config must not allocate a new shortcut or replace screenshot translation.
	cfg := config.Default()
	backend := testShortcutRegistry{held: map[string]bool{}}
	path := filepath.Join(t.TempDir(), "settings.json")
	a := &application{
		cfg: cfg, cfgPath: path, bubbles: bubble.NewManager(nil, bubble.Actions{}), shortcutBackend: backend,
	}
	if err := a.applyHotkeys(cfg.Hotkeys); err != nil {
		t.Fatal(err)
	}
	if a.hotkeys["ocrText"] != "" {
		t.Fatal("recognized-text shortcut registered at startup with defaults")
	}
	if err := a.updateHotkey("ocrText", cfg.Hotkeys.Ocr); err == nil {
		t.Fatal("recognized-text shortcut took the screenshot translation binding")
	}
	const key = "Ctrl+Shift+K"
	if err := a.updateHotkey("ocrText", key); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(path)
	if err != nil || saved.Hotkeys.OcrText != key || !backend.held[key] {
		t.Fatalf("binding = %q, registered = %v, load error = %v", saved.Hotkeys.OcrText, backend.held[key], err)
	}
	if err := a.updateHotkey("ocrText", ""); err != nil {
		t.Fatal(err)
	}
	saved, err = config.Load(path)
	if err != nil || saved.Hotkeys.OcrText != "" || backend.held[key] || saved.Hotkeys.Ocr != cfg.Hotkeys.Ocr || !backend.held[cfg.Hotkeys.Ocr] {
		t.Fatalf("cleared shortcuts = %+v, registrations = %v, load error = %v", saved.Hotkeys, backend.held, err)
	}
}

func TestClearHotkeyReleasesRegistrationAndSurvivesSettingsSave(t *testing.T) {
	// Clearing a field must release the reservation immediately and keep it
	// released across an ordinary settings save and the next startup.
	cfg := config.Default()
	backend := testShortcutRegistry{held: map[string]bool{}}
	a := &application{
		cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		bubbles: bubble.NewManager(nil, bubble.Actions{}), shortcutBackend: backend,
	}
	if err := a.applyHotkeys(cfg.Hotkeys); err != nil {
		t.Fatal(err)
	}
	key := cfg.Hotkeys.Selection
	if err := backend.Register(key, nil); err == nil {
		t.Fatal("selection shortcut was not reserved at startup")
	}
	if err := a.updateHotkey("selection", ""); err != nil {
		t.Fatal(err)
	}
	if err := backend.Register(key, nil); err != nil {
		t.Fatalf("old shortcut is still reserved: %v", err)
	}
	if !backend.held[cfg.Hotkeys.Panel] {
		t.Fatal("clearing selection released the panel shortcut")
	}
	item := mygo.NewMenu(a.trayTranslationItems()).ItemByID("selection")
	if item == nil || item.Label != "划词翻译（快捷键未绑定）" || item.Accelerator != "" {
		t.Fatalf("tray selection item = %+v", item)
	}
	cfg.Translation.TargetLanguage = "ja"
	if err := a.updateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Hotkeys.Selection != "" || saved.Translation.TargetLanguage != "ja" {
		t.Fatalf("saved shortcut = %q, language = %q, error = %v", saved.Hotkeys.Selection, saved.Translation.TargetLanguage, err)
	}
	backend = testShortcutRegistry{held: map[string]bool{key: true}}
	restarted := &application{
		cfg: saved, cfgPath: a.cfgPath, bubbles: bubble.NewManager(nil, bubble.Actions{}), shortcutBackend: backend,
	}
	if err := restarted.applyHotkeys(saved.Hotkeys); err != nil {
		t.Fatalf("startup tried to register an unbound action: %v", err)
	}
	backend.Unregister(key)
	if err := restarted.updateHotkey("selection", key); err != nil || !backend.held[key] || restarted.settings().Hotkeys.Selection != key {
		t.Fatalf("could not rebind selection: held = %v, error = %v", backend.held, err)
	}
}

func TestClearHotkeyKeepsRegistrationOnSaveFailure(t *testing.T) {
	// Clearing must wait for a successful write before releasing the old key.
	cfg := config.Default()
	backend := testShortcutRegistry{held: map[string]bool{}}
	a := &application{
		cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "missing", "settings.json"), shortcutBackend: backend,
	}
	if err := a.applyHotkeys(cfg.Hotkeys); err != nil {
		t.Fatal(err)
	}
	if err := a.updateHotkey("panel", ""); err == nil || a.settings().Hotkeys.Panel != cfg.Hotkeys.Panel || !backend.held[cfg.Hotkeys.Panel] {
		t.Fatalf("failed clear changed the panel binding: config = %q, held = %v, error = %v", a.settings().Hotkeys.Panel, backend.held, err)
	}
}

func TestHotkeyRegistrationFailureShowsOnlyUserMessage(t *testing.T) {
	// MyGo's error used to appear after the Chinese hint in settings and startup notifications.
	cfg := config.Default()
	cfg.Hotkeys.Panel = "Ctrl+K"
	values := canonicalHotkeys(cfg.Hotkeys)
	for _, tc := range []struct{ action, label string }{
		{"panel", "翻译面板"},
		{"minimalTranslation", "简约翻译模式"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			accel := values.Get(tc.action)
			a := &application{cfg: cfg, shortcutBackend: failingShortcutBackend{
				shortcut: accel,
				err:      fmt.Errorf("%w: mygo: cannot register %q: hotkey is already registered", hotkey.ErrSystemRegistration, accel),
			}}
			const message = "系统无法注册该组合键，可能已被占用，请更换组合键"
			if err := a.applyHotkeys(cfg.Hotkeys); err == nil || err.Error() != tc.label+"快捷键 "+accel+"："+message {
				t.Fatalf("startup notification = %v", err)
			}
			if got := a.shortcutErrors()[tc.action]; got != message {
				t.Fatalf("inactive shortcut message = %q", got)
			}
			if err := a.updateHotkey(tc.action, accel); err == nil || err.Error() != message {
				t.Fatalf("retry message = %v", err)
			}
		})
	}
}

func TestTrayAdvertisesOnlyRegisteredSelectionShortcut(t *testing.T) {
	// A failed registration should show its status without navigating away
	// from an open settings tab or advertising the dead shortcut.
	cfg := config.Default()
	cfg.Hotkeys.Selection = "Ctrl+Shift+D"
	key := canonicalHotkeys(cfg.Hotkeys).Selection
	a := &application{cfg: cfg, shortcutBackend: failingShortcutBackend{
		shortcut: key, err: hotkey.ErrSystemRegistration,
	}}
	if err := a.applyHotkeys(cfg.Hotkeys); err == nil {
		t.Fatal("expected selection registration failure")
	}
	item := mygo.NewMenu(a.trayTranslationItems()).ItemByID("selection")
	if item == nil || item.Label != "划词翻译（快捷键未生效）" || item.Accelerator != "" || item.IsEnabled() || item.Click != nil {
		t.Fatalf("unregistered shortcut should be a status hint: %+v", item)
	}
	a.shortcutBackend = failingShortcutBackend{}
	if err := a.applyHotkeys(cfg.Hotkeys); err != nil {
		t.Fatal(err)
	}
	item = mygo.NewMenu(a.trayTranslationItems()).ItemByID("selection")
	if item == nil || item.Accelerator != key || item.IsEnabled() || item.Click != nil {
		t.Fatalf("registered shortcut should be a hint: %+v", item)
	}
}

func TestMinimalTranslationToggleSurvivesQueuedSettingsSave(t *testing.T) {
	// A general settings snapshot taken before the shortcut must not undo it.
	cfg := config.Default()
	accel := canonicalHotkeys(cfg.Hotkeys).MinimalTranslation
	a := &application{
		cfg:     cfg,
		cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		bubbles: bubble.NewManager(nil, bubble.Actions{}),
		hotkeys: map[string]string{"minimalTranslation": accel},
	}
	stale := cfg
	stale.Translation.TargetLanguage = "ja"
	// A stale form must not replace any independently registered accelerator.
	stale.Hotkeys.Panel = "Ctrl+Shift+P"
	if item := mygo.NewMenu(a.trayTranslationItems()).ItemByID("minimalTranslation"); item == nil || item.IsChecked() {
		t.Fatal("tray should offer the unchecked mode before the toggle")
	}
	synctest.Test(t, func(t *testing.T) {
		a.onShortcut(accel)()
		synctest.Wait()
	})
	if err := a.updateSettings(stale); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || !saved.Translation.IsMinimal() || saved.Translation.TargetLanguage != "ja" || saved.Hotkeys != cfg.Hotkeys || !a.settings().Translation.IsMinimal() {
		t.Fatalf("saved mode=%v language=%s err=%v", saved.Translation.IsMinimal(), saved.Translation.TargetLanguage, err)
	}
	item := mygo.NewMenu(a.trayTranslationItems()).ItemByID("minimalTranslation")
	if item == nil || !item.IsChecked() || !bytes.Equal(a.trayOptions().Icon, resources.TrayOutline) {
		t.Fatal("tray did not show the committed mode")
	}
	synctest.Test(t, func(t *testing.T) {
		item.Click(item, nil)
		synctest.Wait()
	})
	item = mygo.NewMenu(a.trayTranslationItems()).ItemByID("minimalTranslation")
	if item == nil || item.IsChecked() || !bytes.Equal(a.trayOptions().Icon, resources.TrayFilled) {
		t.Fatal("tray did not return to bubble mode")
	}
}

func TestSettingsViewReceivesModeToggleBeforeWindowCreation(t *testing.T) {
	// A toggle during native window creation used to miss the new settings view.
	a := &application{
		cfg:     config.Default(),
		cfgPath: filepath.Join(t.TempDir(), "settings.json"),
		keys:    &serviceTestKeyring{},
		bubbles: bubble.NewManager(nil, bubble.Actions{}),
	}
	view := a.settingsController()
	defer view.Dispose()

	if enabled, err := a.updateMinimalTranslation(func(current bool) bool { return !current }); err != nil || !enabled {
		t.Fatalf("toggle enabled=%v err=%v", enabled, err)
	}
	tt := ui.NewTester(view.Render, 780, 600)
	sw, found := tt.AccessByRole(ui.RoleSwitch, "切换简约翻译模式")
	if !found || !sw.Checked {
		t.Fatalf("first frame did not show the enabled mode: found=%v checked=%v", found, sw.Checked)
	}
}

func TestMinimalTranslationToggleKeepsModeOnSaveFailure(t *testing.T) {
	// A failed write must leave the active mode at its previous value.
	cfg := config.Default()
	cfg.Translation.SetMinimal(true)
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "missing", "settings.json")}
	enabled, err := a.updateMinimalTranslation(func(current bool) bool { return !current })
	if err == nil || !enabled || !a.settings().Translation.IsMinimal() {
		t.Fatalf("toggle enabled=%v err=%v, active mode=%v", enabled, err, a.settings().Translation.IsMinimal())
	}
}

func TestHotkeyCommitKeepsOldBindingOnFailure(t *testing.T) {
	for _, diskFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "registration", true: "persistence"}[diskFailure], func(t *testing.T) {
			old := map[string]string{"panel": "Ctrl+A", "ocr": "Ctrl+S"}
			desired := map[string]string{"panel": "Ctrl+B", "ocr": "Ctrl+T"}
			held := map[string]bool{"Ctrl+A": true, "Ctrl+S": true}
			published := false
			failure := errors.New("failed")
			err := commitHotkeys(old, desired, func(s string) error {
				if !held["Ctrl+A"] || !held["Ctrl+S"] {
					t.Fatal("released working shortcuts before commit")
				}
				if !diskFailure && s == "Ctrl+T" {
					return failure
				}
				held[s] = true
				return nil
			}, func(s string) { delete(held, s) }, func() error {
				if diskFailure {
					return failure
				}
				t.Fatal("persisted a failed registration")
				return nil
			}, func(map[string]string) { published = true })
			if !errors.Is(err, failure) || published || len(held) != 2 || !held["Ctrl+A"] || !held["Ctrl+S"] {
				t.Fatalf("error=%v held=%v published=%v", err, held, published)
			}
		})
	}
}

func TestHotkeyCommitSwapsWithoutReregistering(t *testing.T) {
	old := map[string]string{"panel": "Ctrl+A", "ocr": "Ctrl+S"}
	desired := map[string]string{"panel": "Ctrl+S", "ocr": "Ctrl+A"}
	var active map[string]string
	persisted := false
	err := commitHotkeys(old, desired, func(string) error { t.Fatal("re-registered an existing binding"); return nil }, func(string) { t.Fatal("released a reused binding") }, func() error { persisted = true; return nil }, func(next map[string]string) {
		if !persisted {
			t.Fatal("published before persistence")
		}
		active = next
	})
	if err != nil || !maps.Equal(active, desired) {
		t.Fatalf("active=%v err=%v", active, err)
	}
}

func TestHotkeyCommitReleasesOnlyObsoleteBindingsAfterPublish(t *testing.T) {
	old := map[string]string{"panel": "Ctrl+A", "ocr": "Ctrl+S"}
	desired := map[string]string{"panel": "Ctrl+B", "ocr": "Ctrl+S"}
	published := false
	var registered, removed string
	err := commitHotkeys(old, desired, func(s string) error { registered = s; return nil }, func(s string) {
		if !published {
			t.Fatal("released before publish")
		}
		removed = s
	}, func() error { return nil }, func(map[string]string) { published = true })
	if err != nil || registered != "Ctrl+B" || removed != "Ctrl+A" {
		t.Fatalf("registered=%s removed=%s err=%v", registered, removed, err)
	}
}

// Re-entering capture used to cancel the task that owns the user's edits.
func TestCaptureIgnoresRepeatedShortcuts(t *testing.T) {
	a := &application{cfg: config.Default(), hotkeys: map[string]string{
		"screenshot": "F1", "ocr": "F2", bubble.TriggerOCRText: "F3",
	}}
	for action := range a.hotkeys {
		task := a.beginEntry(action)
		for _, key := range []string{"F1", "F1", "F2", "F3"} {
			a.onShortcut(key)()
			if !task.Valid() || !a.entry.capturing() {
				t.Fatalf("%s interrupted %s", key, action)
			}
		}
		task.Cancel()
		if a.entry.capturing() {
			t.Fatal("canceled capture blocked the next shortcut")
		}
	}
}

// Background OCR must not block new captures or unlock another task's editor.
func TestCaptureEndsBeforeOutput(t *testing.T) {
	a := &application{cfg: config.Default()}
	first := a.beginEntry("ocr")
	finishCapture(first)
	if a.entry.capturing() || !first.Valid() {
		t.Fatal("output still owns capture or was canceled")
	}
	second := a.beginEntry("screenshot")
	defer second.Cancel()
	finishCapture(first)
	if !a.entry.capturing() {
		t.Fatal("stale completion unlocked the new editor")
	}
}
