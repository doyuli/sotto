package app

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/platform"
	"sotto/internal/selection"
)

// entryGate gives each explicit entry action ownership of the transient UI.
// Pinned bubbles and the input draft retain their independent translation jobs.
type entryGate struct {
	mu      sync.Mutex
	current *entryTask
	next    int64
}
type entryTask struct {
	id             int64
	ctx            context.Context
	cancel         context.CancelFunc
	gate           *entryGate
	workspace      uint64
	minimal        bool
	capturing      atomic.Bool
	action         string
	ocr            config.OCRSettings
	cursor         mygo.Point
	focusSource    uintptr
	writeValid     func() bool
	stopWriteWatch func()
}

func (task *entryTask) watchReplacement(watch *selectionButtonWatch) {
	if watch != nil {
		version := watch.version.Load()
		task.writeValid = func() bool { return version == watch.version.Load() }
		return
	}
	var changed atomic.Bool
	stop, err := selection.WatchSelectionPointer(func(event selection.SelectionPointer) {
		if event.Kind != selection.SelectionPointerUp {
			changed.Store(true)
		}
	})
	task.stopWriteWatch = stop
	task.writeValid = func() bool { return err == nil && !changed.Load() }
}

func (g *entryGate) begin(minimal bool) *entryTask {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil {
		g.current.cancel()
	}
	g.next++
	ctx, cancel := context.WithCancel(context.Background())
	t := &entryTask{id: g.next, ctx: ctx, cancel: cancel, gate: g, minimal: minimal, workspace: platform.WorkspaceGeneration()}
	g.current = t
	return t
}
func (t *entryTask) Valid() bool {
	t.gate.mu.Lock()
	defer t.gate.mu.Unlock()
	return t.gate.current == t && t.ctx.Err() == nil && t.workspace == platform.WorkspaceGeneration()
}

// The entry also owns the later OCR or export job. Only the permission,
// capture and interactive phases should suppress a repeated shortcut.
func (g *entryGate) capturing() bool {
	g.mu.Lock()
	t := g.current
	g.mu.Unlock()
	return t != nil && t.capturing.Load() && t.Valid()
}

func (g *entryGate) cancel() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil {
		g.current.cancel()
	}
}

func (t *entryTask) source() mygo.Rectangle {
	return mygo.Rectangle{X: t.cursor.X, Y: t.cursor.Y}
}

// Clipboard grabs have no bounds. Keep both presentations at the pointer
// position captured with the shortcut, even if the mouse has since moved.
func (t *entryTask) selectionSource(sel selection.Selection) mygo.Rectangle {
	if sel.HasRect {
		return mygo.Rectangle{X: sel.Rect.X, Y: sel.Rect.Y, Width: sel.Rect.W, Height: sel.Rect.H}
	}
	return t.source()
}

// A toolbar translation can carry a manual target across a mode change.
// Only the explicit replace action may write back to an editable selection.
func (t *entryTask) automaticTarget(sel selection.Selection) *selection.Replacement {
	if t.action == "translateReplace" && sel.CanEdit() {
		switch sel.Via {
		case "ax", "uia", "edit", "msaa", "nativeom", "clipboard":
			return sel.Replacement
		}
	}
	return nil
}

// A workspace notification can arrive after a hotkey in the new workspace.
// Cancel only the old entry, never the user's newer explicit action.
func (g *entryGate) cancelStaleWorkspace() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.current != nil && g.current.workspace != platform.WorkspaceGeneration() {
		g.current.cancel()
	}
}

func (t *entryTask) ID() int64                { return t.id }
func (t *entryTask) Context() context.Context { return t.ctx }
func (t *entryTask) Cancel()                  { t.cancel() }
