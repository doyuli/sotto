package snip

import (
	"context"
	"fmt"
	"image"
	"log"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/capture"
	"sotto/internal/design"
	"sotto/internal/imgtrans"
	"sotto/internal/ocr"
	"sotto/internal/platform"
)

// Task ties a selection to the app entry that requested it. Late input and
// captures are rejected after another entry or workspace revokes ownership.
type Task interface {
	ID() int64
	Context() context.Context
	Valid() bool
	Cancel()
}

// Manager owns the pending snapshot and selection on the UI thread.
type Manager struct {
	screens        map[int64]*snipScreen
	owner          *snipScreen
	task           Task
	releaseEscape  func()
	shownAt        time.Time
	Done           func(*Capture)
	Recognize      func(context.Context, Task, image.Image) (Recognition, error)
	Translate      func(context.Context, []imgtrans.Region, string, string, func([]imgtrans.Region)) error
	Failed         func(Task, error)
	RegisterEscape func(func()) (func(), error)
	SuspendResults func() func()
	resumeResults  func()
	style          markStyle
	ocr            *ocr.Screenshot
}

// Keep each batch's admission until the UI has taken or dropped its pixels.
var snapshotAdmission = make(chan struct{}, 1)

func (s *Manager) Show(task Task, engine *ocr.Screenshot) {
	s.show(task, engine, selectMode)
}

// PinSelection follows the crop even if another panel received focus.
func (s *Manager) PinSelection() {
	target := s.owner
	if target == nil || s.task == nil || !s.task.Valid() {
		return
	}
	r := target.round
	if r == nil || r.task != s.task || r.selection.submitted {
		return
	}
	if g := r.pending; g != nil {
		g.command("pin")
		return
	}
	if r.editor.drag == idle && !r.editor.box.Empty() {
		target.complete(r, "pin")
	}
}

// Each display has its own overlay, but only one editor can own the gesture
// and crop. On the UI thread, publish changes before another panel gets input.
func (s *Manager) setOwner(owner *snipScreen) {
	if s.owner == owner {
		return
	}
	s.owner = owner
	for _, screen := range s.screens {
		if screen.round != nil {
			screen.publish(screen.round)
		}
	}
}

func (s *snipScreen) syncSelection(r *snipRound) {
	m := s.manager
	if m == nil || s.round != r || r.editor == nil || m.task != r.task {
		return
	}
	claimed := r.editor.drag != idle || !r.editor.box.Empty()
	if g := r.pending; g != nil {
		claimed = g.down != nil || g.selectAll || g.output != ""
	}
	if claimed && m.owner == nil {
		m.setOwner(s)
	} else if !claimed && m.owner == s {
		m.setOwner(nil)
	}
}

type captureMode int

const (
	selectMode captureMode = iota
	editorMode
	translationMode
)

func (s *Manager) ShowEditor(task Task)           { s.show(task, nil, editorMode) }
func (s *Manager) ShowImageTranslation(task Task) { s.show(task, nil, translationMode) }

func (s *Manager) show(task Task, engine *ocr.Screenshot, mode captureMode) {
	s.Hide()
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		task.Cancel()
		return
	}
	s.ocr = engine
	s.beginSnapshot(task)
	if s.SuspendResults != nil {
		s.resumeResults = s.SuspendResults()
	}
	source := platform.ScreenshotSource()
	cursorDisplay := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	ids := make([]int64, 0, len(displays))
	for _, display := range displays {
		ids = append(ids, display.ID)
	}
	// Under a tight budget, let the display the user was on go first.
	if index := slices.Index(ids, cursorDisplay.ID); index > 0 {
		copy(ids[1:index+1], ids[:index])
		ids[0] = cursorDisplay.ID
	}
	// ScreenCaptureKit can exclude our panels. GDI sees the composed desktop,
	// so Windows builds the same panels hidden while the worker takes its snapshot.
	if runtime.GOOS == "darwin" && !s.preparePanels(task, displays, cursorDisplay.ID, mode) {
		return
	}
	go func() {
		ctx := task.Context()
		select {
		case snapshotAdmission <- struct{}{}:
			defer func() { <-snapshotAdmission }()
		case <-ctx.Done():
			return
		}
		frames, err := snapshotDisplays(ctx, displays, ids, mode != selectMode)
		mygo.RunOnMain(func() {
			if s.acceptSnapshot(task, source, platform.ScreenshotSource()) {
				s.snapshotReady(task, displays, frames, err)
			}
		})
	}()
	if runtime.GOOS != "darwin" {
		s.preparePanels(task, displays, cursorDisplay.ID, mode)
	}
}

func (s *Manager) preparePanels(task Task, displays []mygo.Display, preferred int64, mode captureMode) bool {
	s.screens = make(map[int64]*snipScreen, len(displays))
	ordered := slices.Clone(displays)
	if i := slices.IndexFunc(ordered, func(d mygo.Display) bool { return d.ID == preferred }); i > 0 {
		ordered[0], ordered[i] = ordered[i], ordered[0]
	}
	for _, d := range ordered {
		id := d.ID
		round := &snipRound{task: task, content: d.Bounds, pending: &pendingGesture{}}
		if mode != selectMode {
			round.editor = &editor{markStyle: s.style, selected: -1}
			if mode == translationMode {
				round.editor.translation = &imagePreview{}
			}
		}
		screen, err := s.newScreen(d, round)
		if err != nil {
			s.snapshotFailed(task, fmt.Errorf("configure screenshot overlay for display %d: %w", id, err))
			return false
		}
		s.screens[id] = screen
		if runtime.GOOS == "darwin" {
			screen.win.ShowInactive()
		}
	}
	return true
}

func (s *Manager) beginSnapshot(task Task) {
	s.task = task
	if s.RegisterEscape == nil {
		return
	}
	// Only the pending snapshot needs a global cancel key. The overlay
	// handles Escape itself once it receives focus.
	release, err := s.RegisterEscape(func() {
		if s.task == task && s.releaseEscape != nil {
			s.cancelCurrent()
		}
	})
	if err != nil {
		log.Printf("screenshot: register Escape while snapshot is pending: %v", err)
		return
	}
	s.releaseEscape = release
}

func (s *Manager) stopPendingEscape() {
	if release := s.releaseEscape; release != nil {
		s.releaseEscape = nil
		release()
	}
}

func (s *Manager) acceptSnapshot(task Task, source, currentSource uintptr) bool {
	if s.task != task || !task.Valid() {
		return false
	}
	if source != 0 && source != currentSource {
		s.cancelCurrent()
		return false
	}
	s.stopPendingEscape()
	return true
}

func (s *Manager) snapshotReady(task Task, displays []mygo.Display, frames map[int64]*snapshotFrame, err error) {
	if !slices.Equal(displays, mygo.Screen.Displays()) {
		s.cancelCurrent()
		return
	}
	if len(frames) > 0 {
		if err != nil {
			log.Printf("screenshot: some displays unavailable: %v", err)
		}
		s.showFrames(displays, frames)
		return
	}
	if err == nil {
		err = fmt.Errorf("no display snapshot available")
	}
	s.snapshotFailed(task, err)
}

func (s *Manager) snapshotFailed(task Task, err error) {
	s.Hide()
	if s.Failed != nil {
		s.Failed(task, err)
	} else {
		task.Cancel()
	}
}

func snapshotDisplays(ctx context.Context, displays []mygo.Display, ids []int64, edit bool) (map[int64]*snapshotFrame, error) {
	grab := capture.SnapshotDisplays
	if edit {
		grab = capture.EditorSnapshots
	}
	snapshots, err := grab(ctx, ids)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	bounds := make(map[int64]mygo.Rectangle, len(displays))
	for _, display := range displays {
		bounds[display.ID] = display.Bounds
	}
	frames := make(map[int64]*snapshotFrame, len(snapshots))
	for _, snapshot := range snapshots {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		img := snapshot.Image
		frames[snapshot.ID] = &snapshotFrame{image: img, bitmap: ui.NewBitmap(img), display: bounds[snapshot.ID], windows: snapshot.Windows}
	}
	return frames, err
}

func (s *Manager) showFrames(displays []mygo.Display, frames map[int64]*snapshotFrame) {
	cursor := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	var active *snipScreen
	for _, d := range displays {
		screen := s.screens[d.ID]
		if screen == nil {
			continue
		}
		frame := frames[d.ID]
		if frame == nil {
			delete(s.screens, d.ID)
			screen.dispose()
			continue
		}
		if active == nil || d.ID == cursor.ID {
			active = screen
		}
		screen.attachFrame(frame)
		// Replaying a completed drag may already have submitted the capture.
		if s.task == nil {
			return
		}
		if runtime.GOOS != "darwin" {
			screen.win.ShowInactive()
		}
	}
	if active == nil {
		s.cancelCurrent()
		return
	}
	if s.owner != nil {
		active = s.owner
	}
	s.shownAt = time.Now()
	active.win.Show()
}

func (s *Manager) newScreen(display mygo.Display, round *snipRound) (*snipScreen, error) {
	screen := &snipScreen{manager: s, round: round}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Sotto 截图", Hidden: true, Frameless: true,
		Panel: true, SkipTaskbar: true, AlwaysOnTop: true, DisableResize: true,
		Transparent: true, BackgroundColor: design.SnipVeil,
		X: display.Bounds.X, Y: display.Bounds.Y,
		Width: display.Bounds.Width, Height: display.Bounds.Height,
		Content: ui.View(screen.view),
	})
	screen.win = w
	screen.update = w.Update
	if err := platform.ConfigureScreenshotWindow(w, display.Bounds); err != nil {
		w.Destroy()
		return nil, err
	}
	updateContent := func() {
		round := screen.round
		if round == nil {
			return
		}
		if content := w.ContentBounds(); content != round.content {
			round.content = content
			if round.editor != nil && round.frame != nil {
				round.editor.project(round)
			}
			screen.publish(round)
		}
	}
	updateContent()
	w.OnShow(updateContent)
	screen.dragReady = s.prepareOCR
	screen.submit = func(round *snipRound, rect *Rect) {
		if s.task == round.task {
			if round.editor != nil {
				s.style = round.editor.markStyle
			}
			s.finish(w, round.task.ID(), rect)
		}
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		if e.Quitting {
			return
		}
		e.PreventDefault()
		s.cancelCurrent()
	})
	w.OnClosed(func() {
		screen.clearRound()
		if s.screens[display.ID] == screen {
			delete(s.screens, display.ID)
		}
	})
	task := round.task
	w.OnBlur(func() {
		if s.task != task || screen.round == nil || screen.round.pending != nil || time.Since(s.shownAt) < 500*time.Millisecond {
			return
		}
		// Focus can transfer between displays within the same shot.
		time.AfterFunc(150*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				if s.task != task {
					return
				}
				for _, other := range s.screens {
					if other.win.IsFocused() {
						return
					}
				}
				s.cancelCurrent()
			})
		})
	})
	return screen, nil
}

func (s *Manager) prepareOCR(task Task) {
	if s.task == task && task.Valid() && s.ocr != nil {
		s.ocr.Prepare()
	}
}

func (s *Manager) Hide() {
	s.task = nil
	s.owner = nil
	s.ocr.Cancel()
	s.ocr = nil
	s.stopPendingEscape()
	screens := s.screens
	s.screens = nil
	for _, screen := range screens {
		screen.dispose()
	}
	if resume := s.resumeResults; resume != nil {
		s.resumeResults = nil
		resume()
	}
}

func (screen *snipScreen) dispose() {
	screen.clearRound()
	w := screen.win
	w.Hide()
	// Destruction must run after the native input callback unwinds.
	w.Update(w.Destroy)
}

func (s *Manager) cancelCurrent() {
	task := s.task
	s.Hide()
	if task != nil {
		task.Cancel()
	}
}

func (s *Manager) RefreshDisplays() { s.cancelCurrent() }

// take only consumes a current task from one of its live screen windows. The
// caller hides the overlays after acceptance; stale events never hide a new shot.
func (s *Manager) take(id int64, win *mygo.Window) (Task, *snipScreen) {
	task := s.task
	if task == nil || task.ID() != id || !task.Valid() {
		return nil, nil
	}
	for _, screen := range s.screens {
		if screen.win == win && screen.round != nil {
			s.task = nil
			return task, screen
		}
	}
	return nil, nil
}

// HideStale cancels only the overlay belonging to an obsolete entry.
func (s *Manager) HideStale() {
	if s.task != nil && !s.task.Valid() {
		s.cancelCurrent()
	}
}
