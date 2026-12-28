package app

import (
	"testing"

	"sotto/internal/config"
)

func TestBeginEntryScreenshotOverlayOverridesMinimalForOCR(t *testing.T) {
	cfg := config.Default()
	cfg.Translation.SetMinimal(true)
	cfg.Translation.ScreenshotMode = config.ScreenshotModeOverlay

	a := &application{cfg: cfg}
	// Selection still uses minimal translation mode when enabled.
	selTask := a.beginEntry("selection")
	if !selTask.minimal {
		t.Fatal("selection entry should remain in minimal mode")
	}
	// Screenshot translation routes to the in-place overlay rather than minimal text overlay.
	ocrTask := a.beginEntry("ocr")
	if ocrTask.minimal {
		t.Fatal("ocr entry should not enter minimal mode when screenshot overlay mode is selected")
	}
}

func TestFallbackDetectedLang(t *testing.T) {
	cases := map[string]string{
		"zh":      "zh-HANS",
		"latin":   "en",
		"ja":      "ja",
		"ko":      "ko",
		"unknown": "",
	}
	for in, want := range cases {
		if got := fallbackDetectedLang(in); got != want {
			t.Errorf("fallbackDetectedLang(%q) = %q, want %q", in, got, want)
		}
	}
}
