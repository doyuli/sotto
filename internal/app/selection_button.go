package app

import (
	"context"
	"errors"
	"log"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/platform"
	"sotto/internal/selection"
)

const selectionButtonSize = 30

var selectionButtonIcon = ui.MustParseSVG([]byte(`
<svg viewBox="0 0 24 24">
  <defs>
    <mask id="selection-button-s" maskUnits="userSpaceOnUse" x="0" y="0" width="24" height="24">
      <rect width="24" height="24" fill="white"/>
      <path fill="none" stroke="black" stroke-width="2.28" stroke-linecap="round"
            d="M14.414 7.600c-.629-.743-1.544-1.029-2.402-1.029-1.373 0-2.345.766-2.345 1.830 0 2.367 4.976 1.373 4.976 4.003 0 1.132-1.075 1.887-2.482 1.887-1.099 0-2.104-.412-2.802-1.201"/>
    </mask>
  </defs>
  <path fill="currentColor" mask="url(#selection-button-s)"
        d="M7.345 2.557h9.31A4.655 4.655 0 0 1 21.31 7.212v6.65a4.655 4.655 0 0 1-4.655 4.655H11.362c-.612 0-1.037.146-1.569.519L6.600 21.257c-.612.439-1.277.067-1.250-.665v-1.942c0-.505-.239-.652-.676-.975A4.655 4.655 0 0 1 2.69 13.862v-6.65a4.655 4.655 0 0 1 4.655-4.655Z"/>
</svg>`))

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
	version          atomic.Uint64
	lastCancel       atomic.Uint64
	lastSourceChange atomic.Uint64
}

type selectionPointerInput struct {
	selection.SelectionPointer
	version uint64
}

func (a *application) updateSelectionButton() {
	b := &a.selectionButton
	if !a.settings().SelectionButton {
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

func (watch *selectionButtonWatch) enqueue(input chan<- selectionPointerInput, event selection.SelectionPointer) {
	next := selectionPointerInput{SelectionPointer: event, version: watch.version.Add(1)}
	switch event.Kind {
	case selection.SelectionPointerCancel:
		watch.invalidateThrough(next.version)
	case selection.SelectionPointerSourceChanged:
		watch.lastSourceChange.Store(next.version)
	}
	select {
	case input <- next:
		return
	default:
	}

	// A dropped edge makes pending input ambiguous. Publish the same
	// invalidation used for keyboard, scroll, and foreground changes.
	watch.invalidateThrough(next.version)
	select {
	case input <- next:
	default: // Queued input will apply the invalidation when the UI catches up.
	}
}

func (watch *selectionButtonWatch) invalidateThrough(version uint64) {
	for previous := watch.lastCancel.Load(); previous < version; previous = watch.lastCancel.Load() {
		if watch.lastCancel.CompareAndSwap(previous, version) {
			return
		}
	}
}

func (b *selectionButton) dismiss() {
	if b.watch != nil {
		b.ignoreThrough = b.watch.version.Load()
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
	timer = time.AfterFunc(90*time.Second, func() {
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
	event.Point = selection.SelectionPointerScreenPoint(event.Point)
	if b.win != nil && b.win.IsVisible() && selectionButtonContains(b.win.Bounds(), event.Point) {
		return
	}
	if event.Kind == selection.SelectionPointerDown {
		b.hide()
	}
	if !b.gesture.update(event.SelectionPointer) || event.version != watch.version.Load() {
		return
	}

	// Give the source app time to commit the selection after mouse-up.
	// Cancellation covers a new gesture, a hotkey entry, and shutdown.
	ctx, cancel := context.WithDeadline(context.Background(), event.At.Add(selectionReadTimeout))
	b.cancel = cancel
	cfg := a.settings()
	read, checkSource := selection.PreparePassive(cfg.ProtectClipboard)
	if !cfg.MinimalTranslation {
		ctx = selection.WithReplacement(ctx)
	}
	go func() {
		defer cancel()
		sel, ok := readSelectionForButton(ctx, read)
		if !ok {
			return
		}
		mygo.RunOnMain(func() {
			if b.watch == watch && !a.isQuitting() && checkSource(ctx) == nil && event.version == watch.version.Load() {
				a.showSelectionButton(event.Point, watch.confirmedSelection(event.version, sel, checkSource))
				sel.Replacement = nil
			}
		})
		// RunOnMain can drop an invocation after the UI loop has stopped.
		sel.Replacement.Close()
	}()
}

func (b *selectionButton) acceptPointerInput(version uint64) bool {
	if canceled := b.watch.lastCancel.Load(); canceled > b.ignoreThrough {
		b.ignoreThrough = canceled
		b.resetGesture()
	}
	return version > b.ignoreThrough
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

func (a *application) showSelectionButton(point mygo.Point, pending *confirmedButtonSelection) {
	b := &a.selectionButton
	if b.win == nil {
		var w *mygo.Window
		translate := func() {
			if b.win == w && w.IsVisible() && b.pending != nil && a.settings().SelectionButton && !a.isQuitting() {
				// Transfer ownership before the entry dismisses the button.
				pending := b.pending
				b.pending = nil
				a.startEntryWithSelection("selection", pending.grab)
			}
		}
		w = mygo.NewWindow(mygo.WindowOptions{
			Title: "划词翻译", Hidden: true, Panel: true,
			Width: selectionButtonSize, Height: selectionButtonSize, UseContentSize: true,
			Frameless: true, DisableResize: true, Transparent: true,
			// MyGo's internal/windows/window.go adds SWP_NOMOVE in wmWindowPosChanging
			// for immovable windows, which also blocks our SetPosition call.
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
	work := mygo.Screen.DisplayNearestPoint(point).WorkArea
	position := selectionButtonPosition(point, work)
	b.discardSelection()
	b.pending = pending
	b.win.SetPosition(position.X, position.Y)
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

type selectionButtonGesture struct {
	down    selection.SelectionPointer
	lastTap selection.SelectionPointer
}

func (g *selectionButtonGesture) update(event selection.SelectionPointer) bool {
	if event.Kind == selection.SelectionPointerSourceChanged {
		// A drag that starts in an inactive app can give it focus on mouse-down.
		g.lastTap = selection.SelectionPointer{}
		return false
	}
	if event.Kind == selection.SelectionPointerDown {
		g.down = event
		return false
	}
	if event.Kind != selection.SelectionPointerUp || g.down.At.IsZero() {
		return false
	}
	from := g.down.Point
	g.down = selection.SelectionPointer{}
	if !selectionButtonNear(from, event.Point, 5) {
		g.lastTap = selection.SelectionPointer{}
		return true
	}
	previous := g.lastTap
	g.lastTap = event
	gap := event.At.Sub(previous.At)
	return gap > 0 && gap <= 500*time.Millisecond && selectionButtonNear(previous.Point, event.Point, 5)
}

func selectionButtonNear(a, b mygo.Point, distance int) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx >= -distance && dx <= distance && dy >= -distance && dy <= distance
}

func selectionButtonContains(bounds mygo.Rectangle, point mygo.Point) bool {
	return point.X >= bounds.X && point.X < bounds.X+bounds.Width &&
		point.Y >= bounds.Y && point.Y < bounds.Y+bounds.Height
}

func selectionButtonPosition(point mygo.Point, work mygo.Rectangle) mygo.Point {
	const gap = 8
	x, y := point.X+gap, point.Y+gap
	if x+selectionButtonSize > work.X+work.Width {
		x = point.X - gap - selectionButtonSize
	}
	if y+selectionButtonSize > work.Y+work.Height {
		y = point.Y - gap - selectionButtonSize
	}
	if work.Width > 0 && work.Height > 0 {
		x = max(work.X, min(x, work.X+work.Width-selectionButtonSize))
		y = max(work.Y, min(y, work.Y+work.Height-selectionButtonSize))
	}
	return mygo.Point{X: x, Y: y}
}
