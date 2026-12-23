//go:build darwin

package selection

import (
	"testing"

	"sotto/internal/macnative"
)

func TestMacSelectionSymbols(t *testing.T) {
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadCopy(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	if err := loadMacPaste(); err != nil {
		t.Fatal(err)
	}
}

func TestMacMissingSystemCursor(t *testing.T) {
	// Older or future systems may not implement the deprecated selector.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	object := macnative.Class("NSObject")
	if object == 0 {
		t.Fatal("missing NSObject")
	}
	if newMacCursorReader(0)() != cursorUnknown || newMacCursorReader(object)() != cursorUnknown {
		t.Fatal("unavailable cursor must preserve the existing fallback")
	}
}

func TestMacCursorGeometryFallback(t *testing.T) {
	// A missing or ambiguous reference must not turn a custom text cursor into an arrow.
	shapes := make(macCursorShapes)
	shapes.add(cursorGeometry(0), cursorArrow)
	size := macnative.Size{Width: 32, Height: 32}
	hand := macCursorGeometry{size: size, hotSpot: macnative.Point{X: 13, Y: 8}}
	pan := macCursorGeometry{size: size, hotSpot: macnative.Point{X: 16, Y: 16}}
	shapes.add(hand, cursorArrow)
	shapes.add(pan, cursorOther)
	shapes.add(pan, cursorOther)
	if shapes[hand] != cursorArrow || shapes[pan] != cursorOther || shapes[cursorGeometry(0)] != cursorUnknown {
		t.Fatal("missing cursor or distinct hot spots misclassified")
	}
	shapes.add(hand, cursorText)
	shapes.add(hand, cursorArrow)
	if shapes[hand] != cursorUnknown {
		t.Fatal("ambiguous geometry should leave fallback unchanged")
	}
}
