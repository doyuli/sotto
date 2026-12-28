package config

import (
	"path/filepath"
	"testing"
)

func TestScreenshotModeDefaultNormalizeAndPersist(t *testing.T) {
	def := Default()
	if def.Translation.ScreenshotMode != ScreenshotModeBubble || def.Translation.IsScreenshotOverlay() {
		t.Fatalf("default screenshot mode = %q, want %q", def.Translation.ScreenshotMode, ScreenshotModeBubble)
	}

	unknown := def.Clone()
	unknown.Translation.ScreenshotMode = "unexpected"
	if got := Normalize(unknown).Translation.ScreenshotMode; got != ScreenshotModeBubble {
		t.Fatalf("normalized unknown screenshot mode = %q, want %q", got, ScreenshotModeBubble)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	overlay := def.Clone()
	overlay.Translation.ScreenshotMode = ScreenshotModeOverlay
	if err := Save(path, overlay); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Translation.IsScreenshotOverlay() {
		t.Fatalf("loaded screenshot mode = %q, want %q", loaded.Translation.ScreenshotMode, ScreenshotModeOverlay)
	}
}
