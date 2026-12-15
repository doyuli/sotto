package settings

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestOCREngineSelection(t *testing.T) {
	// A click on the row or its radio must save exactly one choice, even across navigation.
	cfg := config.Default()
	cfg.OCR.Engine = config.EnginePPOCR
	var saved []string
	v := NewView(TabGeneral, cfg, Actions{SaveSettings: func(next config.Settings) error {
		saved = append(saved, next.OCR.Engine)
		return nil
	}})
	defer v.Dispose()
	tt := ui.NewTester(func(c *ui.Context) { v.render(c, "windows") }, 660, 480)
	settingsClick(t, tt, "文字识别")
	settingsClick(t, tt, "Windows OCR")
	settingsClick(t, tt, "使用 Windows OCR")
	settingsClick(t, tt, "通用")
	settingsClick(t, tt, "文字识别")
	if radio, ok := tt.AccessByRole(ui.RoleRadio, "使用 Windows OCR"); !ok || !radio.Checked {
		t.Fatal("Windows OCR selection lost on return")
	}
	settingsClick(t, tt, "使用 PP-OCR v6 Small（推荐）")
	tt.Key(0, ui.KeyDown)
	drainSettingsTasks(v)
	if !slices.Equal(saved, []string{config.EngineWinRT, config.EnginePPOCR, config.EngineWinRT}) {
		t.Fatalf("saved engines %v", saved)
	}
}

func TestOCREngineSaveFailure(t *testing.T) {
	// A failed write must restore the saved choice and leave the same option retryable.
	cfg := config.Default()
	cfg.OCR.Engine = config.EnginePPOCR
	attempts := 0
	v := NewView(TabOCR, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		SaveSettings: func(next config.Settings) error {
			attempts++
			if attempts == 1 {
				return errors.New("disk full")
			}
			cfg = next
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(func(c *ui.Context) { v.render(c, "windows") }, 660, 480)
	for _, want := range []bool{false, true} {
		settingsClick(t, tt, "使用 Windows OCR")
		drainSettingsTasks(v)
		tt.Frame()
		if radio, ok := tt.AccessByRole(ui.RoleRadio, "使用 Windows OCR"); !ok || radio.Checked != want {
			t.Fatalf("Windows OCR checked=%v, want %v", radio.Checked, want)
		}
	}
}
