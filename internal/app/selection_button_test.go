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
	want := selection.Selection{Text: "selected editor text", Via: "clipboard", ClipboardNotRestored: true, Replacement: &selection.Replacement{}}
	defer want.Replacement.Close()
	var sourceErr error
	grab := watch.confirmedSelection(1, want, func(context.Context) error { return sourceErr }).grab
	if got, err := grab(t.Context()); err != nil || got != want {
		t.Fatalf("clicked selection = %+v, err = %v", got, err)
	}
	sourceErr = selection.ErrSourceChanged
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("changed source returned %+v, err = %v", got, err)
	}
	sourceErr = nil
	advanceSelectionVersion(&watch.lastCancel, 2)
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("canceled selection returned %+v, err = %v", got, err)
	}
	grab = watch.confirmedSelection(2, want, func(context.Context) error { return nil }).grab
	watch.latest.Store(&selectionPointerInput{version: 2})
	watch.enqueue(make(chan selectionPointerInput, 1), selection.SelectionPointer{Kind: selection.SelectionPointerSourceChanged})
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("queued source change returned %+v, err = %v", got, err)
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
	})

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

func TestSelectionButtonTouchGesture(t *testing.T) {
	// A stationary finger hold used to be discarded as a single mouse click.
	now := time.Unix(1, 0)
	for _, tc := range []struct {
		name     string
		touch    bool
		hold     bool
		duration time.Duration
		dx       int
		want     bool
	}{
		{"tap", true, false, 50 * time.Millisecond, 0, false},
		{"tap with finger drift", true, false, 50 * time.Millisecond, 7, false},
		{"short mouse drag", false, false, 50 * time.Millisecond, 7, true},
		{"hold", true, false, time.Second, 0, true},
		{"promoted hold", true, true, time.Millisecond, 0, true},
		{"drag handle", true, false, 100 * time.Millisecond, 30, true},
		{"mouse hold", false, false, time.Second, 0, false},
	} {
		var g selectionButtonGesture
		g.update(selection.SelectionPointer{Kind: selection.SelectionPointerDown, At: now, Touch: tc.touch, Hold: tc.hold})
		up := selection.SelectionPointer{Kind: selection.SelectionPointerUp, Touch: tc.touch, Hold: tc.hold, At: now.Add(tc.duration), Point: mygo.Point{X: tc.dx}}
		if got := g.update(up); got != tc.want {
			t.Errorf("%s: probe=%t, want %t", tc.name, got, tc.want)
		}
		if g.update(up) {
			t.Errorf("%s: duplicate release triggered a second probe", tc.name)
		}
	}
}

func TestSelectionButtonRejectsUnmatchedTouchRelease(t *testing.T) {
	// A delayed right-button release must not turn a new left tap into a hold.
	now := time.Unix(1, 0)
	var g selectionButtonGesture
	g.update(selection.SelectionPointer{Kind: selection.SelectionPointerDown, At: now, Touch: true})
	if g.update(selection.SelectionPointer{Kind: selection.SelectionPointerUp, At: now.Add(time.Millisecond), Touch: true, Hold: true}) {
		t.Fatal("unmatched hold release triggered a probe")
	}
}

func TestSelectionButtonDoubleTap(t *testing.T) {
	// A finger tap and a mouse click must not combine into a double tap.
	var g selectionButtonGesture
	now := time.Unix(1, 0)
	for i, touch := range []bool{false, true, true} {
		at := now.Add(time.Duration(i) * 100 * time.Millisecond)
		point := mygo.Point{X: i * 7}
		g.update(selection.SelectionPointer{Kind: selection.SelectionPointerDown, At: at, Touch: touch, Point: point})
		up := selection.SelectionPointer{Kind: selection.SelectionPointerUp, At: at.Add(time.Millisecond), Touch: touch, Point: point}
		if g.update(up) != (i == 2) {
			t.Fatalf("unexpected selection probe decision on tap %d", i+1)
		}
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

func TestSelectionButtonTouchTarget(t *testing.T) {
	// The padding around the visible mark must accept taps too.
	bounds := selectionButtonBounds(mygo.Point{}, mygo.Rectangle{Width: 800, Height: 600}, true)
	clicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		renderSelectionButton(c, func() { clicks++ })
	}, bounds.Width, bounds.Height)
	tester.Frame()
	tester.FingerDown(4, 4)
	tester.FingerUp(4, 4)
	if clicks != 1 {
		t.Fatalf("tap in the button padding triggered translation %d times", clicks)
	}
}

func TestSelectionButtonPositionFitsDisplay(t *testing.T) {
	work := mygo.Rectangle{X: -500, Y: 30, Width: 500, Height: 400}
	point := mygo.Point{X: -2, Y: 428}
	got := selectionButtonBounds(point, work, false)
	if got.X != -40 || got.Y != 390 {
		t.Fatalf("button position = %+v, want it flipped away from both display edges", got)
	}
	// A larger tap target must still fit when the finger is near a corner.
	touch := selectionButtonBounds(point, work, true)
	if touch.Width <= got.Width || touch.Height <= got.Height || touch.X+touch.Width > point.X || touch.Y+touch.Height > point.Y {
		t.Fatalf("touch target overlaps the selection handle or did not grow: %+v", touch)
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
		time.Sleep(selectionButtonIdleTimeout / 2)
		hide() // A repeated hide keeps the original deadline.
		time.Sleep(selectionButtonIdleTimeout / 2)
		synctest.Wait()
		if len(posted) == 0 {
			t.Fatal("repeated hide extended expiry")
		}
		stale := <-posted
		// The button can reopen and hide again before the queued UI callback runs.
		b.cancelExpiry()
		hide()
		stale()
		time.Sleep(selectionButtonIdleTimeout - time.Second)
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

func TestSelectionButtonNativeTouchChange(t *testing.T) {
	// Chromium can consume both mouse edges. A handle drag must also
	// invalidate the previous text before the UI processes the new event.
	now := time.Unix(1, 0)
	change := selection.SelectionPointer{Kind: selection.SelectionTouchChanged, Touch: true, At: now}
	var g selectionButtonGesture
	if !g.update(change) {
		t.Fatal("no probe without promoted mouse events")
	}
	sel := selection.Selection{Text: "old", HasRect: true, Rect: selection.Rect{X: -250, Y: 40, W: 100, H: 16}}
	if got := selectionButtonAnchor(change, sel); got != (mygo.Point{X: -150, Y: 56}) {
		t.Fatalf("button did not follow the native text on the second display: %v", got)
	}
	watch := &selectionButtonWatch{}
	pending := watch.confirmedSelection(0, sel, func(context.Context) error { return nil })
	input := make(chan selectionPointerInput, 4)
	watch.enqueue(input, change)
	if _, err := pending.grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) {
		t.Fatalf("previous selection survived a handle drag: %v", err)
	}
	notification := <-input
	up := selection.SelectionPointer{Kind: selection.SelectionPointerUp, Touch: true, At: now.Add(time.Millisecond)}
	watch.enqueue(input, up)
	if len(input) != 0 || notification.version != watch.version() || g.update(up) {
		t.Fatal("trailing release superseded the native selection")
	}
	// A new contact must still work when the browser promotes both edges.
	down := selection.SelectionPointer{Kind: selection.SelectionPointerDown, Touch: true, At: now}
	up.Point.X = 50
	watch.enqueue(input, down)
	watch.enqueue(input, up)
	if len(input) != 2 || g.update((<-input).SelectionPointer) || !g.update((<-input).SelectionPointer) {
		t.Fatal("native selection suppressed the next drag")
	}
}

func TestSelectionButtonConcurrentTouchSignals(t *testing.T) {
	// UIA and IA2 may race the promoted release. Only the latest native
	// notification should be eligible to publish the read.
	var watch selectionButtonWatch
	input := make(chan selectionPointerInput, 4)
	watch.enqueue(input, selection.SelectionPointer{Kind: selection.SelectionPointerDown, Touch: true})
	done := make(chan struct{}, 3)
	for _, kind := range []selection.SelectionPointerKind{selection.SelectionPointerUp, selection.SelectionTouchChanged, selection.SelectionTouchChanged} {
		go func() {
			watch.enqueue(input, selection.SelectionPointer{Kind: kind, Touch: true})
			done <- struct{}{}
		}()
	}
	for range 3 {
		<-done
	}
	close(input)
	var latest selectionPointerInput
	for event := range input {
		if event.version > latest.version {
			latest = event
		}
	}
	if latest.Kind != selection.SelectionTouchChanged || latest.version != watch.version() || latest.version != watch.lastSourceChange.Load() {
		t.Fatal("promoted release displaced a native selection change")
	}
}

func TestSelectionButtonDropsLateInput(t *testing.T) {
	// A delayed UIA callback must not hide a newer result.
	b := selectionButton{watch: &selectionButtonWatch{}}
	if !b.acceptPointerInput(2) || b.acceptPointerInput(1) || !b.acceptPointerInput(3) {
		t.Fatal("out-of-order events replaced the latest gesture")
	}
}

func TestSelectionButtonTouchPan(t *testing.T) {
	// Scrolling can leave the old range selected in the document.
	var g selectionButtonGesture
	down := selection.SelectionPointer{Kind: selection.SelectionPointerDown, Touch: true, At: time.Unix(1, 0)}
	const old, extended = "old", "extended"
	pending := &confirmedButtonSelection{selection: selection.Selection{Text: old}}
	up := selection.SelectionPointer{Kind: selection.SelectionPointerUp, Touch: true, At: down.At.Add(time.Second / 4), Point: mygo.Point{Y: 100}}
	for range 2 {
		g.rememberSelection(down, pending)
		pending = nil
		g.update(down)
		gesture := g
		if !g.update(up) || !gesture.retainedAfterPan(up, old) || gesture.retainedAfterPan(up, extended) {
			t.Fatal("pan and selection handle drag were not distinguished")
		}
	}
	up.Point = down.Point
	up.Hold = true
	if g.retainedAfterPan(up, old) {
		t.Fatal("deliberate hold on the same word was suppressed")
	}
}
