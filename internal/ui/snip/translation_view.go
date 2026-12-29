package snip

import (
	"image"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
	"sotto/internal/imgtrans"
)

type previewBounds struct {
	source, result, bar ui.Rect
	split               bool
}

// Keep the selection anchored whenever the second image can fit alongside
// it. Reserve toolbar space before choosing a side or scaling either image.
func previewGeometry(box ui.Rect, w, h float32, compare bool) previewBounds {
	const gap = 12
	bw, bh := translationBarSize(w)
	bar := func(area ui.Rect) ui.Rect {
		x := max(5, min(w-bw-5, area.X+area.W-bw))
		y := area.Y + area.H + gap
		if y+bh > h-5 {
			y = area.Y - gap - bh
		}
		if y < 5 {
			y = max(5, h-bh-8)
		}
		return ui.Rect{X: x, Y: y, W: bw, H: bh}
	}
	g := previewBounds{source: box, result: box, bar: bar(box)}
	if !compare || box.W <= 0 || box.H <= 0 {
		return g
	}
	vertical := box.W >= box.H
	for _, stack := range []bool{vertical, !vertical} {
		for _, before := range []bool{true, false} {
			dst := box
			if stack {
				if before {
					dst.Y -= box.H + gap
				} else {
					dst.Y += box.H + gap
				}
			} else {
				if before {
					dst.X += box.W + gap
				} else {
					dst.X -= box.W + gap
				}
			}
			if dst.X < 0 || dst.Y < 0 || dst.X+dst.W > w || dst.Y+dst.H > h {
				continue
			}
			area := ui.Rect{X: min(box.X, dst.X), Y: min(box.Y, dst.Y), W: box.W, H: box.H}
			if stack {
				area.H += box.H + gap
			} else {
				area.W += box.W + gap
			}
			b := bar(area)
			if b.Y+b.H <= area.Y || b.Y >= area.Y+area.H {
				g.result, g.bar = dst, b
				return g
			}
		}
	}
	// A full-screen crop has no outside margin. Fit both images as a pair
	// for reading only. The stored crop and exported resolution never change.
	aw, ah := max(1, w-16), max(1, h-bh-gap-16)
	across := min((aw-gap)/(2*box.W), ah/box.H)
	down := min(aw/box.W, (ah-gap)/(2*box.H))
	scale := min(1, max(across, down))
	dx, dy := float32(0), float32(0)
	if down > across || down == across && vertical {
		dy = box.H*scale + gap
	} else {
		dx = box.W*scale + gap
	}
	area := ui.Rect{W: box.W*scale + dx, H: box.H*scale + dy}
	area.X, area.Y = (w-area.W)/2, 8+(ah-area.H)/2
	g.source = ui.Rect{X: area.X, Y: area.Y, W: box.W * scale, H: box.H * scale}
	g.result = g.source
	g.result.X += dx
	g.result.Y += dy
	g.bar, g.split = bar(area), true
	return g
}

func (e *editor) previewAt(w, h float32) previewBounds {
	t := e.translation
	return previewGeometry(e.view.rect(e.box), w, h, t.box == e.box && t.ready() && t.mode == comparison)
}

func (e *editor) paintPreview(p *ui.Painter, b ui.Rect, g previewBounds, dark bool) {
	t := e.translation
	box := g.source
	if g.split {
		p.ImageRegion(t.bitmap, ui.Rect{}, g.source)
	} else {
		drawCropBorder(p, b, box, false)
	}
	if t.box != e.box {
		drawGrips(p, b, box)
		return
	}
	if t.mode != original && t.layout != nil {
		dst := g.result
		if t.mode == comparison && t.ready() {
			p.Shadow(dst, 0, 0, 3, 14, 0, s.Hex("#00000033"))
			p.ImageRegion(t.bitmap, ui.Rect{}, dst)
		}
		size := t.img.Bounds().Size()
		t.layout.Draw(p, dst, size)
		if t.ready() {
			drawHints(p, dst, size, t.layout)
		}
	}
	if !g.split && e.drag == idle {
		drawGrips(p, b, box)
	}
	if t.failure != "" {
		drawPreviewNote(p, b, g.bar, t.failure, dark, g.bar.Y >= box.Y+box.H)
	} else if t.hint {
		r := t.hover.Box
		sx, sy := g.result.W/float32(t.box.Dx()), g.result.H/float32(t.box.Dy())
		anchor := ui.Rect{X: g.result.X + float32(r.Min.X)*sx, Y: g.result.Y + float32(r.Min.Y)*sy, W: float32(r.Dx()) * sx, H: float32(r.Dy()) * sy}
		drawPreviewNote(p, b, anchor, t.hover.Translation, dark, false)
	}
}

func drawPreviewNote(p *ui.Painter, area, anchor ui.Rect, text string, dark, below bool) {
	c := toolbarTheme(dark)
	l := p.ShapeText(text, s.FontSize(13), max(1, min(340, area.W-32)))
	box := ui.Rect{W: l.Width + 18, H: l.Height + 12}
	box.X = max(6, min(area.W-box.W-6, anchor.X))
	box.Y = anchor.Y - box.H - 8
	bottom := anchor.Y + anchor.H + 8
	if box.Y < 6 || below && bottom+box.H <= area.H-6 {
		box.Y = max(6, min(area.H-box.H-6, bottom))
	}
	p.Shadow(box, 7, 0, 2, 9, 0, s.Hex("#0c172b38"))
	p.Fill(box, c.panel, 7)
	p.Text(l, box.X+9, box.Y+6, c.ink)
}

func (t *imagePreview) clearHint() {
	if t.cancelHint != nil {
		t.cancelHint()
		t.cancelHint = nil
	}
	t.hover = imgtrans.Region{}
	t.hint = false
}

func (r *snipRound) hoverTranslation(x, y float32) {
	e := r.editor
	t := e.translation
	if !t.ready() || t.mode == original || e.hideTools || len(t.layout.Unplaced) == 0 {
		return
	}
	dst := e.previewAt(r.selection.width, r.selection.height).result
	var hit imgtrans.Region
	if dst.Contains(ui.Point{X: x, Y: y}) {
		hit, _ = t.layout.UnplacedAt(image.Pt(int((x-dst.X)*float32(t.box.Dx())/dst.W), int((y-dst.Y)*float32(t.box.Dy())/dst.H)))
	}
	if t.hover == hit {
		return
	}
	t.clearHint()
	if hit.Translation == "" {
		return
	}
	t.hover = hit
	t.cancelHint = ui.Current().After(250*time.Millisecond, func() {
		t.cancelHint = nil
		t.hint = true
		r.canvas.Repaint()
	})
}

// The underline is only a reading aid. Exports keep the untouched pixels.
func drawHints(p *ui.Painter, r ui.Rect, size image.Point, l *imgtrans.Layout) {
	sx, sy := r.W/float32(size.X), r.H/float32(size.Y)
	for _, region := range l.Unplaced {
		for b := range region.Fragments {
			line := ui.Rect{X: r.X + float32(b.Min.X)*sx, Y: r.Y + float32(b.Max.Y)*sy - 1.5, W: float32(b.Dx()) * sx, H: 1.5}
			p.Fill(line, s.Hex(design.AccentLight), 1)
		}
	}
}

// The sweep is a separate paint layer. It never invalidates OCR, glyph
// preparation or export, and its frame clock dies with the loading branch.
func (r *snipRound) scan() {
	area := func() ui.Rect {
		state := r.tools.Get()
		if !state.preview.enabled || r.dragging.Get() {
			return ui.Rect{}
		}
		return state.anchor
	}
	opacity := ui.AnimateTo(func() float32 {
		if r.tools.Get().preview.busy {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 150 * time.Millisecond})
	c := ui.Current()
	ui.Show(func() bool { return area().W > 0 && opacity.Get() > 0 }, func() {
		layer := ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Background(s.Hex("#09122312")), ui.LiveOpacity(opacity.Get),
			s.Left(func() float32 { return area().X }), s.Top(func() float32 { return area().Y }),
			s.Width(func() float32 { return area().W }), s.Height(func() float32 { return area().H }))
		layer.Children(func() {
			ui.Show(func() bool { return !c.Preferences().ReduceMotion }, scanBeam)
		})
	})
}

func scanBeam() {
	loop := ui.Loop(2150*time.Millisecond, ui.Linear)
	beam := ui.Box().IgnoreInput(true).Style(s.Width(s.Fill), s.Height(s.Fill))
	beam.Draw(func(p *ui.Painter, r ui.Rect) {
		phase := loop.Peek() * 2150 / 1800
		if phase >= 1 {
			return
		}
		frac := phase * phase * (3 - 2*phase)
		y := r.Y - 10 + (r.H+20)*frac
		length := min(160, max(40, r.H*.32)) * 4 * phase * (1 - phase)
		blue := s.Hex(design.AccentLight)
		p.Clip(r, 0, func() {
			p.FillGradient(ui.Rect{X: r.X, Y: y - length, W: r.W, H: length}, ui.LinearGradient{Angle: 180, From: blue.Alpha(0), To: blue.Alpha(.19)}, 0)
			p.FillGradient(ui.Rect{X: r.X, Y: y - 9, W: r.W, H: 18}, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: blue.Alpha(0)}, {At: .5, Color: blue.Alpha(.52)}, {At: 1, Color: blue.Alpha(0)}}}, 0)
			line := s.Hex("#c6e5ff")
			p.FillGradient(ui.Rect{X: r.X, Y: y - .75, W: r.W, H: 1.5}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{Color: line.Alpha(0)}, {At: .1, Color: line}, {At: .9, Color: line}, {At: 1, Color: line.Alpha(0)}}}, 0)
		})
	})
	ui.Effect(func() { loop.Get(); beam.Repaint() })
}
