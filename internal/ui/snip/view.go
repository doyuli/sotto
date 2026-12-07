package snip

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

type snipRound struct {
	task        Task
	frame       *snapshotFrame
	content     mygo.Rectangle
	selection   snipSelection
	dragStarted bool
}

type snipScreen struct {
	win       *mygo.Window
	round     *snipRound
	dragReady func(Task)
	submit    func(*snipRound, *Rect)
}

// The last UI frame can still retain the round until the renderer detaches.
func (s *snipScreen) clearRound() {
	if s.round != nil {
		s.round.frame = nil
		s.round = nil
	}
}

func (s *snipScreen) view(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	round := s.round
	if round == nil {
		ui.Box(c).Fill().Background(ui.Hex(design.SnipVeil))
		return
	}
	round.selection.width, round.selection.height = c.Size()
	ui.Box(c.Key(round.task.ID())).Fill().
		Cursor(ui.CursorCrosshair).Focusable().AutoFocus().Label("截图框选").
		HandleInput(func(ev ui.InputEvent) bool { return s.input(round, ev) }).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if frame := round.frame; frame != nil {
				p.Clip(r, 0, func() {
					p.ImageRegion(frame.bitmap, ui.Rect{}, frame.inContent(round.content), ui.ImageOptions{})
				})
			}
			p.Fill(r, ui.Hex(design.SnipVeil), 0)
			drawSnip(p, r, &round.selection)
		})
}

func (s *snipScreen) input(round *snipRound, ev ui.InputEvent) bool {
	// A removed element may still deliver its canceled release. Its closure
	// belongs to the old round, not the replacement now shown in this window.
	if s.round != round || round.selection.submitted || !round.task.Valid() {
		return false
	}
	var rect *Rect
	var finished bool
	switch ev.Kind {
	case ui.InputPointerDown:
		switch ev.Button {
		case 0:
			if round.selection.begin(ev.X, ev.Y) {
				return true
			}
		case 1:
			finished = round.selection.cancel()
		}
	case ui.InputPointerMove:
		if !round.selection.move(ev.X, ev.Y) {
			return false
		}
		if s.dragReady != nil && !round.dragStarted {
			if _, _, width, height := round.selection.bounds(); width >= minSnipSide && height >= minSnipSide {
				round.dragStarted = true
				s.dragReady(round.task)
			}
		}
		return true
	case ui.InputPointerUp:
		if ev.Button == 0 {
			rect, finished = round.selection.finish(ev.X, ev.Y, ev.Canceled)
		}
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape {
			finished = round.selection.cancel()
		}
	}
	if finished && s.submit != nil {
		s.submit(round, rect)
	}
	return finished
}

func drawSnip(p *ui.Painter, area ui.Rect, s *snipSelection) {
	if !s.dragging {
		return
	}
	x, y, w, h := s.bounds()
	box := ui.Rect{X: area.X + x, Y: area.Y + y, W: w, H: h}
	p.Fill(box, ui.Hex(design.SnipFill), 0)
	p.Stroke(box, ui.Hex(design.SnipBorder), 0, design.SnipBorderWidth)
	label := ui.Span{Text: fmt.Sprintf("%d × %d DIPs", roundSnip(w), roundSnip(h)), Size: design.SnipLabelSize, Color: ui.Hex(design.SnipLabelText)}
	lw, lh := p.MeasureText(0, label)
	lx := max(area.X, min(box.X, area.X+area.W-lw-14))
	ly := max(area.Y, min(box.Y-lh-6, area.Y+area.H-lh-2))
	p.Fill(ui.Rect{X: lx, Y: ly, W: lw + 14, H: lh + 2}, ui.Hex(design.AccentLight), design.SnipLabelRadius)
	p.RichText(lx+7, ly+1, 0, label)
}
