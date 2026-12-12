package settings

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSelectionButtonSettingSavesBothValues(t *testing.T) {
	saved := make(chan bool, 2)
	v := NewView(TabGeneral, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
		saved <- next.Selection.ShowButton
		return nil
	}})
	defer v.Dispose()
	tester := ui.NewTester(v.Render, 780, 600)
	tester.Frame()
	for _, want := range []bool{true, false} {
		if err := tester.Click("切换划词翻译按钮"); err != nil {
			t.Fatal(err)
		}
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
	v := NewView(TabGeneral, config.Default(), Actions{SaveSettings: func(next config.Settings) error {
		err := config.Save(path, next)
		saved <- err
		return err
	}})
	defer v.Dispose()
	tester := ui.NewTester(v.Render, 660, 600)
	tester.Frame()
	for _, want := range []bool{true, false} {
		if err := tester.Click("切换划词剪贴板保护"); err != nil {
			t.Fatal(err)
		}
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
