package selection

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestReplacementKeepsTargetAliveDuringWrite(t *testing.T) {
	// Closing a card while a native editor is answering must neither release
	// the in-use reference nor give a second click another chance to write.
	started, finish, released := make(chan struct{}), make(chan struct{}), make(chan struct{})
	target := &Replacement{
		apply: func(_ context.Context, _ string) error {
			close(started)
			<-finish
			return nil
		},
		release: func() { close(released) },
	}
	result := make(chan error, 1)
	go func() { result <- target.Apply(t.Context(), "你好") }()
	<-started
	target.Close()
	select {
	case <-released:
		t.Error("target released before the write returned")
	default:
	}
	if err := target.Apply(t.Context(), "再见"); !errors.Is(err, ErrSourceChanged) {
		t.Errorf("second click returned %v", err)
	}
	close(finish)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
	default:
		t.Fatal("write did not release its target")
	}
}

func TestCanceledReplacementReleasesTargetWithoutWriting(t *testing.T) {
	released := false
	target := &Replacement{
		apply: func(_ context.Context, _ string) error {
			t.Fatal("canceled replacement attempted a native write")
			return nil
		},
		release: func() { released = true },
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := target.Apply(ctx, "你好"); !errors.Is(err, context.Canceled) || !released {
		t.Fatalf("canceled replacement: released=%t, error=%v", released, err)
	}
}

func TestDispatchedPasteKeepsClipboardUntilReadbackOrTimeout(t *testing.T) {
	// Canceling an entry must not restore the clipboard underneath a queued paste.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		dispatched := errors.New("partial key batch")
		start := time.Now()
		err := awaitPastedText(ctx, dispatched, func(context.Context) bool {
			t.Fatal("read a canceled editor")
			return false
		})
		if !errors.Is(err, ErrReplacementUnconfirmed) || !errors.Is(err, dispatched) || time.Since(start) != 600*time.Millisecond {
			t.Fatalf("paste completed after %s with %v", time.Since(start), err)
		}
		reads := 0
		err = awaitPastedText(t.Context(), dispatched, func(context.Context) bool {
			reads++
			return reads == 2
		})
		if err != nil || reads != 2 {
			t.Fatalf("verified edit: reads=%d, error=%v", reads, err)
		}
	})
}

func TestWindowsReplacementChecksSelectionLocationAndEditor(t *testing.T) {
	// Repeated text can exist in another location or another editor control.
	original := Selection{Text: "first\r\nline", Rect: Rect{X: 42, Y: 18, W: 64, H: 14}, HasRect: true, uiaLocation: uiaLocation{editor: "editor", offset: 12}}
	current := Selection{Text: "first\nline", Rect: original.Rect, HasRect: true, uiaLocation: original.uiaLocation}
	if !matchesWindowsRange(original, current, original.Text) {
		t.Fatal("the original selection failed validation")
	}
	current.Rect.Y++
	if !matchesWindowsRange(original, current, original.Text) {
		t.Fatal("scrolling the original range out of its screen position revoked it")
	}
	current.Rect = original.Rect
	current.uiaLocation.offset++
	if matchesWindowsRange(original, current, original.Text) {
		t.Fatal("identical text scrolled to the same screen position passed validation")
	}
	current.uiaLocation = original.uiaLocation
	current.Rect.W += 5
	current.Text = "译文"
	current.uiaLocation.editor = "other editor"
	if matchesWindowsRange(original, current, "译文") {
		t.Fatal("a different editor confirmed the paste")
	}
	current.uiaLocation = original.uiaLocation
	if !matchesWindowsRange(original, current, "译文") {
		t.Fatal("the new text at the original location failed verification")
	}
}
