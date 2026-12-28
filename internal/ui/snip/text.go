package snip

import (
	"image"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

// Draft style and geometry stay separate from the original until the edit
// is accepted, so Escape and undo apply to the whole change.
type textDraft struct {
	mark
	anchor image.Point
	value  *ui.Signal[string]
	bar    ui.Rect
}

func (e *editor) beginText(at image.Point, index int) {
	m := mark{kind: textTool, width: e.strokeWidth(textTool, e.size), ink: s.Hex(inks[e.color])}
	if index >= 0 {
		m = e.marks[index]
	}
	e.tool, e.selected, e.hideTools = textTool, index, false
	e.draft = &textDraft{mark: m, anchor: at, value: ui.NewSignal(m.text)}
}

func (e *editor) hasTextEdit() bool {
	d := e.draft
	if d == nil || strings.TrimSpace(d.value.Peek()) == "" {
		return false
	}
	if e.selected < 0 {
		return true
	}
	old := e.marks[e.selected]
	return d.value.Peek() != old.text || d.ink != old.ink || d.width != old.width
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
	d.text = d.value.Peek()
	e.layoutText(&d.mark, d.anchor, d.bar)
	e.record(e.marks)
	if e.selected >= 0 {
		e.marks[e.selected] = d.mark
	} else {
		e.marks = append(e.marks, d.mark)
		e.selected = len(e.marks) - 1
	}
}

// Shape in the painter's own text system, always at preview width and
// font size. Only the final transform changes for the output resolution.
type textLayout struct {
	size         image.Point
	sx, sy, wrap float32
}

func (m mark) paintText(p *ui.Painter, x, y float32, v projection) {
	l := m.layout
	lines := p.ShapeText(m.text, s.FontSize(float32(m.width)*l.sx), l.wrap)
	p.Transform(ui.Scaling(v.sx/l.sx, v.sy/l.sy).Around(x, y), func() { p.Text(lines, x, y, m.ink) })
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
	lines := ui.ShapeText(m.text, s.FontSize(size), float32(wrap)*v.sx)
	w, h := lines.Width, lines.Height
	measured := image.Pt(int(math.Ceil(float64(w/v.sx))), int(math.Ceil(float64(h/v.sy))))
	m.layout = &textLayout{measured, v.sx, v.sy, float32(wrap) * v.sx}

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

func (screen *snipScreen) textInput(r *snipRound, d *textDraft) {
	e := r.editor
	c := ui.Current()
	input := ui.TextAreaBase(d.value).Lines(1, 32)
	input.OnTextKey(func(k ui.TextKey) bool {
		if e.draft != d || !screen.live(r) || k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyEscape:
			e.tool, e.draft = selectTool, nil
		case ui.KeyEnter:
			d.value.Set(k.Text())
			e.commitText()
		default:
			return false
		}
		screen.finishInput(r)
		r.canvas.Focus()
		return true
	})
	input.OnChange(func() { screen.publish(r) })
	type placement struct{ field, bar ui.Rect }
	layout := ui.NewMemo(func() placement {
		state := r.tools.Get()
		size := c.Size().Get()
		bar, _, above := toolbarBounds(state.anchor, size.Width, size.Height)
		if above {
			bar.Y -= paletteSpace
		}
		bar.H += paletteSpace
		m := d.mark
		m.text = d.value.Get()
		return placement{e.layoutText(&m, d.anchor, bar), bar}
	})
	ui.Watch(layout.Get, func(v, _ placement) { d.bar = v.bar })
	// Keep the input mounted when changing ink, size or IME composition.
	input.Key("annotation").Label("标注文字").AutoFocus().FocusRing(false).Scrollbars(false).
		Style(s.Position(s.Absolute), s.CaretColor(s.Hex(design.SnipBorder)), s.SelectionColor(s.Hex("#2898ff45")),
			s.Dynamic(func() s.Attr {
				state := r.tools.Get()
				v := layout.Get()
				field, bar := v.field, v.bar
				font := float32(state.stroke) * e.view.sx
				vertical := s.Height(field.H)
				if input.Composing() {
					right, bottom := e.view.point(e.textBounds().Max)
					if field.Y < bar.Y && field.X < bar.X+bar.W {
						bottom = min(bottom, bar.Y-4)
					}
					field.W = min(right-field.X+1, field.W+font*6)
					vertical = s.MaxHeight(max(field.H, bottom-field.Y))
				}
				return s.Of(s.Left(field.X), s.Top(field.Y), s.Width(field.W), vertical, s.FontSize(font), s.TextColor(state.ink))
			}))
	input.DrawOver(func(p *ui.Painter, r ui.Rect) {
		drawMarkSelection(p, ui.Rect{X: r.X - 3, Y: r.Y - 2, W: r.W + 6, H: r.H + 4})
	})
}
