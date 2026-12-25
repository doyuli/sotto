package snip

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

// Retain only the endpoints, even when the native capture takes seconds.
// They stay in overlay DIPs until the actual snapshot scale is known.
type pendingGesture struct {
	down, move, up *ui.InputEvent
	selectAll      bool
	output         string
}

func (s *snipScreen) pendingView(c *ui.Context, r *snipRound) {
	r.selection.width, r.selection.height = c.Size()
	cursor := ui.CursorCrosshair
	if s.blocked() {
		cursor = ui.CursorDefault
	}
	ui.Box(c.Key(r.task.ID())).Fill().Focusable().AutoFocus().Cursor(cursor).Label("截图框选").
		HandleInput(func(ev ui.InputEvent) bool {
			if s.round != r || !r.task.Valid() {
				return false
			}
			if r.pending == nil {
				return s.readyInput(r, ev)
			}
			if s.blockedInput(ev) {
				return true
			}
			defer s.syncSelection(r)
			g := r.pending
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape || ev.Kind == ui.InputPointerDown && ev.Button == 1 {
				s.submit(r, nil)
				return true
			}
			// Once an output has been requested, only cancellation can supersede it.
			if g.output != "" {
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
			case ui.InputKeyDown, ui.InputCommand:
				if r.editor == nil || g.down != nil && g.up == nil {
					return false
				}
				switch action := editorCommand(ev); action {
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

func (s *snipScreen) attachFrame(f *snapshotFrame) {
	r := s.round
	g := r.pending
	r.frame = f
	r.pending = nil
	r.selection.dragging = false
	if r.editor != nil {
		r.editor.project(r)
	}
	if g == nil || s.blocked() {
		return
	}
	defer s.syncSelection(r)
	for _, ev := range []*ui.InputEvent{g.down, g.move, g.up} {
		if ev != nil && s.round == r && !r.selection.submitted {
			s.readyInput(r, *ev)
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
