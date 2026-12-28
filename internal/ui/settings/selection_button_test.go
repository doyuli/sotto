package settings

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSelectionButtonSettingSavesBothValues(t *testing.T) {
	saved := make(chan bool, 2)
	v := NewView(TabSelection, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
		saved <- next.Selection.ShowButton
		return nil
	}})
	defer v.Dispose()
	tester := ui.NewTester(v.Render, 780, 600)
	tester.Frame()
	for _, want := range []bool{true, false} {
		settingsScrollClick(t, tester, "切换划词工具栏", 780, 600)
		select {
		case got := <-saved:
			if got != want {
				t.Fatalf("saved selection button = %t, want %t", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("selection button preference was not saved")
		}
	}
}

func TestClipboardProtectionSettingPersists(t *testing.T) {
	// The preference applies to shortcut reads even when the selection button is off.
	path := filepath.Join(t.TempDir(), "settings.json")
	saved := make(chan error, 1)
	v := NewView(TabSelection, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
		err := config.Save(path, next)
		saved <- err
		return err
	}})
	defer v.Dispose()
	tester := ui.NewTester(v.Render, 660, 600)
	tester.Frame()
	for _, want := range []bool{true, false} {
		settingsScrollClick(t, tester, "切换剪贴板保护", 660, 600)
		select {
		case err := <-saved:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("clipboard preference was not saved")
		}
		got, err := config.Load(path)
		if err != nil || got.Selection.ProtectClipboard != want || got.Selection.ShowButton {
			t.Fatalf("saved protection=%t button=%t, err=%v", got.Selection.ProtectClipboard, got.Selection.ShowButton, err)
		}
	}
}

func TestSelectionToolbarActions(t *testing.T) {
	// Reordering must keep the enabled state with the action, including after collapse.
	cfg := config.Default()
	cfg.Selection.ShowButton = true
	v := NewView(TabSelection, cfg, Actions{SaveSettings: func(next config.Settings) error { cfg = next; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()

	tt.Frame()
	if output := os.Getenv("SOTTO_SETTINGS_PREVIEW"); output != "" {
		if err := os.MkdirAll(output, 0755); err != nil {
			t.Fatal(err)
		}
		writeSettingsPreview(t, tt, filepath.Join(output, "selection.png"))
	}
	click := func(label string) { settingsScrollClick(t, tt, label, 780, 600); drainSettingsTasks(v); tt.Frame() }
	click("切换划词翻译并替换")
	if last, ok := tt.AccessNamed("切换划词翻译"); !ok || !last.Disabled {
		t.Fatal("last action should stay enabled")
	}
	click("切换划词复制")
	from, foundCopy := tt.Find("拖动划词复制")
	to, foundTranslate := tt.Find("拖动划词翻译")
	if !foundCopy || !foundTranslate {
		t.Fatal("missing drag handle")
	}
	x, y := from.X+16, from.Y+from.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y - 8})
	tt.MoveTo(ui.Point{X: x, Y: to.Y + to.H/2})
	tt.Release(ui.Point{X: x, Y: to.Y + to.H/2})
	drainSettingsTasks(v)
	tt.Frame()
	click("切换划词工具栏")
	click("切换划词工具栏")
	if cfg.Selection.Actions[0].ID != config.SelectCopy || !cfg.Selection.Actions[0].Enabled || cfg.Selection.Enabled(config.SelectReplace) {
		t.Fatal(cfg.Selection)
	}
}

func TestSelectionAppPicker(t *testing.T) {
	// A file can also be in the running list. Search should retain selections across both sources.
	cfg := config.Default()
	firstLoad := make(chan struct{})
	loaded := make(chan struct{}, 8)
	v := NewView(TabSelection, cfg, Actions{
		StateChanged: func() { loaded <- struct{}{} },
		SaveSettings: func(next config.Settings) error { cfg = next; return nil },
		SelectionApps: func(source SelectionAppSource) ([]config.SelectionApp, error) {
			if source == AppFiles {
				return []config.SelectionApp{{ID: "editor.exe", Name: "Editor"}, {ID: "com.example.notes", Name: "Notes"}}, nil
			}
			<-firstLoad
			return []config.SelectionApp{{ID: "Editor.exe", Name: "Editor"}, {ID: "browser.exe", Name: "Browser"}, {ID: "viewer.exe"}}, nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 640)
	tt.Frame()
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); tt.Frame() }
	wait := func() {
		t.Helper()
		select {
		case <-loaded:
			tt.Frame()
		case <-time.After(2 * time.Second):
			t.Fatal("picker did not refresh")
		}
	}
	// The first open must show the result on the loader's redraw without another click.
	settingsClick(t, tt, "添加应用")
	loading, visible := tt.AccessNamed("从文件选择…")
	close(firstLoad)
	if !visible || !loading.Disabled {
		t.Fatal("picker did not open in the loading state")
	}
	wait()
	if browser, ok := tt.AccessNamed("Browser"); !ok || browser.Disabled {
		t.Fatal("first load did not show a selectable application")
	}
	// Missing display names fall back to the ID, which used to appear again on hover.
	assertSettingsTooltip(t, tt, "viewer.exe", "")
	assertSettingsTooltip(t, tt, "Browser", "browser.exe")
	click("搜索应用")
	tt.Type("BROW")
	click("Browser")
	click("取消")
	if _, ok := tt.Find("移除Browser"); ok {
		t.Fatal("cancel saved the selection")
	}
	click("添加应用")
	wait()
	if _, ok := tt.Find("Editor"); !ok {
		t.Fatal("reopened picker retained the previous search")
	}
	if output := os.Getenv("SOTTO_SETTINGS_PREVIEW"); output != "" {
		if err := os.MkdirAll(output, 0755); err != nil {
			t.Fatal(err)
		}
		writeSettingsPreview(t, tt, filepath.Join(output, "selection-picker.png"))
	}
	click("搜索应用")
	tt.Type("BROW")
	tt.Frame()
	if _, ok := tt.Find("Editor"); ok {
		t.Fatal("search ignored")
	}
	click("Browser")
	click("从文件选择…")
	wait()
	click("添加")
	drainSettingsTasks(v)
	if len(cfg.Selection.AppFilter.Apps()) != 3 || cfg.Selection.AppFilter.AllowsApp("browser.exe") {
		t.Fatal(cfg.Selection)
	}
	click("移除Browser")
	drainSettingsTasks(v)
	if !cfg.Selection.AppFilter.AllowsApp("browser.exe") {
		t.Fatal("not removed")
	}
	click("选择划词生效范围")
	click("仅在指定应用中启用")
	drainSettingsTasks(v)
	if cfg.Selection.AppFilter.Mode != config.FilterInclude || len(cfg.Selection.AppFilter.Apps()) != 0 {
		t.Fatal(cfg.Selection)
	}
	click("选择划词生效范围")
	click("排除指定应用")
	drainSettingsTasks(v)
	if len(cfg.Selection.AppFilter.Apps()) != 2 {
		t.Fatal(cfg.Selection)
	}
}

func TestDisableSelectionApp(t *testing.T) {
	// Disabling through the toolbar must update the active scope without replacing pending edits.
	app := config.SelectionApp{ID: "com.example.editor", Name: "Editor"}
	for _, mode := range []config.AppFilterMode{config.FilterExclude, config.FilterInclude} {
		cfg := config.Default()
		cfg.Selection.AppFilter.Mode = mode
		cfg.Selection.AppFilter.SetAppListed(app, mode == config.FilterInclude)
		v := NewView(TabSelection, cfg, Actions{SaveSettings: func(next config.Settings) error { cfg = next; return nil }})
		v.changeSetting(func(next *config.Settings) { next.Selection.ProtectClipboard = true })
		v.DisableSelectionApp(app)
		drainSettingsTasks(v)
		v.Dispose()
		if cfg.Selection.AppFilter.AllowsApp(app.ID) || !cfg.Selection.ProtectClipboard || cfg.Selection.AppFilter.Mode != mode {
			t.Fatal(cfg.Selection)
		}
	}
}

func TestSelectionPickerCancel(t *testing.T) {
	// A slow enumeration from a dismissed picker must not populate the next one.
	synctest.Test(t, func(t *testing.T) {
		first := make(chan struct{})
		calls := 0
		v := NewView(TabSelection, config.Default(), Actions{SelectionApps: func(SelectionAppSource) ([]config.SelectionApp, error) {
			calls++
			if calls == 1 {
				<-first
				return []config.SelectionApp{{ID: "old", Name: "Old"}}, nil
			}
			return []config.SelectionApp{{ID: "new", Name: "New"}}, nil
		}})
		defer v.Dispose()
		v.loadSelectionApps(RunningApps)
		synctest.Wait()
		v.SetActiveTab(TabGeneral)
		v.SetActiveTab(TabSelection)
		v.loadSelectionApps(RunningApps)
		synctest.Wait()
		close(first)
		synctest.Wait()
		if len(v.picker.apps) != 1 || v.picker.apps[0].ID != "new" {
			t.Fatal("accepted stale applications")
		}
	})
}

func TestRemoveWrappedSelectionApp(t *testing.T) {
	// A long application name must leave its own remove target reachable after wrapping.
	cfg := config.Default()
	long := config.SelectionApp{ID: "editor.exe", Name: "Example Editor with a very long application name for testing"}
	cfg.Selection.AppFilter.Exclude = []config.SelectionApp{
		{ID: "other.exe", Name: "Other Application"},
		long,
		{ID: "notes.exe"},
	}
	cfg = config.Normalize(cfg)
	v := NewView(TabSelection, cfg, Actions{SaveSettings: func(next config.Settings) error { cfg = next; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 660, 560)
	tt.Frame()
	assertSettingsTooltip(t, tt, "notes.exe", "")
	assertSettingsTooltip(t, tt, long.Name, long.Name+" · "+long.ID)
	settingsClick(t, tt, "移除"+long.Name)
	drainSettingsTasks(v)
	if !cfg.Selection.AppFilter.AllowsApp(long.ID) || cfg.Selection.AppFilter.AllowsApp("other.exe") || cfg.Selection.AppFilter.AllowsApp("notes.exe") {
		t.Fatal(cfg.Selection.AppFilter.Apps())
	}
}
