//go:build windows

package selection

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"testing/synctest"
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
		events := copyKeyEvents(copyChord{modifiers: []uint16{vkControl}, key: vkC}, 123, func(uint16) bool { return held })
		want := 4
		if held {
			want = 2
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

func TestKeyboardHookLayout(t *testing.T) {
	var input keyboardHookInput
	if unsafe.Sizeof(input) != 24 || unsafe.Offsetof(input.extra) != 16 {
		t.Fatal("KBDLLHOOKSTRUCT layout does not match 64-bit Windows")
	}
}

func TestCopyChordFor(t *testing.T) {
	// Ctrl+C is the copy in nearly every app, but not in a terminal. In
	// Windows Terminal even Ctrl+Shift+C reaches the shell as an interrupt
	// when nothing is selected, so there is no safe chord to send.
	tests := []struct {
		class string
		key   uint16
		mods  []uint16
		safe  bool
	}{
		{"ConsoleWindowClass", vkInsert, []uint16{vkControl}, true},
		{"mintty", vkInsert, []uint16{vkControl}, true},
		{"CASCADIA_HOSTING_WINDOW_CLASS", 0, nil, false},
		{"Chrome_WidgetWin_1", vkC, []uint16{vkControl}, true},
	}
	for _, tt := range tests {
		got, safe := copyChordFor(tt.class)
		if safe != tt.safe {
			t.Errorf("copyChordFor(%q) safe = %v, want %v", tt.class, safe, tt.safe)
		}
		if !tt.safe {
			continue
		}
		if got.key != tt.key {
			t.Errorf("copyChordFor(%q).key = 0x%X, want 0x%X", tt.class, got.key, tt.key)
		}
		if len(got.modifiers) != len(tt.mods) {
			t.Errorf("copyChordFor(%q) modifiers = %v, want %v", tt.class, got.modifiers, tt.mods)
			continue
		}
		for i := range tt.mods {
			if got.modifiers[i] != tt.mods[i] {
				t.Errorf("copyChordFor(%q) modifiers = %v, want %v", tt.class, got.modifiers, tt.mods)
				break
			}
		}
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

func TestUIAKeepsTextWhenBoundsStall(t *testing.T) {
	// A slow bounds query used to force a simulated copy after GetText succeeded.
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		sel, err := grabUIAWith(t.Context(), nil, func(selected func(string, string)) (Selection, error) {
			selected("selected text", "ancestor")
			<-release
			return Selection{Text: "selected text", Via: "uia", HasRect: true}, nil
		})
		if err != nil || sel.Text != "selected text" || sel.HasRect || sel.Via != "uia" {
			t.Fatalf("got %+v, %v while bounds were pending", sel, err)
		}
	})
}

func TestUIAGrabReturnsBeforeReadingReplacementLocation(t *testing.T) {
	// A provider can stall on identity after it has already supplied either
	// the selected text or the writable range needed to start a copy.
	for _, tc := range []struct {
		name string
		text string
	}{
		{"native text", "word"},
		{"clipboard fallback", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				capture := make(chan Selection, 1)
				finish := make(chan struct{})
				want := uiaLocation{editor: "edit", offset: 8, end: 12, text: windowsRangeTextDigest("word")}
				result, err := grabUIAWith(ctx, capture, func(selected func(string, string)) (Selection, error) {
					sel := Selection{Via: "uia", Text: tc.text, HasRect: tc.text != ""}
					if sel.HasRect {
						selected(sel.Text, "focus")
					}
					sel.publishUIARange(capture)
					<-finish
					sel.uiaLocation = want
					return sel, nil
				})
				cancel() // The floating button has finished its selection read.
				close(finish)
				if err != nil || result.Text != tc.text || result.HasRect != (tc.text != "") || result.uiaOrigin == nil {
					t.Fatalf("lost the selection while the range was pending: %+v, %v", result, err)
				}
				if got := <-result.uiaOrigin; got != want {
					t.Fatalf("lost the captured range: %+v", got)
				}
			})
		})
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

func TestUIALogsMissingRangesSeparatelyFromEmptyText(t *testing.T) {
	// Empty ranges and ranges with no readable text had the same outcome.
	for _, tc := range []struct {
		outcome string
		err     error
	}{
		{"pattern_missing", errUIAPatternMissing},
		{"empty", errUIAEmpty},
		{"no_text", nil},
		{"protected", ErrProtectedSelection},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			t.Cleanup(func() { log.SetOutput(previous) })
			synctest.Test(t, func(t *testing.T) {
				_, err := grabUIAWith(WithEntry(t.Context(), 42), nil, func(func(string, string)) (Selection, error) {
					return Selection{}, tc.err
				})
				if !errors.Is(err, tc.err) {
					t.Fatalf("error = %v, want %v", err, tc.err)
				}
			})
			if want := "entry=42 uia outcome=" + tc.outcome + " "; !strings.Contains(output.String(), want) {
				t.Fatalf("log %q is missing %q", output.String(), want)
			}
		})
	}
}

// Some foreground apps publish usable text without assigning an owner window.
func TestCopyWithMissingOwnerCannotRestoreEarlierClipboard(t *testing.T) {
	for _, tc := range []struct {
		hwnd       uintptr
		pid        uint32
		canRestore bool
		wantErr    error
	}{
		{0, 0, false, nil},
		{1, 7, true, nil},
		{1, 8, false, ErrSourceChanged},
		{1, 0, false, ErrSourceChanged},
	} {
		restore, err := classifyClipboardOwner(7, tc.hwnd, tc.pid)
		if restore != tc.canRestore || !errors.Is(err, tc.wantErr) || errors.Is(err, ErrClipboardVerification) != (tc.wantErr != nil) {
			t.Errorf("owner (%d, %d): restore=%t err=%v", tc.hwnd, tc.pid, restore, err)
		}
	}
}
