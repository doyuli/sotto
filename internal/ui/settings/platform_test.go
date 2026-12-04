package settings

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSettingsPlatformShortcutPresentation(t *testing.T) {
	themes, widths := []bool{false}, []int{780}
	if os.Getenv("SOTTO_SETTINGS_PREVIEW") != "" {
		themes, widths = []bool{false, true}, []int{660, 780}
	}
	for _, dark := range themes {
		for _, width := range widths {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
				defer v.Dispose()
				tt := ui.NewTester(v.Render, width, 600)
				tt.SetDark(dark)
				tt.Frame()
				defaults := config.Default().Hotkeys
				for _, key := range []string{defaults.Panel, defaults.Ocr, defaults.Selection, defaults.MinimalTranslation} {
					if !tt.HasText(displayHotkey(key)) {
						t.Fatalf("missing native shortcut %s", displayHotkey(key))
					}
				}
				if output := os.Getenv("SOTTO_SETTINGS_PREVIEW"); output != "" {
					if err := os.MkdirAll(output, 0755); err != nil {
						t.Fatal(err)
					}
					save := func(state string) {
						t.Helper()
						f, err := os.Create(filepath.Join(output, fmt.Sprintf("settings-%d-dark-%t-%s.png", width, dark, state)))
						if err != nil {
							t.Fatal(err)
						}
						defer f.Close()
						if err := png.Encode(f, tt.Image()); err != nil {
							t.Fatal(err)
						}
					}
					save("idle")
					if err := tt.Click("翻译面板手动设置"); err != nil {
						t.Fatal(err)
					}
					save("manual")
					if err := tt.Click("翻译面板快捷键"); err != nil {
						t.Fatal(err)
					}
					save("recording")
					v.CaptureGlobalHotkey(config.Default().Hotkeys.Selection)
					tt.Frame()
					save("conflict")
					if err := tt.Click("清除划词翻译快捷键"); err != nil {
						t.Fatal(err)
					}
					drainSettingsTasks(v)
					tt.Frame()
					save("unbound")
				}
			})
		}
	}
}
