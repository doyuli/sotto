package app

import (
	"os"
	"path/filepath"
	"testing"

	"sotto/internal/macnative"
)

func TestSelectionAppFromBundle(t *testing.T) {
	// Renaming a bundle should not change the ID used for matching.
	if _, err := macnative.Framework("Foundation"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Renamed.app")
	if err := os.MkdirAll(filepath.Join(path, "Contents"), 0755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.editor</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	app := selectionAppFromPath(path)
	if app.ID != "com.example.editor" || app.Name != "Renamed" {
		t.Fatal(app)
	}
}
