package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSettingsScreenshotModeSegment(t *testing.T) {
	cfg := testSettingsConfig()
	var saved []string
	v := NewView(TabBehavior, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		SaveSettings: func(next config.Settings) error {
			cfg = next
			saved = append(saved, next.Translation.ScreenshotMode)
			return nil
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 620)
	if err := tt.Click("原位覆盖"); err != nil {
		t.Fatal(err)
	}
	drainSettingsTasks(v)
	if !cfg.Translation.IsScreenshotOverlay() {
		t.Fatalf("screenshot mode = %q, want %q", cfg.Translation.ScreenshotMode, config.ScreenshotModeOverlay)
	}

	if err := tt.Click("气泡模式"); err != nil {
		t.Fatal(err)
	}
	drainSettingsTasks(v)
	if cfg.Translation.ScreenshotMode != config.ScreenshotModeBubble {
		t.Fatalf("screenshot mode = %q, want %q", cfg.Translation.ScreenshotMode, config.ScreenshotModeBubble)
	}
	if len(saved) != 2 || saved[0] != config.ScreenshotModeOverlay || saved[1] != config.ScreenshotModeBubble {
		t.Fatalf("saved modes = %v, want [overlay bubble]", saved)
	}
}
