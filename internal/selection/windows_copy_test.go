package selection

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// An explicit Copy must not interrupt a command running in a terminal.
func TestWindowsCopyKey(t *testing.T) {
	for class, want := range map[string]uint16{
		"ConsoleWindowClass":            vkInsert,
		"mintty":                        vkInsert,
		"CASCADIA_HOSTING_WINDOW_CLASS": 0,
		"Chrome_WidgetWin_1":            vkC,
	} {
		if got := windowsCopyKey(class); got != want {
			t.Errorf("copy in %q: got %x, want %x", class, got, want)
		}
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
	// A failed verification should restore an editor's copy but leave a background write alone.
	if !stamp.canUndoVerification(false, 12, 12) || stamp.canUndoVerification(false, 12, 13) ||
		stamp.canUndoVerification(false, 0, 0) || !stamp.canUndoVerification(true, 12, 13) ||
		ownerless.canUndoVerification(true, 12, 12) {
		t.Fatal("incorrect rollback after selection verification")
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
		{"terminal", "CASCADIA_HOSTING_WINDOW_CLASS", -1, nil, 0, ErrNoSelection},
		{"console", "ConsoleWindowClass", -1, nil, 1, context.DeadlineExceeded},
		{"mintty", "mintty", -1, nil, 1, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				key := windowsCopyKey(tc.class)
				started := time.Now()
				attempts := 0
				seq, err := dispatchWindowsCopy(t.Context(), key, 10, func() error { return nil }, func(sent uint16) error {
					attempts++
					wantKey := uint16(vkInsert)
					if attempts > 1 {
						wantKey = vkC
						if elapsed := time.Since(started); elapsed != 100*time.Millisecond {
							t.Fatalf("retried after %v", elapsed)
						}
					}
					if sent != wantKey {
						t.Fatalf("unexpected shortcut on attempt %d: %v", attempts, sent)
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
				key := windowsCopyKey("Edit")
				current := tc.before
				checks, sent := 0, 0
				seq, err := dispatchWindowsCopy(t.Context(), key, tc.before, func() error {
					checks++
					if checks == tc.changeAt {
						current++
					}
					return nil
				}, func(uint16) error {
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

func TestWindowsReplacementWithOwnerlessCopy(t *testing.T) {
	// Sublime can publish text without an owner HWND. It can verify the
	// selection, but only that exact copy can replace the original backup.
	stamp := windowsCopyStamp{sequence: 8}
	for _, tc := range []struct {
		text string
		want error
	}{
		{"hello\r\nworld", nil}, {"different", ErrSourceChanged}, {"", ErrClipboardVerification},
	} {
		if err := stamp.verifyText("hello\nworld", tc.text); !errors.Is(err, tc.want) {
			t.Errorf("copied %q: %v, want %v", tc.text, err, tc.want)
		}
	}
	if stamp.canRestore() || !validBackupSequence(stamp.sequence, 8) || validBackupSequence(stamp.sequence, 9) || validBackupSequence(stamp.sequence, 0) {
		t.Fatal("ownerless backup accepted another publication or rejected the verified copy")
	}
	if err := (windowsCopyStamp{}).verifyText("hello", "hello"); !errors.Is(err, ErrClipboardVerification) {
		t.Fatal("copy without a sequence verified the selection")
	}
}

// A foreground lookup during preflight can outlive the selection request.
func TestWindowsCopyCanceledDuringPreflight(t *testing.T) {
	for _, cancelAt := range []int{1, 2} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			checks, sent := 0, 0
			_, err := dispatchWindowsCopy(ctx, vkC, 10, func() error { checks++; return nil }, func(uint16) error { sent++; return nil }, func() (uint32, error) {
				if checks == cancelAt {
					cancel()
				}
				return 10, nil
			})
			if !errors.Is(err, context.Canceled) || sent != cancelAt-1 {
				t.Fatalf("canceled at %d, sent %d: %v", cancelAt, sent, err)
			}
		})
	}
}
