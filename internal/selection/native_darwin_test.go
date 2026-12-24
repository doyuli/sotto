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
	if err := loadClipboardEvents(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
}

func TestMacClipboardKeysTargetSourceProcess(t *testing.T) {
	// During speech, a session-wide Copy could land on the toolbar panel.
	if err := loadClipboardEvents(); err != nil {
		t.Fatal(err)
	}
	var eventType func(uintptr) uint32
	var flags func(uintptr) uint64
	if err := macnative.Bind("CoreGraphics",
		macnative.Symbol{Target: &eventType, Name: "CGEventGetType"},
		macnative.Symbol{Target: &flags, Name: "CGEventGetFlags"}); err != nil {
		t.Fatal(err)
	}
	original := postToPID
	t.Cleanup(func() { postToPID = original })
	const sourcePID, marker = 1234, uintptr(macCopyMarkerBase | 17)
	const keyboardEventKeycode, command = 9, 1 << 20
	for _, tc := range []struct {
		name   string
		key    uint16
		marker uintptr
	}{
		{"copy", macCopyKey, marker},
		{"paste", macPasteKey, marker},
		{"toolbar paste", macPasteKey, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := []uint32{10, 11} // kCGEventKeyDown, kCGEventKeyUp
			postToPID = func(pid int32, event uintptr) {
				if len(want) == 0 || eventType(event) != want[0] || flags(event)&command == 0 {
					t.Fatal("expected a single Command key-down and key-up pair")
				}
				if pid != sourcePID || getField(event, keyboardEventKeycode) != int64(tc.key) ||
					uintptr(getField(event, macCGEventUserData)) != tc.marker {
					t.Fatal("lost source process, key or transaction marker")
				}
				want = want[1:]
			}
			if err := postMacCommandKeys(sourcePID, tc.key, tc.marker); err != nil || len(want) != 0 {
				t.Fatalf("incomplete shortcut: missing=%v err=%v", want, err)
			}
		})
	}
}

func TestMacClipboardKeysRequireCompletePair(t *testing.T) {
	// A failed key-up allocation must never leave a key pressed.
	if err := loadClipboardEvents(); err != nil {
		t.Fatal(err)
	}
	create, post := createKey, postToPID
	t.Cleanup(func() { createKey, postToPID = create, post })
	createKey = func(source uintptr, key uint16, down bool) uintptr {
		if !down {
			return 0
		}
		return create(source, key, down)
	}
	postToPID = func(int32, uintptr) { t.Fatal("posted an incomplete shortcut") }
	if err := postMacCommandKeys(1234, macCopyKey, 0); err == nil {
		t.Fatal("reported success despite missing key-up")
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
	shapes.add(pan, cursorManipulation)
	shapes.add(pan, cursorManipulation)
	if shapes[hand] != cursorArrow || shapes[pan] != cursorManipulation || shapes[cursorGeometry(0)] != cursorUnknown {
		t.Fatal("missing cursor or distinct hot spots misclassified")
	}
	shapes.add(hand, cursorText)
	shapes.add(hand, cursorArrow)
	if shapes.classify(macCursorGeometry{size: size}) != cursorCustom || shapes.classify(cursorGeometry(0)) != cursorUnknown {
		t.Fatal("an unavailable sample must not count as a custom cursor")
	}
	if shapes.classify(hand) != cursorUnknown {
		t.Fatal("ambiguous geometry should leave fallback unchanged")
	}
}

func TestMacWindowResizeGesture(t *testing.T) {
	// Dragging a window edge used to look like a custom text cursor
	// when focus was on a group without a native text selection.
	shapes := make(macCursorShapes)
	frame := func(position, directions uintptr) macCursorGeometry {
		return macCursorGeometry{
			size:    macnative.Size{Width: 23, Height: 23},
			hotSpot: macnative.Point{X: float64(position), Y: float64(directions)},
		}
	}
	shapes.addFrameCursors(frame)
	for _, key := range []macCursorGeometry{frame(8, 3), frame(12, 1), frame(3, 2)} {
		cursor := shapes.classify(key)
		if normalSelection.canDefer(surfaceUnknown, cursor, cursor) ||
			policyForApp(macWPSBundle).canDefer(surfaceUnknown, cursor, cursorArrow) {
			t.Fatal("window resize offered deferred text actions")
		}
	}
}
