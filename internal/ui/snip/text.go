package snip

import (
	"image"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

// Draft style and geometry stay separate from the original until the edit
// is accepted, so Escape and undo apply to the whole change.
type textDraft struct {
	mark
	anchor        image.Point
	value         string
	measuredWidth int
	bar, field    ui.Rect
}

func (e *editor) beginText(at image.Point, index int) {
	m := mark{kind: textTool, width: e.strokeWidth(textTool, e.size), ink: ui.Hex(inks[e.color])}
	if index >= 0 {
		m = e.marks[index]
	}
	e.tool, e.selected, e.hideTools = textTool, index, false
	e.draft = &textDraft{mark: m, anchor: at, value: m.text}
}

func (e *editor) hasTextEdit() bool {
	d := e.draft
	if d == nil || strings.TrimSpace(d.value) == "" {
		return false
	}
	if e.selected < 0 {
		return true
	}
	old := e.marks[e.selected]
	return d.value != old.text || d.ink != old.ink || d.width != old.width
}

func (e *editor) commitText() {
	d := e.draft
	if d == nil {
		return
	}
	changed := e.hasTextEdit()
	e.tool, e.draft = selectTool, nil
	if !changed {
		return
	}
	e.measureDraft(d)
	e.record(e.marks)
	if e.selected >= 0 {
		e.marks[e.selected] = d.mark
	} else {
		e.marks = append(e.marks, d.mark)
		e.selected = len(e.marks) - 1
	}
}

// Keep the shaped lines with the mark. Shaping again at the export scale
// can break a line at a different character on fractional-scale screens.
type textLayout struct {
	lines  *ui.TextLayout
	size   image.Point
	sx, sy float32
}

func (l *textLayout) paint(p *ui.Painter, x, y float32, v projection, ink ui.Color) {
	p.Transform(ui.Scaling(v.sx/l.sx, v.sy/l.sy), x, y, func() {
		p.TextLayout(l.lines, x, y, ink)
	})
}

func (e *editor) textBounds() image.Rectangle {
	return e.box.Inset(min(e.scale(6), e.box.Dx()/8, e.box.Dy()/8))
}

func (e *editor) layoutText(m *mark, anchor image.Point, bar ui.Rect) ui.Rect {
	v := e.view
	box := e.textBounds()
	// Near the right edge, grow left until a few characters fit.
	wrap := min(box.Dx(), max(5*m.width, box.Max.X-anchor.X))
	size := float32(m.width) * v.sx
	lines := ui.ShapeText(m.text, ui.Font{Size: size}, float32(wrap)*v.sx)
	w, h := lines.Size()
	measured := image.Pt(int(math.Ceil(float64(w/v.sx))), int(math.Ceil(float64(h/v.sy))))
	m.layout = &textLayout{lines, measured, v.sx, v.sy}

	// Reserve room for the first characters and keep the editor and mark
	// at the same origin, even when the click is in the bottom-right corner.
	width := min(wrap, max(e.scale(32), measured.X))
	height := min(box.Dy(), max(m.width, measured.Y))
	at := image.Pt(max(box.Min.X, min(anchor.X, box.Max.X-width)),
		max(box.Min.Y, min(anchor.Y, box.Max.Y-height)))
	field := v.rect(image.Rectangle{Min: at, Max: at.Add(image.Pt(width, height))})
	field.W++ // TextArea reserves its last DIP for the caret.
	// A full-screen selection puts the toolbar inside the crop.
	if bar.W > 0 && field.X < bar.X+bar.W && field.X+field.W > bar.X && field.Y < bar.Y+bar.H && field.Y+field.H > bar.Y {
		above := e.pixel(field.X, bar.Y-field.H-8).Y
		below := e.pixel(field.X, bar.Y+bar.H+8).Y
		if above >= box.Min.Y {
			at.Y = above
		} else if below+height <= box.Max.Y {
			at.Y = below
		}
		_, field.Y = v.point(at)
	}
	m.points = []image.Point{at}
	return field
}

func (e *editor) measureDraft(d *textDraft) {
	if d.text == d.value && d.measuredWidth == d.width {
		return
	}
	d.text, d.measuredWidth = d.value, d.width
	d.field = e.layoutText(&d.mark, d.anchor, d.bar)
}

func (e *editor) textInput(c *ui.Context, bar ui.Rect) {
	d := e.draft
	d.bar = bar
	e.measureDraft(d)
	field := d.field
	size := float32(d.width) * e.view.sx
	input := ui.TextAreaBase(c.Key("annotation"), &d.value)
	if input.Composing() {
		// The bound string excludes uncommitted Pinyin. Give it room
		// without changing the position or layout of the final mark.
		right, bottom := e.view.point(e.textBounds().Max)
		if field.Y < bar.Y && field.X < bar.X+bar.W {
			bottom = min(bottom, bar.Y-4)
		}
		field.W = min(right-field.X+1, field.W+size*6)
		input.Lines(1, 32).MaxHeight(max(field.H, bottom-field.Y))
	} else {
		input.Height(field.H)
	}
	input.Absolute().Left(field.X).Top(field.Y).Width(field.W).
		Label("标注文字").AutoFocus().FocusRing(false).FontSize(size).TextColor(d.ink).
		CaretColor(ui.Hex(design.SnipBorder)).SelectionColor(ui.Hex("#2898ff45")).
		Scrollbars(false)
	input.DrawOver(func(p *ui.Painter, r ui.Rect) {
		drawMarkSelection(p, ui.Rect{X: r.X - 3, Y: r.Y - 2, W: r.W + 6, H: r.H + 4})
	}).OnTextKey(func(k ui.TextKey) bool {
		if e.draft != d || k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyEscape:
			e.tool, e.draft = selectTool, nil
		case ui.KeyEnter:
			d.value = k.Text()
			e.commitText()
		default:
			return false
		}
		e.canvas.Focus(c)
		return true
	})
}
