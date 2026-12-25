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
	editor      *editor
	pending     *pendingGesture
}

type snipScreen struct {
	manager   *Manager
	win       *mygo.Window
	update    func(func())
	round     *snipRound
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
		s.round.frame = nil
		s.round = nil
	}
}

func (s *snipScreen) blocked() bool {
	return s.manager != nil && s.manager.owner != nil && s.manager.owner != s
}

// Keep the other displays masked and intercept clicks rather than passing
// them to the desktop. Cancellation still works anywhere.
func (s *snipScreen) blockedInput(ev ui.InputEvent) bool {
	if !s.blocked() {
		return false
	}
	owner := s.manager.owner
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape || ev.Kind == ui.InputPointerDown && ev.Button == 1 {
		owner.complete(owner.round, "")
	} else if ev.Kind == ui.InputPointerDown && owner.win != nil {
		owner.win.Focus()
	}
	return true
}

func (s *snipScreen) view(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	round := s.round
	if round == nil {
		ui.Box(c).Fill().Background(ui.Hex(design.SnipVeil))
		return
	}
	if round.pending != nil {
		s.pendingView(c, round)
		return
	}
	if round.editor != nil {
		s.editorView(c, round)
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
	x, y, w, h := s.bounds()
	veil := ui.Hex(design.SnipVeil)
	if !s.dragging || w <= 0 || h <= 0 {
		p.Fill(area, veil, 0)
		return
	}
	box := ui.Rect{X: area.X + x, Y: area.Y + y, W: w, H: h}
	shadeOutside(p, area, box, veil)
	drawCropBorder(p, area, box, false)
	label := fmt.Sprintf("%d × %d DIPs", roundSnip(w), roundSnip(h))
	lw, _ := p.MeasureText(0, ui.Span{Text: label, Size: design.SnipLabelSize})
	lx := max(4, min(box.X, area.W-lw-20))
	ly := box.Y - 31
	if ly < 4 {
		ly = min(area.H-28, box.Y+box.H+7)
	}
	drawSizeBadge(p, lx, ly, lw, label)
}

func shadeOutside(p *ui.Painter, b, box ui.Rect, veil ui.Color) {
	p.Fill(ui.Rect{W: b.W, H: box.Y}, veil, 0)
	p.Fill(ui.Rect{Y: box.Y + box.H, W: b.W, H: b.H - box.Y - box.H}, veil, 0)
	p.Fill(ui.Rect{Y: box.Y, W: box.X, H: box.H}, veil, 0)
	p.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: b.W - box.X - box.W, H: box.H}, veil, 0)
}

func drawSizeBadge(p *ui.Painter, x, y, width float32, label string) {
	r := ui.Rect{X: x, Y: y, W: width + 16, H: 24}
	p.Fill(r, ui.Hex(design.SnipPanel), design.SnipLabelRadius)
	p.Stroke(r, ui.Hex("#ffffff26"), design.SnipLabelRadius, 1)
	p.Text(x+8, y+4, label, design.SnipLabelSize, ui.Hex(design.SnipLabelText))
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
	p.Stroke(ui.Rect{X: left, Y: top, W: right - left, H: bottom - top}, ui.Hex(design.SnipBorder), 0, width)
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
			p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, ui.Hex("#ffffff"), radius)
			p.Fill(ui.Rect{X: x - inner, Y: y - inner, W: 2 * inner, H: 2 * inner}, ui.Hex(design.AccentLight), inner)
		}
	}
}
