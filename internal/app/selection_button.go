package app

import (
	"context"
	"errors"
	"hash/maphash"
	"log"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/platform"
	"sotto/internal/selection"
	"sotto/resources"
)

const (
	selectionButtonSize        = 30
	touchDrift                 = 8
	selectionButtonIdleTimeout = 30 * time.Second
)

var selectionButtonIcon = ui.MustParseSVG(resources.SelectionButtonMark)

// The selection button and its pending probe belong to the main thread.
type selectionButton struct {
	win           *mygo.Window
	expiry        *time.Timer
	watch         *selectionButtonWatch
	cancel        context.CancelFunc
	pending       *confirmedButtonSelection
	gesture       selectionButtonGesture
	ignoreThrough uint64
}

type selectionButtonWatch struct {
	stop             func()
	latest           atomic.Pointer[selectionPointerInput]
	lastCancel       atomic.Uint64
	lastSourceChange atomic.Uint64
}

type selectionPointerInput struct {
	selection.SelectionPointer
	version uint64
}

func (a *application) updateSelectionButton() {
	b := &a.selectionButton
	if !a.settings().Selection.ShowButton {
		b.shutdown()
		return
	}
	if b.watch != nil || a.isQuitting() {
		return
	}
	watch := &selectionButtonWatch{}
	input := make(chan selectionPointerInput, 32)
	done := make(chan struct{})
	stop, err := selection.WatchSelectionPointer(func(event selection.SelectionPointer) {
		watch.enqueue(input, event)
	})
	if err != nil {
		if !errors.Is(err, selection.ErrUnsupported) {
			log.Printf("watch selection button input: %v", err)
		}
		return
	}
	watch.stop = func() { close(done); stop() }
	b.watch = watch
	b.ignoreThrough = 0
	go func() {
		for {
			select {
			case <-done:
				return
			case event := <-input:
				mygo.RunOnMain(func() { a.handleSelectionPointer(watch, event) })
			}
		}
	}()
}

func (watch *selectionButtonWatch) version() uint64 {
	if last := watch.latest.Load(); last != nil {
		return last.version
	}
	return 0
}

func (watch *selectionButtonWatch) enqueue(input chan<- selectionPointerInput, event selection.SelectionPointer) {
	// Publish kind and generation together. A promoted release can race
	// a native event but must never supersede it without another press.
	next := selectionPointerInput{SelectionPointer: event, version: 1}
	for {
		last := watch.latest.Load()
		if last != nil {
			if event.Touch && event.Kind == selection.SelectionPointerUp && last.Kind == selection.SelectionTouchChanged {
				return
			}
			next.version = last.version + 1
		}
		if watch.latest.CompareAndSwap(last, &next) {
			break
		}
	}
	switch event.Kind {
	case selection.SelectionPointerCancel:
		advanceSelectionVersion(&watch.lastCancel, next.version)
	case selection.SelectionPointerSourceChanged, selection.SelectionTouchChanged:
		// Foreground and UIA notifications can race on different threads.
		advanceSelectionVersion(&watch.lastSourceChange, next.version)
	}
	select {
	case input <- next:
		return
	default:
	}

	// A dropped edge makes pending input ambiguous. Publish the same
	// invalidation used for keyboard, scroll, and foreground changes.
	advanceSelectionVersion(&watch.lastCancel, next.version)
	select {
	case input <- next:
	default: // Queued input will apply the invalidation when the UI catches up.
	}
}

func advanceSelectionVersion(counter *atomic.Uint64, version uint64) {
	for previous := counter.Load(); previous < version; previous = counter.Load() {
		if counter.CompareAndSwap(previous, version) {
			return
		}
	}
}

func (b *selectionButton) dismiss() {
	if b.watch != nil {
		b.ignoreThrough = b.watch.version()
	}
	b.resetGesture()
}

func (b *selectionButton) resetGesture() {
	b.hide()
	b.gesture = selectionButtonGesture{}
}

func (b *selectionButton) hide() {
	b.discardSelection()
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	if b.win != nil {
		b.win.Hide()
	}
}

func (b *selectionButton) discardSelection() {
	b.pending.release()
	b.pending = nil
}

// Window events and posted expiry checks run on the main thread. Repeated
// input while hidden does not restart the deadline.
func (b *selectionButton) expireAfterHide(post func(func()), destroy func()) {
	if b.expiry != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(selectionButtonIdleTimeout, func() {
		post(func() {
			if b.expiry == timer {
				b.expiry = nil
				destroy()
			}
		})
	})
	b.expiry = timer
}

func (b *selectionButton) cancelExpiry() {
	if b.expiry != nil {
		b.expiry.Stop()
		b.expiry = nil
	}
}

func (b *selectionButton) shutdown() {
	b.dismiss()
	if b.watch != nil {
		b.watch.stop()
		b.watch = nil
	}
	if b.win != nil {
		b.win.Destroy()
		b.win = nil
	}
}

func (a *application) handleSelectionPointer(watch *selectionButtonWatch, event selectionPointerInput) {
	b := &a.selectionButton
	if b.watch != watch || a.isQuitting() || !b.acceptPointerInput(event.version) {
		return
	}
	if event.Kind == selection.SelectionPointerSourceChanged {
		b.hide()
		b.gesture.update(event.SelectionPointer)
		return
	}
	// Gesture matching uses DIPs and consumes the press. Preserve the
	// original release point for native hit testing on mixed-DPI displays.
	release := event.SelectionPointer
	event.Point = selection.SelectionPointerScreenPoint(event.Point)
	nativeChange := event.Kind == selection.SelectionTouchChanged
	if !nativeChange && b.win != nil && b.win.IsVisible() && selectionButtonContains(b.win.Bounds(), event.Point) {
		return
	}
	if event.Kind == selection.SelectionPointerDown || nativeChange {
		b.gesture.rememberSelection(event.SelectionPointer, b.pending)
		b.hide()
	}
	gesture := b.gesture
	if !b.gesture.update(event.SelectionPointer) || event.version != watch.version() {
		return
	}

	// Give the source app time to commit the selection after mouse-up.
	// Cancellation covers a new gesture, a hotkey entry, and shutdown.
	ctx, cancel := context.WithDeadline(context.Background(), event.At.Add(selectionReadTimeout))
	b.cancel = cancel
	cfg := a.settings()
	read, checkSource := selection.PreparePassive(cfg.Selection.ProtectClipboard, gesture.down, release)
	if !cfg.Translation.IsMinimal() {
		ctx = selection.WithReplacement(ctx)
	}
	go func() {
		defer cancel()
		sel, ok := readSelectionForButton(ctx, read)
		if !ok {
			return
		}
		// RunOnMain can drop an invocation after the UI loop has stopped.
		defer func() { sel.Replacement.Close() }()
		point := selectionButtonAnchor(event.SelectionPointer, sel)
		if gesture.retainedAfterPan(event.SelectionPointer, sel.Text) {
			return
		}
		mygo.RunOnMain(func() {
			if b.watch == watch && !a.isQuitting() && checkSource(ctx) == nil && event.version == watch.version() {
				a.showSelectionButton(point, event.Touch, watch.confirmedSelection(event.version, sel, checkSource))
				sel.Replacement = nil
			}
		})
	}()
}

func selectionButtonAnchor(event selection.SelectionPointer, sel selection.Selection) mygo.Point {
	// A suppressed mouse cursor can still be on another monitor.
	if event.Kind == selection.SelectionTouchChanged && sel.HasRect {
		return mygo.Point{X: sel.Rect.X + sel.Rect.W, Y: sel.Rect.Y + sel.Rect.H}
	}
	return event.Point
}

func (b *selectionButton) acceptPointerInput(version uint64) bool {
	if canceled := b.watch.lastCancel.Load(); canceled > b.ignoreThrough {
		b.ignoreThrough = canceled
		b.resetGesture()
	}
	// Different hook threads can finish enqueueing out of order.
	if version <= b.ignoreThrough {
		return false
	}
	b.ignoreThrough = version
	return true
}

func readSelectionForButton(ctx context.Context, read func(context.Context) (selection.Selection, error)) (selection.Selection, bool) {
	// A low-level mouse hook can report mouse-up before the app handles it.
	// Read once so a missing selection can trigger at most one simulated copy.
	select {
	case <-ctx.Done():
		return selection.Selection{}, false
	case <-time.After(75 * time.Millisecond):
	}
	if ctx.Err() != nil {
		return selection.Selection{}, false
	}
	sel, err := read(ctx)
	if err != nil || ctx.Err() != nil {
		sel.Replacement.Close()
		return selection.Selection{}, false
	}
	if selectionText(sel.Text) == "" {
		sel.Replacement.Close()
		return selection.Selection{}, false
	}
	return sel, true
}

type confirmedButtonSelection struct {
	selection selection.Selection
	check     func(context.Context) error
}

func (watch *selectionButtonWatch) confirmedSelection(version uint64, sel selection.Selection, checkSource func(context.Context) error) *confirmedButtonSelection {
	return &confirmedButtonSelection{selection: sel, check: func(ctx context.Context) error {
		if err := checkSource(ctx); err != nil {
			return err
		}
		// An input event can invalidate the selection before its dismissal
		// is processed on the UI thread.
		if max(watch.lastCancel.Load(), watch.lastSourceChange.Load()) > version {
			return selection.ErrSourceChanged
		}
		return nil
	}}
}

func (s *confirmedButtonSelection) grab(ctx context.Context) (selection.Selection, error) {
	if err := s.check(ctx); err != nil {
		s.release()
		return selection.Selection{}, err
	}
	sel := s.selection
	s.selection.Replacement = nil
	return sel, nil
}

func (s *confirmedButtonSelection) release() {
	if s != nil {
		s.selection.Replacement.Close()
		s.selection.Replacement = nil
	}
}

func (a *application) showSelectionButton(point mygo.Point, touch bool, pending *confirmedButtonSelection) {
	b := &a.selectionButton
	work := mygo.Screen.DisplayNearestPoint(point).WorkArea
	bounds := selectionButtonBounds(point, work, touch)
	if b.win == nil {
		var w *mygo.Window
		translate := func() {
			if b.win == w && w.IsVisible() && b.pending != nil && a.settings().Selection.ShowButton && !a.isQuitting() {
				// Transfer ownership before the entry dismisses the button.
				pending := b.pending
				b.pending = nil
				a.startEntryWithSelection("selection", pending.grab)
			}
		}
		w = mygo.NewWindow(mygo.WindowOptions{
			Title: "划词翻译", Hidden: true, Panel: true,
			Width: bounds.Width, Height: bounds.Height, UseContentSize: true,
			Frameless: true, DisableResize: true, Transparent: true,
			// MyGo's internal/windows/window.go adds SWP_NOMOVE in wmWindowPosChanging
			// for immovable windows, which also blocks our SetBounds call.
			DisableMove:   runtime.GOOS == "darwin",
			DisableShadow: true,
			Content:       ui.View(func(c *ui.Context) { renderSelectionButton(c, translate) }),
		})
		if err := platform.ConfigureSelectionButtonWindow(w, translate); err != nil {
			log.Printf("configure selection button window: %v", err)
			pending.release()
			w.Destroy()
			return
		}
		b.win = w
		w.OnHide(func() { b.expireAfterHide(mygo.RunOnMain, w.Destroy) })
		w.OnShow(b.cancelExpiry)
		w.OnClosed(func() {
			if b.win == w {
				b.cancelExpiry()
				b.win = nil
				b.discardSelection()
			}
		})
	}
	b.discardSelection()
	b.pending = pending
	b.win.SetBounds(bounds)
	b.win.ShowInactive()
}

func renderSelectionButton(c *ui.Context, translate func()) {
	c.Root().Background(ui.Transparent)
	theme := c.Theme()
	button := ui.ButtonBase(c).Fill().Center().Label("翻译选中文字").OnClick(translate)
	background := theme.Surface
	if button.Hovered() {
		background = theme.SurfaceHover
	}
	button.Children(func() {
		ui.Box(c).Size(20, 20).Center().Radius(5).Background(background).Border(1, theme.Border).Children(func() {
			ui.Icon(c, selectionButtonIcon).Size(14, 14).TextColor(theme.Text)
		})
	})
}

var touchTextSeed = maphash.MakeSeed()

type selectionButtonGesture struct {
	previousText uint64
	down         selection.SelectionPointer
	lastTap      selection.SelectionPointer
}

// Remember only a fingerprint, even when the original selection was
// made with a mouse. Later pans can leave it selected with no button.
func (g *selectionButtonGesture) rememberSelection(event selection.SelectionPointer, pending *confirmedButtonSelection) {
	if event.Kind == selection.SelectionPointerDown && event.Touch && pending != nil {
		g.previousText = maphash.String(touchTextSeed, pending.selection.Text)
	}
}

// A fresh UIA change, hold or double tap can still select the same word.
func (g selectionButtonGesture) retainedAfterPan(up selection.SelectionPointer, text string) bool {
	return up.Touch && up.Kind == selection.SelectionPointerUp && !up.Hold &&
		!selectionButtonNear(g.down.Point, up.Point, touchDrift) &&
		g.previousText != 0 && g.previousText == maphash.String(touchTextSeed, text)
}

func (g *selectionButtonGesture) update(event selection.SelectionPointer) bool {
	switch event.Kind {
	case selection.SelectionTouchChanged:
		*g = selectionButtonGesture{}
		return true
	case selection.SelectionPointerSourceChanged:
		g.previousText = 0
		// A drag that starts in an inactive app can give it focus on mouse-down.
		g.lastTap = selection.SelectionPointer{}
		return false
	case selection.SelectionPointerDown:
		if !event.Touch {
			g.previousText = 0
		}
		g.down = event
		return false
	case selection.SelectionPointerUp:
		// Consume the press below, even for a mismatched release.
	default:
		*g = selectionButtonGesture{}
		return false
	}
	down, previous := g.down, g.lastTap
	*g = selectionButtonGesture{previousText: g.previousText}
	if down.At.IsZero() || down.Touch != event.Touch || down.Hold != event.Hold {
		return false
	}
	tolerance := 5
	if event.Touch {
		// Allow finger drift on both taps. Windows may report the two
		// edges together after it has already recognized a hold.
		tolerance = touchDrift
		if event.Hold || event.At.Sub(down.At) >= 500*time.Millisecond && selectionButtonNear(down.Point, event.Point, tolerance) {
			return true
		}
	}
	if !selectionButtonNear(down.Point, event.Point, tolerance) {
		return true
	}
	g.lastTap = event
	gap := event.At.Sub(previous.At)
	return previous.Touch == event.Touch && gap > 0 && gap <= 500*time.Millisecond &&
		selectionButtonNear(previous.Point, event.Point, tolerance)
}

func selectionButtonNear(a, b mygo.Point, distance int) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx >= -distance && dx <= distance && dy >= -distance && dy <= distance
}

func selectionButtonContains(bounds mygo.Rectangle, point mygo.Point) bool {
	return point.X >= bounds.X && point.X < bounds.X+bounds.Width &&
		point.Y >= bounds.Y && point.Y < bounds.Y+bounds.Height
}

func selectionButtonBounds(point mygo.Point, work mygo.Rectangle, touch bool) mygo.Rectangle {
	size, gap := selectionButtonSize, 8
	if touch {
		// Expand the transparent tap target and leave room for the selection handle.
		size, gap = 44, 16
	}
	x, y := point.X+gap, point.Y+gap
	if x+size > work.X+work.Width {
		x = point.X - gap - size
	}
	if y+size > work.Y+work.Height {
		y = point.Y - gap - size
	}
	if work.Width > 0 && work.Height > 0 {
		x = max(work.X, min(x, work.X+work.Width-size))
		y = max(work.Y, min(y, work.Y+work.Height-size))
	}
	return mygo.Rectangle{X: x, Y: y, Width: size, Height: size}
}
