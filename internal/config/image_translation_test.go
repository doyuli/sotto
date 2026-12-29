package config

import (
	"encoding/json"
	"testing"
)

func TestImageTranslateHotkey(t *testing.T) {
	// Upgrades must neither bind a new accelerator nor overwrite screen OCR.
	var h HotkeySettings
	if err := json.Unmarshal([]byte(`{"ocrText":"Alt+Q"}`), &h); err != nil {
		t.Fatal(err)
	}
	if h.Get("imageTranslate") != "" || !h.Set("imageTranslate", "Alt+T") {
		t.Fatal(h)
	}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var restored HotkeySettings
	if err := json.Unmarshal(b, &restored); err != nil || restored.Get("ocrText") != "Alt+Q" || restored.Get("imageTranslate") != "Alt+T" {
		t.Fatal(err, restored)
	}
}
