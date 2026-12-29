package snip

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

// Keep a bounded gesture in overlay DIPs until the snapshot scale is known.
type pendingGesture struct {
	down, move, up, hover    *ui.PointerEvent
	left, right, top, bottom *ui.PointerEvent
	selectAll                bool
	output                   string
}

func (g *pendingGesture) pointer(selection *snipSelection, ev ui.PointerEvent) {
	if g.output != "" || ev.Button != 0 {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		*g = pendingGesture{down: &ev}
		selection.dragging = false
		selection.begin(ev.X, ev.Y)
	case ui.PointerMove:
		if g.up != nil {
			g.hover = &ev
			return
		}
		g.move = &ev
		if selection.move(ev.X, ev.Y) {
			// Pixel rounding and display edges can make a shorter move in
			// DIPs cross the click threshold. Keep both ends of each axis.
			if g.left == nil || ev.X < g.left.X {
				g.left = &ev
			}
			if g.right == nil || ev.X > g.right.X {
				g.right = &ev
			}
			if g.top == nil || ev.Y < g.top.Y {
				g.top = &ev
			}
			if g.bottom == nil || ev.Y > g.bottom.Y {
				g.bottom = &ev
			}
		}
	case ui.PointerRelease:
		if g.down != nil {
			g.up = &ev
			selection.move(ev.X, ev.Y)
		}
	case ui.PointerCancel:
		*g = pendingGesture{}
		selection.dragging = false
	}
}

func (g *pendingGesture) command(action string) bool {
	if g.output != "" || g.down != nil && g.up == nil {
		return false
	}
	switch action {
	case "selectAll":
		g.selectAll = true
	case "color":
		if g.move != nil || g.up != nil {
			g.output = action
		}
	case "copy", "save", "pin":
		if g.selectAll || g.up != nil {
			g.output = action
		}
	default:
		return false
	}
	return true
}

func (s *snipScreen) paintRound(r *snipRound, p *ui.Painter, b ui.Rect) {
	if f := r.frame; f != nil {
		p.ImageRegion(f.bitmap, ui.Rect{}, f.inContent(r.content))
	}
	veil := style.Hex(design.SnipVeil)
	switch {
	case s.blocked():
		p.Fill(b, veil, 0)
	case r.pending != nil:
		x, y, w, h := r.selection.bounds()
		if !r.selection.dragging || w == 0 || h == 0 {
			p.Fill(b, veil, 0)
			return
		}
		box := ui.Rect{X: x, Y: y, W: w, H: h}
		shadeOutside(p, b, box, veil)
		drawCropBorder(p, b, box, false)
	case r.editor == nil:
		drawSnip(p, b, &r.selection)
	case r.frame != nil:
		r.editor.paint(p, b, r.frame, p.Theme().Dark)
		if r.showBrush() {
			r.editor.brushCursor(p)
		}
	}
}

func (s *snipScreen) attachFrame(f *snapshotFrame) {
	r := s.round
	g := r.pending
	r.frame = f
	r.pending = nil
	r.selection.dragging = false
	if r.editor != nil {
		r.editor.project(r)
	}
	defer s.finishInput(r)
	if g == nil || s.blocked() {
		return
	}

	replay := func(ev *ui.PointerEvent) {
		if ev != nil && s.round == r && !r.selection.submitted {
			s.pointer(r, *ev)
		}
	}
	replay(g.down)
	// Only window snapping depends on intermediate moves. The final move
	// still determines the visible crop if the drag is in progress.
	if e := r.editor; e != nil && e.drag == framing && !e.hover.Empty() {
		extremes := [...]*ui.PointerEvent{g.left, g.right, g.top, g.bottom}
		for i, ev := range extremes {
			if ev != g.move && !slices.Contains(extremes[:i], ev) {
				replay(ev)
			}
		}
	}
	replay(g.move)
	replay(g.up)
	replay(g.hover)
	if r.editor == nil || s.round != r || r.selection.submitted {
		return
	}
	if g.selectAll {
		r.editor.selectDisplay()
	}
	if g.output != "" {
		s.complete(r, g.output)
	}
}
