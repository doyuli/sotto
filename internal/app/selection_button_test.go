package app

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/selection"
)

func TestSelectionButtonShowsOnlyAfterReadingText(t *testing.T) {
	// The shared reader may return clipboard text or no selection. An empty
	// result must not retry the read and send another simulated copy.
	for _, tc := range []struct {
		name string
		text string
		err  error
		want string
	}{
		{name: "clipboard", text: "\ufeff  first\r\nsecond ", want: "\ufeff  first\r\nsecond "},
		{name: "whitespace", text: "\ufeff \r\n"},
		{name: "protected clipboard", err: selection.ErrClipboardCopySkipped},
		{name: "empty", err: selection.ErrNoSelection},
		{name: "source changed", text: "stale text", err: selection.ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				sel, show := readSelectionForButton(t.Context(), func(context.Context) (selection.Selection, error) {
					attempts++
					return selection.Selection{Text: tc.text, Via: "clipboard"}, tc.err
				})
				if attempts != 1 || show != (tc.want != "") || sel.Text != tc.want {
					t.Fatalf("reads=%d, show=%t, selection=%+v", attempts, show, sel)
				}
			})
		})
	}
}

func TestSelectionButtonDropsTextFromCanceledRead(t *testing.T) {
	// A provider can complete while the user starts selecting something else.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := make(chan struct{})
		done := make(chan bool, 1)
		go func() {
			_, show := readSelectionForButton(ctx, func(ctx context.Context) (selection.Selection, error) {
				close(started)
				<-ctx.Done()
				return selection.Selection{Text: "old selection"}, nil
			})
			done <- show
		}()
		<-started
		cancel()
		if <-done {
			t.Fatal("a canceled read showed the button")
		}
	})
}

func TestSelectionButtonUsesTheConfirmedTextWhileItIsCurrent(t *testing.T) {
	// The click reuses the selection already read before the button was shown.
	watch := &selectionButtonWatch{}
	want := selection.Selection{Text: "selected webpage text", Via: "clipboard", ClipboardNotRestored: true}
	var sourceErr error
	grab := watch.confirmedSelection(1, want, func(context.Context) error { return sourceErr }, nil).grab
	if got, err := grab(t.Context()); err != nil || got != want {
		t.Fatalf("clicked selection = %+v, err = %v", got, err)
	}
	sourceErr = selection.ErrSourceChanged
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("changed source returned %+v, err = %v", got, err)
	}
	sourceErr = nil
	watch.invalidateThrough(2)
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("canceled selection returned %+v, err = %v", got, err)
	}
	grab = watch.confirmedSelection(2, want, func(context.Context) error { return nil }, nil).grab
	watch.version.Store(2)
	watch.enqueue(make(chan selectionPointerInput, 1), selection.SelectionPointer{Kind: selection.SelectionPointerSourceChanged})
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("queued source change returned %+v, err = %v", got, err)
	}
}

func TestSelectionButtonRecoversReplacementAfterClipboard(t *testing.T) {
	// Cursor may expose the editable AX selection only after the passive
	// clipboard read. A different selection must never receive the write.
	for _, tc := range []struct {
		name, current string
		readErr       error
		invalidate    bool
		newPress      bool
		wantErr       error
	}{
		{name: "matching selection", current: " selected "},
		{name: "different selection", current: "selected", wantErr: selection.ErrSourceChanged},
		{name: "unavailable selection", readErr: selection.ErrNoSelection, wantErr: selection.ErrNoSelection},
		{name: "input during read", current: " selected ", invalidate: true, wantErr: selection.ErrSourceChanged},
		{name: "new press before check", current: " selected ", newPress: true, wantErr: selection.ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			watch := &selectionButtonWatch{}
			original := selection.Selection{Text: " selected ", Via: "clipboard"}
			target := &selection.Replacement{}
			reads := 0
			pending := watch.confirmedSelection(1, original, func(ctx context.Context) error { return ctx.Err() }, func(context.Context) (selection.Selection, error) {
				reads++
				if tc.invalidate {
					watch.invalidateThrough(2)
				}
				if tc.readErr != nil {
					return selection.Selection{}, tc.readErr
				}
				return selection.Selection{Text: tc.current, Via: "ax", Replacement: target}, nil
			})
			got, err := pending.grab(t.Context())
			if err != nil || got.Text != original.Text || got.Replacement == nil || reads != 0 {
				t.Fatalf("translation grab waited for native read: selection=%+v, reads=%d, err=%v", got, reads, err)
			}
			defer got.Replacement.Close()
			if tc.newPress {
				watch.lastPress.Store(2)
			}
			resolved, err := got.Replacement.Resolve(t.Context(), 0)
			defer resolved.Close()
			if !errors.Is(err, tc.wantErr) || (resolved == target) != (tc.wantErr == nil) {
				t.Fatalf("resolved target = %p, error = %v, want error %v", resolved, err, tc.wantErr)
			}
			if tc.newPress && reads != 0 {
				t.Fatal("a newer press should suppress the native recovery")
			}
		})
	}
}

func TestSelectionButtonDropsAnIncompleteGestureOnInputOverflow(t *testing.T) {
	watch := &selectionButtonWatch{}
	button := selectionButton{watch: watch}
	input := make(chan selectionPointerInput, 1)
	down := selection.SelectionPointer{Kind: selection.SelectionPointerDown, At: time.Now()}
	button.gesture.update(down)
	button.pending = watch.confirmedSelection(0, selection.Selection{Text: "old text"}, func(ctx context.Context) error {
		return ctx.Err()
	}, nil)

	// Dropping a mouse-up must clear the old selection before another
	// queued edge can complete a gesture with it.
	watch.enqueue(input, down)
	watch.enqueue(input, selection.SelectionPointer{Kind: selection.SelectionPointerUp})
	if button.acceptPointerInput((<-input).version) || !button.gesture.down.At.IsZero() || button.pending != nil {
		t.Fatal("input overflow kept an incomplete gesture or its selection")
	}
	watch.enqueue(input, down)
	if !button.acceptPointerInput((<-input).version) {
		t.Fatal("a fresh gesture was rejected after clearing the overflow")
	}
}

func TestSelectionButtonGesture(t *testing.T) {
	now := time.Unix(1, 0)
	point := mygo.Point{X: 20, Y: 30}
	otherPoint := mygo.Point{X: 60, Y: 30}
	pointer := func(kind selection.SelectionPointerKind, offset time.Duration, point mygo.Point) selection.SelectionPointer {
		return selection.SelectionPointer{Kind: kind, At: now.Add(offset), Point: point}
	}
	down, up := selection.SelectionPointerDown, selection.SelectionPointerUp
	var gesture selectionButtonGesture
	// A plain click can leave an old selection in the source app.
	for _, event := range []selection.SelectionPointer{
		pointer(up, 0, point),
		pointer(down, 10*time.Millisecond, point),
		pointer(up, 20*time.Millisecond, point),
		pointer(down, 40*time.Millisecond, point),
	} {
		if gesture.update(event) {
			t.Fatalf("started a probe before a selection gesture completed: %+v", event)
		}
	}
	if !gesture.update(pointer(up, 50*time.Millisecond, point)) {
		t.Fatal("double-click did not probe for a selected word")
	}
	// The third click replaces the word selection with the whole paragraph.
	gesture.update(pointer(down, 70*time.Millisecond, point))
	if !gesture.update(pointer(up, 80*time.Millisecond, point)) {
		t.Fatal("triple-click did not probe for the final selection")
	}
	gesture.update(pointer(down, time.Second, point))
	if !gesture.update(pointer(up, 2*time.Second, otherPoint)) {
		t.Fatal("drag did not probe for selected text")
	}
}

func TestSelectionButtonDragCanFocusItsSource(t *testing.T) {
	// Selecting in an inactive window can activate it between the two mouse edges.
	now := time.Unix(1, 0)
	var gesture selectionButtonGesture
	gesture.update(selection.SelectionPointer{Kind: selection.SelectionPointerDown, At: now})
	gesture.update(selection.SelectionPointer{Kind: selection.SelectionPointerSourceChanged})
	if !gesture.update(selection.SelectionPointer{
		Kind: selection.SelectionPointerUp, At: now.Add(time.Second), Point: mygo.Point{X: 10},
	}) {
		t.Fatal("activating the source interrupted the drag")
	}
}

func TestSelectionButtonClick(t *testing.T) {
	clicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		renderSelectionButton(c, func() { clicks++ })
	}, selectionButtonSize, selectionButtonSize)
	tester.Frame()
	// A native theme background would bring back the square around the mark.
	frame := tester.Image()
	if frame.RGBAAt(1, 1).A != 0 || frame.RGBAAt(selectionButtonSize/2, selectionButtonSize/2).A == 0 {
		t.Fatal("the mark should be visible on a transparent background")
	}
	if clicks != 0 {
		t.Fatal("showing the button started translation")
	}
	if err := tester.Click("翻译选中文字"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("click triggered translation %d times", clicks)
	}
}

func TestSelectionButtonPositionFitsDisplay(t *testing.T) {
	work := mygo.Rectangle{X: -500, Y: 30, Width: 500, Height: 400}
	point := mygo.Point{X: -2, Y: 428}
	got := selectionButtonPosition(point, work)
	if got != (mygo.Point{X: -40, Y: 390}) {
		t.Fatalf("button position = %+v, want it flipped away from both display edges", got)
	}
}

func TestSelectionButtonExpiresAfterContinuousHide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b selectionButton
		posted := make(chan func(), 1)
		destroyed := 0
		hide := func() {
			b.expireAfterHide(func(fn func()) { posted <- fn }, func() { destroyed++ })
		}
		hide()
		time.Sleep(75 * time.Second)
		hide() // A repeated hide keeps the original deadline.
		time.Sleep(15 * time.Second)
		synctest.Wait()
		if len(posted) == 0 {
			t.Fatal("repeated hide extended expiry")
		}
		stale := <-posted
		// The button can reopen and hide again before the queued UI callback runs.
		b.cancelExpiry()
		hide()
		stale()
		time.Sleep(90*time.Second - time.Second)
		synctest.Wait()
		if destroyed != 0 || len(posted) != 0 {
			t.Fatal("old expiry destroyed the reused button")
		}
		time.Sleep(time.Second)
		(<-posted)()
		if destroyed != 1 {
			t.Fatal("hidden button was not destroyed")
		}
	})
}
