package snip

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

// Retain only the endpoints, even when the native capture takes seconds.
// They stay in overlay DIPs until the actual snapshot scale is known.
type pendingGesture struct {
	down, move, up *ui.PointerEvent
	selectAll      bool
	output         string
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
		if g.up == nil {
			g.move = &ev
			selection.move(ev.X, ev.Y)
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
	case "copy", "save":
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

	for _, ev := range []*ui.PointerEvent{g.down, g.move, g.up} {
		if ev != nil && s.round == r && !r.selection.submitted {
			s.pointer(r, *ev)
		}
	}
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
