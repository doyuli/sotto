package snip

import (
	"github.com/egoist/mygo/ui"
	"sotto/internal/design"
)

// Retain only the endpoints, even when the native capture takes seconds.
// They stay in overlay DIPs until the actual snapshot scale is known.
type pendingGesture struct {
	down, move, up, command *ui.InputEvent
	pin                     bool
}

func (s *snipScreen) pendingView(c *ui.Context, r *snipRound) {
	r.selection.width, r.selection.height = c.Size()
	ui.Box(c.Key(r.task.ID())).Fill().Focusable().AutoFocus().Cursor(ui.CursorCrosshair).Label("截图框选").
		HandleInput(func(ev ui.InputEvent) bool {
			if s.round != r || !r.task.Valid() {
				return false
			}
			if r.pending == nil {
				return s.readyInput(r, ev)
			}
			g := r.pending
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape || ev.Kind == ui.InputPointerDown && ev.Button == 1 {
				s.submit(r, nil)
				return true
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				*g = pendingGesture{down: &ev}
				r.selection.dragging = false
				r.selection.begin(ev.X, ev.Y)
			case ui.InputPointerMove:
				if g.up == nil {
					g.move = &ev
					r.selection.move(ev.X, ev.Y)
				}
			case ui.InputPointerUp:
				if ev.Button != 0 || g.down == nil {
					return false
				}
				if ev.Canceled {
					*g = pendingGesture{}
					r.selection.dragging = false
					return true
				}
				g.up = &ev
				r.selection.move(ev.X, ev.Y)
			case ui.InputKeyDown:
				if ev.Key != ui.KeyA && ev.Key != ui.KeyEnter && ev.Key != ui.KeyC && ev.Key != ui.KeyS {
					return false
				}
				g.command = &ev
			default:
				return false
			}
			return true
		}).Draw(func(p *ui.Painter, b ui.Rect) {
		veil := ui.Hex(design.SnipVeil)
		x, y, w, h := r.selection.bounds()
		if !r.selection.dragging || w == 0 || h == 0 {
			p.Fill(b, veil, 0)
			return
		}
		box := ui.Rect{X: x, Y: y, W: w, H: h}
		shadeOutside(p, b, box, veil)
		drawCropBorder(p, b, box, false)
	})
}

func (s *snipScreen) readyInput(r *snipRound, ev ui.InputEvent) bool {
	if r.editor != nil {
		return s.editInput(r, ev)
	}
	return s.input(r, ev)
}

func (s *snipScreen) attachFrame(f *snapshotFrame, edit bool, style style) {
	r := s.round
	g := r.pending
	r.frame = f
	r.pending = nil
	r.selection.dragging = false
	if edit {
		e := newEditor(f)
		e.style = style
		area := f.inContent(r.content)
		e.view = projection{area.X, area.Y, area.W / float32(e.limits.Dx()), area.H / float32(e.limits.Dy())}
		r.editor = e
	}
	if g == nil {
		return
	}
	for _, ev := range []*ui.InputEvent{g.down, g.move, g.up, g.command} {
		if ev != nil && s.round == r && !r.selection.submitted {
			s.readyInput(r, *ev)
		}
	}
	if edit && g.pin && s.round == r {
		s.complete(r, "pin")
	}
}
