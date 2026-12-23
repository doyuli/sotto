//go:build windows

package selection

import (
	"os"
	"testing"
	"unsafe"
)

func TestKeyboardInputSize(t *testing.T) {
	// SendInput walks an INPUT array by this size; on amd64 it must be
	// exactly 40 bytes or every event after the first lands somewhere
	// else.
	if sz := unsafe.Sizeof(keyboardInput{}); sz != 40 {
		t.Fatalf("keyboardInput is %d bytes, want 40", sz)
	}
}

func TestKeyboardInputLayout(t *testing.T) {
	// The fields the union carries, at the offsets Win32 expects.
	var in keyboardInput
	if off := unsafe.Offsetof(in.WVk); off != 8 {
		t.Errorf("WVk at %d, want 8", off)
	}
	if off := unsafe.Offsetof(in.DwFlags); off != 12 {
		t.Errorf("DwFlags at %d, want 12", off)
	}
	if off := unsafe.Offsetof(in.Extra); off != 24 {
		t.Errorf("Extra at %d, want 24", off)
	}
}

func TestCopyKeyEventsTagEveryEventAndPreserveHeldModifiers(t *testing.T) {
	for _, held := range []bool{false, true} {
		events := clipboardKeyEvents(vkC, 123, held)
		want := 4
		if held {
			want = 2
		}
		if !held && (len(events) != 4 || events[0].WVk != vkControl || events[3].WVk != vkControl || events[3].DwFlags != keyeventfKeyUp) {
			t.Fatal("missing Ctrl down/up around clipboard shortcut")
		}
		if len(events) != want {
			t.Fatalf("got %d events, want %d", len(events), want)
		}
		for _, event := range events {
			if event.Extra != 123 {
				t.Fatal("unmarked injected event would cancel copy")
			}
			if held && event.WVk == vkControl {
				t.Fatal("released a physically held modifier")
			}
		}
	}
}

// Without the extended flag, editors can mistake Insert for a keypad key.
func TestCopyUsesExtendedInsert(t *testing.T) {
	events := clipboardKeyEvents(windowsCopyKey("mintty"), 123, false)
	if len(events) != 4 || events[1].DwFlags != keyeventfExtended || events[2].DwFlags != keyeventfExtended|keyeventfKeyUp {
		t.Fatalf("unexpected Insert key events: %+v", events)
	}
}

func TestKeyboardHookLayout(t *testing.T) {
	var input keyboardHookInput
	if unsafe.Sizeof(input) != 24 || unsafe.Offsetof(input.extra) != 16 {
		t.Fatal("KBDLLHOOKSTRUCT layout does not match 64-bit Windows")
	}
}

func TestCopyWaitsForShortcutKeysAndMouseButtons(t *testing.T) {
	for _, held := range []uint16{'D', 0x87, vkControl, 0x12, 0x10, 0x5B, 0x5C, 1, 2, 4, 5, 6} {
		if !copyControlsDown(func(vk uint16) bool { return vk == held }) {
			t.Errorf("held virtual key 0x%X did not block copy", held)
		}
	}
	if copyControlsDown(func(uint16) bool { return false }) {
		t.Error("copy blocked after all keys and buttons were released")
	}
}

func TestUIAProcessStart(t *testing.T) {
	pid := uint32(os.Getpid())
	if start := uiaProcessStart(pid); start == 0 || start != uiaProcessStart(pid) {
		t.Fatalf("missing or unstable process creation time: %d", start)
	}
}

func TestUIAParentSearchStopsAtProtectedOrCapturedRange(t *testing.T) {
	// An empty Chromium child can lead to a document. A protected child or
	// an already captured range whose position failed must end the search.
	if !missingUIARange(Selection{}, errUIAEmpty) || !missingUIARange(Selection{}, nil) {
		t.Fatal("empty focused child prevented checking its document")
	}
	if missingUIARange(Selection{}, ErrProtectedSelection) {
		t.Fatal("searched past a protected control")
	}
	sel := Selection{}
	sel.publishUIARange(make(chan Selection, 1))
	if missingUIARange(sel, nil) {
		t.Fatal("substituted another provider after starting clipboard copy")
	}
}
