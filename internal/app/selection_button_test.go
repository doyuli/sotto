package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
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
		{name: "protected clipboard", err: selection.ErrClipboardBackupRequired},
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
	want := selection.Selection{Text: "selected editor text", Via: "clipboard", ClipboardRestore: selection.ClipboardRestoreSkipped, Replacement: &selection.Replacement{}}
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
	watch.invalidateThrough(2)
	if got, err := grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
		t.Fatalf("canceled selection returned %+v, err = %v", got, err)
	}
	grab = watch.confirmedSelection(2, want, func(context.Context) error { return nil }).grab
	watch.version.Store(2)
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
	extend := pointer(down, 3*time.Second, point)
	extend.Shift = true
	gesture.update(extend)
	if !gesture.update(pointer(up, 4*time.Second, point)) {
		t.Fatal("Shift-click did not probe the extended range")
	}
}

func TestToolbarDeferredCapabilities(t *testing.T) {
	cfg := config.SelectionSettings{Actions: []config.SelectionAction{
		{ID: config.SelectTranslate, Enabled: true}, {ID: config.SelectPaste, Enabled: true}, {ID: config.SelectReplace, Enabled: true},
	}}
	probe := selection.Selection{Deferred: &selection.DeferredSelection{Read: func(context.Context) (selection.Selection, error) {
		t.Fatal("showing actions triggered a copy")
		return selection.Selection{}, nil
	}}}
	if actions := visibleSelectionActions(cfg, probe); !slices.Contains(actions, config.SelectPaste) || !slices.Contains(actions, config.SelectReplace) {
		t.Fatal(actions)
	}
	// A disabled application menu could hide Paste even on an editable target.
	probe.ClipboardRestore = selection.ClipboardRestoreFailed
	if actions := visibleSelectionActions(cfg, probe); slices.Contains(actions, config.SelectPaste) || !slices.Contains(actions, config.SelectReplace) {
		t.Fatal(actions)
	}
	probe.ClipboardRestore = selection.ClipboardRestoreOK
	probe.EditBlocked = true
	if actions := visibleSelectionActions(cfg, probe); !slices.Equal(actions, []string{config.SelectTranslate}) {
		t.Fatal(actions)
	}
}

func TestReplacementRevokedByInput(t *testing.T) {
	for _, kind := range []selection.SelectionPointerKind{selection.SelectionPointerSourceChanged, selection.SelectionPointerDown, selection.SelectionPointerCancel} {
		var gate entryGate
		task := gate.begin(true)
		watch := &selectionButtonWatch{}
		task.watchReplacement(watch)
		watch.enqueue(make(chan selectionPointerInput, 1), selection.SelectionPointer{Kind: kind})
		err := task.applyTranslation("old", "new", func(context.Context, string) error {
			t.Fatal("wrote after losing the original selection")
			return nil
		})
		if !errors.Is(err, selection.ErrSourceChanged) || !task.Valid() {
			t.Fatalf("input %v: %v", kind, err)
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
		renderSelectionButton(c, []string{"translate"}, false, false, func(int) { clicks++ })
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
	if err := tester.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("click triggered translation %d times", clicks)
	}
}

func TestSelectionButtonPositionFitsDisplay(t *testing.T) {
	work := mygo.Rectangle{X: -500, Y: 30, Width: 500, Height: 400}
	point := mygo.Point{X: -2, Y: 428}
	if got := selectionButtonPosition(point, work, 5*selectionButtonSize); got != (mygo.Point{X: -160, Y: 390}) {
		t.Fatalf("toolbar off screen: %+v", got)
	}
	got := selectionButtonPosition(point, work, selectionButtonSize)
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

func TestSelectionToolbarClick(t *testing.T) {
	// Filtering an unavailable action must not change the meaning of the next button.
	cfg := config.SelectionSettings{Actions: []config.SelectionAction{
		{ID: config.SelectPaste, Enabled: true},
		{ID: config.SelectCopy, Enabled: true},
		{ID: config.SelectReplace, Enabled: true},
		{ID: "unknown", Enabled: true},
		{ID: config.SelectTranslate, Enabled: true},
	}}
	ids := visibleSelectionActions(cfg, selection.Selection{})
	if !slices.Equal(ids, []string{"copy", "translate"}) {
		t.Fatal(ids)
	}
	var got []string
	tt := ui.NewTester(func(c *ui.Context) {
		renderSelectionButton(c, ids, false, false, func(i int) { got = append(got, ids[i]) })
	}, len(ids)*selectionButtonSize, selectionButtonSize)
	tt.Frame()
	tt.Press(15, 15)
	tt.Move(45, 15)
	tt.Release(45, 15)
	for _, label := range []string{"翻译", "复制"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(got, []string{"translate", "copy"}) {
		t.Fatal(got)
	}
	sel := selection.Selection{Replacement: &selection.Replacement{}}
	if got := visibleSelectionActions(cfg, sel); !slices.Equal(got, []string{"paste", "copy", "translateReplace", "translate"}) {
		t.Fatal(got)
	}
	// An ownerless copy leaves a usable clipboard. An incomplete write may not.
	sel.ClipboardRestore = selection.ClipboardRestoreSkipped
	if !slices.Contains(visibleSelectionActions(cfg, sel), "paste") {
		t.Fatal("paste hidden after a skipped restore")
	}
	sel.ClipboardRestore = selection.ClipboardRestoreFailed
	if slices.Contains(visibleSelectionActions(cfg, sel), "paste") {
		t.Fatal("paste offered with a failed clipboard restore")
	}
}

func TestSelectionToolbarPlayback(t *testing.T) {
	// Stopping speech should remain possible after other actions change its position.
	actions := []string{"translate", "translateReplace", "speak", "copy", "paste"}
	var speaking, waiting bool
	tt := ui.NewTester(func(c *ui.Context) {
		renderSelectionButton(c, actions, speaking, waiting, func(index int) {
			if actions[index] == "speak" {
				speaking = !speaking
			}
		})
	}, selectionButtonSize*len(actions), selectionButtonSize)
	tt.Frame()
	if err := tt.Click("朗读"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("停止朗读"); err != nil {
		t.Fatal(err)
	}
	if speaking {
		t.Fatal("playback did not stop")
	}
	waiting = true
	if err := tt.Click("朗读"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消合成"); err != nil || speaking {
		t.Fatalf("cancel while waiting: %v", err)
	}
}

func TestSelectionToolbarUnavailableActions(t *testing.T) {
	// A terminal with no safe Copy chord must not show an empty toolbar.
	cfg := config.SelectionSettings{Actions: []config.SelectionAction{
		{ID: config.SelectReplace, Enabled: true},
		{ID: config.SelectPaste, Enabled: true},
		{ID: config.SelectCopy, Enabled: true},
	}}
	sel := selection.Selection{CopyUnavailable: true}
	if got := visibleSelectionActions(cfg, sel); len(got) != 0 {
		t.Fatalf("offered unavailable actions %v", got)
	}
	cfg.Actions = append(cfg.Actions, config.SelectionAction{ID: config.SelectSpeak, Enabled: true})
	if got := visibleSelectionActions(cfg, sel); !slices.Equal(got, []string{config.SelectSpeak}) {
		t.Fatalf("lost available actions %v", got)
	}
}

func TestSelectionButtonDeferredText(t *testing.T) {
	// WPS can hide its own toolbar on Copy. Read only after a text action,
	// and discard the result if the user changed sources in the meantime.
	synctest.Test(t, func(t *testing.T) {
		watch := &selectionButtonWatch{}
		reads := 0
		deferred := &selection.DeferredSelection{Read: func(context.Context) (selection.Selection, error) {
			reads++
			return selection.Selection{Text: "selected", Via: "clipboard"}, nil
		}}
		sel, show := readSelectionForButton(t.Context(), func(context.Context) (selection.Selection, error) {
			return selection.Selection{Deferred: deferred}, nil
		})
		if !show || reads != 0 {
			t.Fatalf("show=%t, reads=%d", show, reads)
		}
		check := func(ctx context.Context) error { return ctx.Err() }
		pending := watch.confirmedSelection(1, sel, check)
		if got, err := pending.grab(t.Context()); err != nil || got.Text != "selected" || reads != 1 {
			t.Fatalf("grab=%+v, %v, reads=%d", got, err, reads)
		}
		watch.invalidateThrough(2)
		if _, err := watch.confirmedSelection(1, sel, check).grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || reads != 1 {
			t.Fatal("read after cancellation")
		}
		deferred.Read = func(context.Context) (selection.Selection, error) {
			watch.invalidateThrough(3)
			return selection.Selection{Text: "stale"}, nil
		}
		if got, err := watch.confirmedSelection(2, sel, check).grab(t.Context()); !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" {
			t.Fatal("returned stale text")
		}
	})
}

func TestDeferredSelectionSpeech(t *testing.T) {
	// Repeated speech clicks used to queue multiple copies of the same selection.
	for _, dismiss := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var a application
			b := &a.selectionButton
			reads, plays := 0, 0
			started, resume := make(chan struct{}), make(chan struct{})
			sel := selection.Selection{SourceAppID: "editor", Deferred: &selection.DeferredSelection{Read: func(ctx context.Context) (selection.Selection, error) {
				reads++
				close(started)
				<-resume
				return selection.Selection{Text: "selected", Replacement: &selection.Replacement{}}, ctx.Err()
			}}}
			b.pending = (&selectionButtonWatch{}).confirmedSelection(1, sel, func(ctx context.Context) error { return ctx.Err() })
			b.readForSpeech(b.pending, func(f func()) { f() }, func() { plays++ })
			<-started
			a.runSelectionAction(config.SelectSpeak)
			if dismiss {
				b.dismiss()
			}
			close(resume)
			synctest.Wait()
			if reads != 1 || dismiss && (plays != 0 || b.pending != nil) {
				t.Fatalf("reads=%d plays=%d pending=%v", reads, plays, b.pending)
			}
			if !dismiss {
				got, err := b.pending.grab(t.Context())
				defer got.Replacement.Close()
				if err != nil || plays != 1 || reads != 1 || got.Text != "selected" || !got.CanEdit() || got.SourceAppID != sel.SourceAppID {
					t.Fatalf("after speech: selection=%+v err=%v plays=%d reads=%d", got, err, plays, reads)
				}
			}
		})
	}
}

// Once a click hides the toolbar, the next drag can reach the input hook
// before the worker has read the original selection.
func TestDeferredSelectionAfterToolbarClick(t *testing.T) {
	for _, when := range []string{"unchanged", "queued", "reading"} {
		t.Run(when, func(t *testing.T) {
			var a application
			watch := &selectionButtonWatch{}
			a.selectionButton.watch = watch
			input := make(chan selectionPointerInput, 4)
			drag := func() { watch.enqueue(input, selection.SelectionPointer{Kind: selection.SelectionPointerDown}) }
			reads := 0
			sel := selection.Selection{Deferred: &selection.DeferredSelection{Read: func(context.Context) (selection.Selection, error) {
				reads++
				if when == "reading" {
					drag()
				}
				return selection.Selection{Text: "selected"}, nil
			}}}
			a.selectionButton.pending = watch.confirmedSelection(0, sel, func(ctx context.Context) error { return ctx.Err() })
			watch.enqueue(input, selection.SelectionPointer{Kind: selection.SelectionPointerDown})
			watch.enqueue(input, selection.SelectionPointer{Kind: selection.SelectionPointerUp})
			pending := a.takeButtonSelection(config.SelectTranslate)
			if when == "queued" {
				drag()
			}
			got, err := pending.grab(t.Context())
			if when == "unchanged" {
				if err != nil || got.Text != "selected" || reads != 1 {
					t.Fatalf("toolbar click canceled its own read: %+v, %v, reads=%d", got, err, reads)
				}
			} else if !errors.Is(err, selection.ErrSourceChanged) || got.Text != "" || (when == "queued" && reads != 0) {
				t.Fatalf("new gesture returned %+v, %v, reads=%d", got, err, reads)
			}
		})
	}
}
