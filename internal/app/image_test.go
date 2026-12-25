package app

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestClipboardPinFitsSecondaryDisplay(t *testing.T) {
	work := mygo.Rectangle{X: -1200, Y: -50, Width: 1200, Height: 800}
	got := fitPin(image.Pt(2400, 1200), mygo.Point{X: -1199, Y: 749}, work)
	if got != (mygo.Rectangle{X: -1200, Y: 300, Width: 900, Height: 450}) {
		t.Fatal(got)
	}
}

func TestSaveScreenshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "截图.png")
	if err := savePNG(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := savePNG(path, []byte("next")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "next" {
		t.Fatal(string(got), err)
	}
	if err := savePNG(dir, nil); err == nil {
		t.Fatal("replaced directory")
	}
}
