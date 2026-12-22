package settings

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSelectionButtonSettingSavesBothValues(t *testing.T) {
	saved := make(chan bool, 2)
	v := NewView(TabBehavior, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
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
	v := NewView(TabBehavior, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
		err := config.Save(path, next)
		saved <- err
		return err
	}})
	defer v.Dispose()
	tester := ui.NewTester(v.Render, 660, 600)
	tester.Frame()
	for _, want := range []bool{true, false} {
		settingsScrollClick(t, tester, "切换取词剪贴板保护", 660, 600)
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
	v := NewView(TabBehavior, cfg, Actions{SaveSettings: func(next config.Settings) error { cfg = next; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()
	tt.Scroll(740, 300, 0, 1200)
	tt.Frame()
	if output := os.Getenv("SOTTO_SETTINGS_PREVIEW"); output != "" {
		if err := os.MkdirAll(output, 0755); err != nil {
			t.Fatal(err)
		}
		writeSettingsPreview(t, tt, filepath.Join(output, "selection.png"))
	}
	click := func(label string) { settingsScrollClick(t, tt, label, 780, 600); drainSettingsTasks(v); tt.Frame() }
	click("切换划词翻译并替换")
	if last, ok := tt.Access("切换划词翻译"); !ok || !last.Disabled {
		t.Fatal("last action should stay enabled")
	}
	click("切换划词复制")
	from, foundCopy := tt.Find("拖动划词复制")
	to, foundTranslate := tt.Find("拖动划词翻译")
	if !foundCopy || !foundTranslate {
		t.Fatal("missing drag handle")
	}
	x, y := from.X+16, from.Y+from.H/2
	tt.Press(x, y)
	tt.Move(x, y-8)
	tt.Move(x, to.Y+to.H/2)
	tt.Release(x, to.Y+to.H/2)
	drainSettingsTasks(v)
	tt.Frame()
	click("切换划词工具栏")
	click("切换划词工具栏")
	if cfg.Selection.Actions[0].ID != config.SelectCopy || !cfg.Selection.Actions[0].Enabled || cfg.Selection.Enabled(config.SelectReplace) {
		t.Fatal(cfg.Selection)
	}
}
