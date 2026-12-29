package snip

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

type snipRound struct {
	task        Task
	frame       *snapshotFrame
	content     mygo.Rectangle
	selection   snipSelection
	dragStarted bool
	editor      *editor
	pending     *pendingGesture
	canvas      ui.Element
	hovered     bool
	cursor      *ui.Signal[style.CursorShape]
	tools       *ui.Signal[toolbarState]
	dragging    *ui.Signal[bool]
	draft       *ui.Signal[*textDraft]
}

type snipScreen struct {
	manager   *Manager
	win       *mygo.Window
	update    func(func())
	round     *snipRound
	current   *ui.Signal[*snipRound]
	dragReady func(Task)
	submit    func(*snipRound, *Rect)
}

// The last UI frame can still retain the round until the renderer detaches.
func (s *snipScreen) clearRound() {
	if s.manager != nil && s.manager.owner == s {
		s.manager.setOwner(nil)
	}
	if s.round != nil {
		if e := s.round.editor; e != nil && e.cancelFilter != nil {
			e.cancelFilter()
		}
		if e := s.round.editor; e != nil && e.translation != nil {
			e.translation.stop()
		}
		s.round.frame = nil
		s.setRound(nil)
	}
}

func (s *snipScreen) blocked() bool {
	return s.manager != nil && s.manager.owner != nil && s.manager.owner != s
}

func (s *snipScreen) setRound(r *snipRound) {
	s.round = r
	if s.current != nil {
		s.current.Set(r)
	}
}

func (s *snipScreen) view() {
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	s.current = ui.NewSignal(s.round)
	ui.DynamicOn(s.current.Get, s.mountRound)
}

// The pending mask and the loaded snapshot share one pointer capture.
// Replacing the canvas at that transition would cancel a drag in flight.
func (s *snipScreen) mountRound(r *snipRound) {
	if r == nil {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex(design.SnipVeil)))
		return
	}
	size := ui.Current().Size()
	ui.Watch(size.Get, func(v, _ ui.Size) { r.selection.width, r.selection.height = v.Width, v.Height })
	label := "截图框选"
	if r.editor != nil {
		label = "截图编辑"
		if r.frame != nil {
			r.editor.project(r)
		}
	}
	r.cursor = ui.NewSignal(s.cursorShape(r))
	r.tools = ui.NewSignal(s.toolbarState(r))
	r.draft = ui.NewSignal[*textDraft](nil)
	r.canvas = ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Cursor(r.cursor)).Focusable().AutoFocus().Label(label)
	r.canvas.OnPointer(func(ev ui.PointerEvent) { s.pointer(r, ev) }).
		OnPointerMove(func(x, y float32) { s.pointer(r, ui.PointerEvent{Kind: ui.PointerMove, X: x, Y: y}) }).
		OnHover(func(in bool) {
			r.hovered = in
			if !in && r.editor != nil && r.editor.translation != nil {
				r.editor.translation.clearHint()
			}
			s.publish(r)
		}).
		OnKey(func(ev ui.KeyEvent) bool { return s.key(r, ev) }).
		OnKeyUp(func(ev ui.KeyEvent) bool {
			if s.live(r) && ev.Key == ui.KeySpace && r.editor != nil && r.editor.hideTools {
				r.editor.hideTools = false
				s.publish(r)
				return true
			}
			return false
		}).Draw(func(p *ui.Painter, b ui.Rect) { s.paintRound(r, p, b) })
	if r.editor != nil {
		r.dragging = ui.NewSignal(r.editor.drag != idle)
		// macOS dispatches Edit menu commands through their key equivalents.
		if runtime.GOOS != "darwin" {
			r.canvas.ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputCommand && s.live(r) && !s.blocked() {
					defer s.finishInput(r)
					s.command(r, ev.Text)
				}
			})
		}
		s.editorControls(r)
	}
	ui.OnCleanup(func() { r.canvas = ui.Element{}; r.cursor = nil })
}

func (s *snipScreen) live(r *snipRound) bool {
	return s.round == r && !r.selection.submitted && r.task.Valid()
}

func (s *snipScreen) finishInput(r *snipRound) {
	s.syncSelection(r)
	if e := r.editor; s.live(r) && e != nil && e.translation != nil && r.frame != nil && !s.blocked() {
		s.syncPreview(r)
	}
	s.publish(r)
}

func (s *snipScreen) publish(r *snipRound) {
	if s.round != r || r.cursor == nil {
		return
	}
	r.cursor.Set(s.cursorShape(r))
	r.canvas.Repaint()
	if e := r.editor; e != nil {
		r.dragging.Set(e.drag != idle)
		r.tools.Set(s.toolbarState(r))
		r.draft.Set(e.draft)
	}
}

func (s *snipScreen) pointer(r *snipRound, ev ui.PointerEvent) {
	if !s.live(r) {
		return
	}
	if s.blocked() {
		if ev.Kind == ui.PointerPress {
			owner := s.manager.owner
			if ev.Button == 1 {
				owner.complete(owner.round, "")
			} else if owner.win != nil {
				owner.win.Focus()
			}
		}
		return
	}
	if ev.Kind == ui.PointerPress && ev.Button == 1 {
		s.cancel(r)
		return
	}
	defer s.finishInput(r)
	if r.pending != nil {
		r.pending.pointer(&r.selection, ev)
	} else if r.editor != nil {
		s.editPointer(r, ev)
	} else {
		s.selectPointer(r, ev)
	}
}

func (s *snipScreen) cancel(r *snipRound) {
	if r.editor != nil {
		s.complete(r, "")
		return
	}
	if r.selection.cancel() && s.submit != nil {
		s.submit(r, nil)
	}
}

func (s *snipScreen) key(r *snipRound, ev ui.KeyEvent) bool {
	if !s.live(r) {
		return false
	}
	if s.blocked() {
		if ev.Key == ui.KeyEscape {
			owner := s.manager.owner
			owner.complete(owner.round, "")
		}
		return true
	}
	defer s.finishInput(r)
	if r.pending != nil || r.editor == nil {
		if ev.Key == ui.KeyEscape {
			s.cancel(r)
			return true
		}
		if r.editor == nil {
			return false
		}
		return r.pending.command(editorCommand(ev))
	}
	return s.editKey(r, ev)
}

func (s *snipScreen) selectPointer(r *snipRound, ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 {
			r.selection.begin(ev.X, ev.Y)
		}
	case ui.PointerMove:
		if !r.selection.move(ev.X, ev.Y) {
			return
		}
		if s.dragReady != nil && !r.dragStarted {
			if _, _, width, height := r.selection.bounds(); width >= minSnipSide && height >= minSnipSide {
				r.dragStarted = true
				s.dragReady(r.task)
			}
		}
	case ui.PointerRelease, ui.PointerCancel:
		if ev.Button == 0 {
			rect, finished := r.selection.finish(ev.X, ev.Y, ev.Kind == ui.PointerCancel)
			if finished && s.submit != nil {
				s.submit(r, rect)
			}
		}
	}
}

func drawSnip(p *ui.Painter, area ui.Rect, s *snipSelection) {
	x, y, w, h := s.bounds()
	veil := style.Hex(design.SnipVeil)
	if !s.dragging || w <= 0 || h <= 0 {
		p.Fill(area, veil, 0)
		return
	}
	box := ui.Rect{X: area.X + x, Y: area.Y + y, W: w, H: h}
	shadeOutside(p, area, box, veil)
	drawCropBorder(p, area, box, false)
	label := fmt.Sprintf("%d × %d DIPs", roundSnip(w), roundSnip(h))
	layout := p.ShapeText(label, style.FontSize(design.SnipLabelSize), 0)
	lw := layout.Width
	lx := max(4, min(box.X, area.W-lw-20))
	ly := box.Y - 31
	if ly < 4 {
		ly = min(area.H-28, box.Y+box.H+7)
	}
	drawSizeBadge(p, lx, ly, layout)
}

func shadeOutside(p *ui.Painter, b, box ui.Rect, veil style.Color) {
	p.Fill(ui.Rect{W: b.W, H: box.Y}, veil, 0)
	p.Fill(ui.Rect{Y: box.Y + box.H, W: b.W, H: b.H - box.Y - box.H}, veil, 0)
	p.Fill(ui.Rect{Y: box.Y, W: box.X, H: box.H}, veil, 0)
	p.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: b.W - box.X - box.W, H: box.H}, veil, 0)
}

func drawSizeBadge(p *ui.Painter, x, y float32, label *ui.TextLayout) {
	r := ui.Rect{X: x, Y: y, W: label.Width + 16, H: 24}
	p.Fill(r, style.Hex(design.SnipPanel), design.SnipLabelRadius)
	p.Border(r, style.Hex("#ffffff26"), 1, design.SnipLabelRadius)
	p.Text(label, x+8, y+4, style.Hex(design.SnipLabelText))
}

// Keep the crop's edge pixels visible. At a display edge the outline
// moves inwards just enough to remain visible even for a full-screen crop.
func drawCropBorder(p *ui.Painter, area, box ui.Rect, preview bool) {
	width := float32(design.SnipBorderWidth)
	if preview {
		width = 1
	}
	scale := p.Scale()
	width = max(1, float32(roundSnip(width*scale))) / scale
	left, top := max(area.X, box.X-width), max(area.Y, box.Y-width)
	right, bottom := min(area.X+area.W, box.X+box.W+width), min(area.Y+area.H, box.Y+box.H+width)
	p.Border(ui.Rect{X: left, Y: top, W: right - left, H: bottom - top}, style.Hex(design.SnipBorder), width, 0)
}

func drawGrips(p *ui.Painter, area, box ui.Rect) {
	// Tiny crops at the display edge have no room for full-size grips.
	radius := min(float32(4), box.W/4, box.H/4)
	inner := radius * 0.625
	// Skip intermediate grips before they merge with the corners.
	for i := range 3 {
		for j := range 3 {
			if i == 1 && j == 1 || i == 1 && box.W < 32 || j == 1 && box.H < 32 {
				continue
			}
			x := max(radius, min(area.W-radius, box.X+float32(i)*box.W/2))
			y := max(radius, min(area.H-radius, box.Y+float32(j)*box.H/2))
			p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, style.Hex("#ffffff"), radius)
			p.Fill(ui.Rect{X: x - inner, Y: y - inner, W: 2 * inner, H: 2 * inner}, style.Hex(design.AccentLight), inner)
		}
	}
}
