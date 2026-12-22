//go:build windows

package selection

import (
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"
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

// Without the extended flag, editors can mistake Insert for a keypad key.
func TestCopyUsesExtendedInsert(t *testing.T) {
	chord, _ := copyChordFor("mintty")
	events := copyKeyEvents(chord, 123, func(uint16) bool { return false })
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

func TestWindowsCopyOwnerGuards(t *testing.T) {
	stamp := windowsCopyStamp{sequence: 18, owner: 42}
	if !stamp.canRestore() || stamp.verify(18, 42) != nil {
		t.Fatal("stable copy from a helper window was rejected")
	}
	if !errors.Is(stamp.verify(19, 42), ErrClipboardVerification) || !errors.Is(stamp.verify(18, 43), ErrClipboardVerification) {
		t.Fatal("new publication or changed owner authorized a write")
	}
	ownerless := windowsCopyStamp{sequence: 18}
	if ownerless.canRestore() || ownerless.verify(18, 0) != nil || ownerless.verify(18, 42) == nil {
		t.Fatal("ownerless copy must only allow verification of the same publication")
	}
	unknown := windowsCopyStamp{owner: 42}
	if unknown.canRestore() || unknown.verify(0, 42) == nil {
		t.Fatal("unavailable clipboard sequence authorized a write")
	}
}

// Editors that ignore Ctrl+Insert need a second chord, but a pending publication or
// an interrupted gesture must never cause another copy.
func TestWindowsCopyFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		class     string
		publish   time.Duration
		interrupt error
		attempts  int
		wantErr   error
	}{
		{"alternate shortcut", "Edit", -1, nil, 2, nil},
		{"fast copy", "Edit", 0, nil, 1, nil},
		{"settling at retry", "Edit", 90 * time.Millisecond, nil, 1, nil},
		{"published at retry", "Edit", 100 * time.Millisecond, nil, 1, nil},
		{"focus changed", "Edit", -1, ErrSourceChanged, 1, ErrSourceChanged},
		{"console", "ConsoleWindowClass", -1, nil, 1, context.DeadlineExceeded},
		{"mintty", "mintty", -1, nil, 1, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				chord, _ := copyChordFor(tc.class)
				started := time.Now()
				attempts := 0
				seq, err := dispatchWindowsCopy(t.Context(), chord, 10, func() error { return nil }, func(keys copyChord) error {
					attempts++
					wantKey := uint16(vkInsert)
					if attempts > 1 {
						wantKey = vkC
						if elapsed := time.Since(started); elapsed != 100*time.Millisecond {
							t.Fatalf("retried after %v", elapsed)
						}
					}
					if keys.key != wantKey || len(keys.modifiers) != 1 || keys.modifiers[0] != vkControl {
						t.Fatalf("unexpected shortcut on attempt %d: %v", attempts, keys)
					}
					return nil
				}, func() (uint32, error) {
					if attempts == 0 {
						return 10, nil
					}
					if attempts > 1 || (tc.publish >= 0 && time.Since(started) >= tc.publish) {
						return 11, nil
					}
					return 10, tc.interrupt
				})
				if !errors.Is(err, tc.wantErr) || attempts != tc.attempts || (err == nil && seq != 11) {
					t.Fatalf("attempts=%d sequence=%d err=%v", attempts, seq, err)
				}
			})
		})
	}
}

// A copy that completes during the key-state scan must suppress the retry.
func TestWindowsCopyPreflight(t *testing.T) {
	for _, tc := range []struct {
		name       string
		before     uint32
		changeAt   int
		wantCopies int
		wantErr    error
	}{
		{"unknown baseline", 0, 0, 0, ErrClipboardVerification},
		{"changed before first send", 10, 1, 0, ErrSourceChanged},
		{"first copy arrived during retry", 10, 2, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				chord, _ := copyChordFor("Edit")
				current := tc.before
				checks, sent := 0, 0
				seq, err := dispatchWindowsCopy(t.Context(), chord, tc.before, func() error {
					checks++
					if checks == tc.changeAt {
						current++
					}
					return nil
				}, func(copyChord) error {
					sent++
					return nil
				}, func() (uint32, error) { return current, nil })
				if sent != tc.wantCopies || !errors.Is(err, tc.wantErr) || (err == nil && seq != current) {
					t.Fatalf("sent=%d seq=%d err=%v", sent, seq, err)
				}
			})
		})
	}
}
