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

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/platform"
	"sotto/internal/selection"
	"sotto/internal/ui/settings"
	"sotto/internal/ui/shared"
)

const (
	selectionButtonSize        = 30
	selectionButtonIdleTimeout = 30 * time.Second
)

// The selection button and its pending probe belong to the main thread.
type selectionButton struct {
	win           *mygo.Window
	expiry        *time.Timer
	watch         *selectionButtonWatch
	cancel        context.CancelFunc
	pending       *confirmedButtonSelection
	toolbar       platform.SelectionToolbar
	stopSpeech    func()
	speechWaiting bool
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
	b.stopSpeech = nil
	b.speechWaiting = false
	b.toolbar = platform.SelectionToolbar{}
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
		b.watch.version.Add(1)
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
	down, release := b.gesture.down, event.SelectionPointer
	event.Point = selection.SelectionPointerScreenPoint(event.Point)
	inside := b.win != nil && b.win.IsVisible() && selectionButtonContains(b.win.Bounds(), event.Point)
	if event.Kind == selection.SelectionPointerContext {
		if inside && b.pending != nil && event.version == watch.version.Load() {
			a.selectionMenu(b.pending.selection.SourceAppID)
		} else {
			b.resetGesture()
		}
		return
	}
	if inside {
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
	read, checkSource := selection.PreparePassive(cfg.Selection.ProtectClipboard, down, release, cfg.Selection.AppFilter.AllowsApp)
	// Paste dispatches the source shortcut and needs no replacement range.
	if cfg.Selection.Enabled(config.SelectReplace) ||
		(!cfg.Translation.IsMinimal() && cfg.Selection.Enabled(config.SelectTranslate)) {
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
				pending := watch.confirmedSelection(event.version, sel, checkSource)
				a.showSelectionButton(event.Point, pending, visibleSelectionActions(cfg.Selection, sel))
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
	// Read once so a missing selection cannot start a second copy transaction.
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
	if sel.Deferred == nil && !hasSelectionText(sel.Text) {
		sel.Replacement.Close()
		return selection.Selection{}, false
	}
	return sel, true
}

func (a *application) selectionMenu(id string) {
	b := &a.selectionButton
	var items []*mygo.MenuItem
	if id != "" {
		app := config.SelectionApp{ID: id, Name: selectionAppName(id)}
		items = append(items, &mygo.MenuItem{Label: "在 " + app.Name + " 中停用划词", Click: func(*mygo.MenuItem, *mygo.Window) {
			if !a.isQuitting() {
				a.settingsController().DisableSelectionApp(app)
			}
		}})
	}
	items = append(items, &mygo.MenuItem{Label: "划词辅助设置…", Click: func(*mygo.MenuItem, *mygo.Window) { a.showSettingsWindow(nil, settings.TabSelection) }})
	mygo.NewMenu(items).Popup(b.win)
	b.dismiss()
}

type confirmedButtonSelection struct {
	selection selection.Selection
	reading   bool // Only the UI thread starts or completes a speech read.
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
	if deferred := s.selection.Deferred; deferred != nil {
		defer s.release()
		return s.readDeferred(ctx, deferred)
	}
	if err := s.check(ctx); err != nil {
		s.release()
		return selection.Selection{}, err
	}
	sel := s.selection
	s.selection.Replacement = nil
	return sel, nil
}

func (s *confirmedButtonSelection) readDeferred(ctx context.Context, deferred *selection.DeferredSelection) (selection.Selection, error) {
	if err := s.check(ctx); err != nil {
		return selection.Selection{}, err
	}
	sel, err := deferred.Read(ctx)
	if err == nil {
		err = s.check(ctx)
	}
	if err != nil {
		sel.Replacement.Close()
		return selection.Selection{ClipboardRestore: sel.ClipboardRestore}, err
	}
	sel.SourceAppID = s.selection.SourceAppID
	return sel, nil
}

func (s *confirmedButtonSelection) release() {
	if s != nil {
		s.selection.Replacement.Close()
		s.selection.Replacement = nil
	}
}

func (a *application) showSelectionButton(point mygo.Point, pending *confirmedButtonSelection, actions []string) {
	b := &a.selectionButton
	if len(actions) == 0 {
		pending.release()
		return
	}
	width := len(actions) * selectionButtonSize
	if b.win == nil {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "划词辅助", Hidden: true, Panel: true,
			Width: width, Height: selectionButtonSize, UseContentSize: true,
			Frameless: true, DisableResize: true, Transparent: true,
			// MyGo's internal/windows/window.go adds SWP_NOMOVE in wmWindowPosChanging
			// for immovable windows, which also blocks the position in SetBounds.
			DisableMove:   runtime.GOOS == "darwin",
			DisableShadow: true,
			Content: ui.View(func(c *ui.Context) {
				renderSelectionButton(c, b.toolbar.Actions, b.stopSpeech != nil, b.speechWaiting, b.toolbar.Click)
			}),
		})
		if err := platform.ConfigureSelectionButtonWindow(w, &b.toolbar); err != nil {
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
	position := selectionButtonPosition(point, work, width)
	b.discardSelection()
	b.pending = pending
	b.toolbar = platform.SelectionToolbar{Actions: actions, Click: func(index int) {
		// The window is reused. A posted click must never act on a new selection.
		if pending == nil || b.pending != pending || b.win == nil || !b.win.IsVisible() || a.isQuitting() {
			return
		}
		id := actions[index]
		cfg := a.settings().Selection
		if !cfg.ShowButton || !cfg.Enabled(id) {
			b.dismiss()
			return
		}
		a.runSelectionAction(id)
	}}
	b.win.SetBounds(mygo.Rectangle{X: position.X, Y: position.Y, Width: width, Height: selectionButtonSize})
	b.win.Invalidate()
	b.win.ShowInactive()
}

func renderSelectionButton(c *ui.Context, actions []string, speaking, waiting bool, click func(int)) {
	c.Root().Background(ui.Transparent)
	theme := c.Theme()
	ui.Row(c).Fill().Center().Children(func() {
		row := ui.Row(c).AlignItems(ui.Center)
		if len(actions) > 1 {
			row.Height(28).Radius(7).Background(theme.Surface).Border(1, theme.Border)
		}
		row.Children(func() {
			for i, id := range actions {
				tool, _ := shared.SelectionToolFor(id)
				if id == config.SelectSpeak && speaking {
					tool.Label = "停止朗读"
					tool.Icon = shared.StopIcon
					if waiting {
						tool.Icon = shared.WaitingIcon
						tool.Label = "取消合成"
					}
				}
				key := c.Key(id)
				button := ui.ButtonBase(key).Size(selectionButtonSize, 28).Center().Label(tool.Label).OnClick(func() { click(i) })
				background := theme.Surface
				if button.Hovered() {
					background = theme.SurfaceHover
				}
				button.Children(func() {
					size := float32(24)
					if len(actions) == 1 {
						size = 20
					}
					mark := ui.Box(key).Size(size, size).Center().Radius(5).Background(background)
					if len(actions) == 1 {
						mark.Border(1, theme.Border)
					}
					mark.Children(func() {
						ui.Icon(key, tool.Icon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(theme.Text)
					})
				})
			}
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
	from, extend := g.down.Point, g.down.Shift
	g.down = selection.SelectionPointer{}
	if extend || !selectionButtonNear(from, event.Point, 5) {
		g.lastTap = selection.SelectionPointer{}
		return true
	}
	previous := g.lastTap
	g.lastTap = event
	gap := event.At.Sub(previous.At)
	interval := event.ClickInterval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	return gap > 0 && gap <= interval && selectionButtonNear(previous.Point, event.Point, 5)
}

func selectionButtonNear(a, b mygo.Point, distance int) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx >= -distance && dx <= distance && dy >= -distance && dy <= distance
}

func selectionButtonContains(bounds mygo.Rectangle, point mygo.Point) bool {
	return point.X >= bounds.X && point.X < bounds.X+bounds.Width &&
		point.Y >= bounds.Y && point.Y < bounds.Y+bounds.Height
}

func selectionButtonPosition(point mygo.Point, work mygo.Rectangle, width int) mygo.Point {
	const gap = 8
	x, y := point.X+gap, point.Y+gap
	if x+width > work.X+work.Width {
		x = point.X - gap - width
	}
	if y+selectionButtonSize > work.Y+work.Height {
		y = point.Y - gap - selectionButtonSize
	}
	if work.Width > 0 && work.Height > 0 {
		x = max(work.X, min(x, work.X+work.Width-width))
		y = max(work.Y, min(y, work.Y+work.Height-selectionButtonSize))
	}
	return mygo.Point{X: x, Y: y}
}
