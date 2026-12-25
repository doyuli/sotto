package snip

import (
	"context"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type gesture int

const (
	idle gesture = iota
	framing
	moving
	resizing
	drawing
	movingMark
)

type style struct{ color, size int }

var inks = []string{"#ff4b50", "#ffbc33", "#29c77e", "#388bfd", "#ffffff", "#121822"}
var widths = []int{2, 4, 7}

type editor struct {
	style
	view                         projection
	limits, box, hover, original image.Rectangle
	cursor, anchor, edge         image.Point
	hasCursor                    bool
	hideTools                    bool
	drag                         gesture
	tool                         tool
	selected                     int
	marks, before                []mark
	undo, redo                   [][]mark
	typing                       bool
	text                         string
	textAt                       image.Point
	canvas                       ui.Handle
	action                       string
	filters                      map[effectKey]*ui.Bitmap
	cancelFilter                 context.CancelFunc
	revision                     int
}

func newEditor(f *snapshotFrame) *editor {
	return &editor{limits: f.image.Bounds(), selected: -1}
}

func (e *editor) scale(dip int) int { return max(1, int(math.Round(float64(float32(dip)/e.view.sx)))) }

func (e *editor) pixel(x, y float32) image.Point {
	return e.clamp(image.Pt(int(math.Floor(float64((x-e.view.x)/e.view.sx))), int(math.Floor(float64((y-e.view.y)/e.view.sy)))))
}

func (e *editor) clamp(q image.Point) image.Point {
	r := e.limits
	return image.Pt(max(r.Min.X, min(r.Max.X-1, q.X)), max(r.Min.Y, min(r.Max.Y-1, q.Y)))
}

func (e *editor) snap(round *snipRound) {
	e.hover = image.Rectangle{}
	// Intersect in global logical space first. Clamping the two corners
	// independently can manufacture snap targets on an adjacent display.
	c := round.content
	visible := image.Rect(c.X, c.Y, c.X+c.Width, c.Y+c.Height)
	for _, window := range round.frame.windows {
		w := window.Intersect(visible)
		// Ignore thin helper surfaces and offscreen slivers. Manual drags
		// still accept the normal minimum crop size.
		if w.Dx() < 24 || w.Dy() < 24 {
			continue
		}
		r := round.frame.pixels(c, Rect{X: w.Min.X - c.X, Y: w.Min.Y - c.Y, W: w.Dx(), H: w.Dy()})
		if e.cursor.In(r) {
			e.hover = r
			return
		}
	}
}

func (e *editor) logical(r image.Rectangle, content mygo.Rectangle) Rect {
	b := e.view.rect(r)
	x, y := max(0, roundSnip(b.X)), max(0, roundSnip(b.Y))
	return Rect{x, y, min(content.Width-x, roundSnip(b.X+b.W)-x), min(content.Height-y, roundSnip(b.Y+b.H)-y)}
}

func (e *editor) handle(q image.Point) image.Point {
	d := e.scale(5)
	if !q.In(e.box.Inset(-d)) {
		return image.Point{}
	}
	side := func(x, lo, hi int) int {
		if x <= lo+d {
			return -1
		}
		if x >= hi-d {
			return 1
		}
		return 0
	}
	return image.Pt(side(q.X, e.box.Min.X, e.box.Max.X), side(q.Y, e.box.Min.Y, e.box.Max.Y))
}

func boundedDelta(r, b image.Rectangle, d image.Point) image.Point {
	// A recrop may have clipped a mark. Never jump on a plain click,
	// but still let the user drag the visible portion back into the crop.
	return image.Pt(max(min(0, b.Min.X-r.Min.X), min(max(0, b.Max.X-r.Max.X), d.X)),
		max(min(0, b.Min.Y-r.Min.Y), min(max(0, b.Max.Y-r.Max.Y), d.Y)))
}

func (e *editor) start(q image.Point) {
	e.anchor, e.original, e.before = q, e.box, slices.Clone(e.marks)
	e.selected = -1
	if !e.box.Empty() {
		if e.edge = e.resizeEdge(q); e.edge != (image.Point{}) {
			e.drag = resizing
			return
		}
		if q.In(e.box) {
			if e.tool == selectTool {
				if i := e.markAt(q); i >= 0 {
					e.drag = movingMark
					e.selected = i
					return
				}
				e.drag = moving
				return
			}
			if e.tool == textTool {
				e.typing = true
				e.hideTools = false
				e.textAt = q
				e.text = ""
				return
			}
			e.drag = drawing
			m := mark{kind: e.tool, points: []image.Point{q, q}, width: e.strokeWidth(e.tool, e.size), ink: ui.Hex(inks[e.color])}
			e.marks = append(e.marks, m)
			return
		}
	}
	e.drag = framing
	e.box = image.Rectangle{}
}

func (e *editor) move(q image.Point, shift bool) {
	d := q.Sub(e.anchor)
	switch e.drag {
	case framing:
		e.box = image.Rect(e.anchor.X, e.anchor.Y, q.X, q.Y)
		// Once a drag starts, returning to the anchor cannot turn it into a click.
		if max(e.box.Dx(), e.box.Dy()) > e.scale(3) {
			e.hover = image.Rectangle{}
		}
	case resizing:
		adjust := func(lo, hi, edge, delta int) (int, int) {
			if edge < 0 {
				lo = max(0, min(hi-e.scale(8), lo+delta))
			}
			if edge > 0 {
				hi = max(lo+e.scale(8), hi+delta)
			}
			return lo, hi
		}
		r := e.original
		r.Min.X, r.Max.X = adjust(r.Min.X, r.Max.X, e.edge.X, d.X)
		r.Min.Y, r.Max.Y = adjust(r.Min.Y, r.Max.Y, e.edge.Y, d.Y)
		e.box = r.Intersect(e.limits)
	case moving:
		e.box = e.original.Add(boundedDelta(e.original, e.limits, d))
	case movingMark:
		m := e.before[e.selected]
		e.marks[e.selected] = m.moved(boundedDelta(m.bounds(), e.box, d))
	case drawing:
		q = image.Pt(max(e.box.Min.X, min(q.X, e.box.Max.X)), max(e.box.Min.Y, min(q.Y, e.box.Max.Y)))
		m := &e.marks[len(e.marks)-1]
		if shift {
			q = constrain(m.kind, e.anchor, q)
		}
		if m.kind == pen {
			if q != m.points[len(m.points)-1] {
				m.points = append(m.points, q)
			}
		} else {
			m.points[1] = q
		}
	}
}

func (e *editor) release(canceled bool) {
	mode := e.drag
	e.drag = idle
	if canceled {
		e.box, e.marks = e.original, e.before
		e.selected = -1
		return
	}
	switch mode {
	case framing:
		// A long, thin drag is not a click on the window under its origin.
		if e.box.Dx() < e.scale(minSnipSide) || e.box.Dy() < e.scale(minSnipSide) {
			e.box = e.original
			if !e.hover.Empty() {
				e.box = e.hover
			}
		}
	case drawing:
		m := e.marks[len(e.marks)-1]
		r := m.bounds()
		if (r.Empty() && (m.effect() || m.kind == rectangle || m.kind == ellipse)) || (r.Dx() == 0 && r.Dy() == 0) {
			e.marks = e.before
			return
		}
		e.record(e.before)
	case movingMark:
		if e.marks[e.selected].points[0] != e.before[e.selected].points[0] {
			e.record(e.before)
		}
	}
}

func (e *editor) record(old []mark) {
	e.undo = append(e.undo, slices.Clone(old))
	if len(e.undo) > 100 {
		e.undo = e.undo[1:]
	}
	e.redo = nil
}

func (e *editor) history(redo bool) {
	from, to := &e.undo, &e.redo
	if redo {
		from, to = to, from
	}
	if n := len(*from); n > 0 {
		*to = append(*to, e.marks)
		e.marks = (*from)[n-1]
		*from = (*from)[:n-1]
		e.selected = -1
	}
}

func (e *editor) commitText() {
	if !e.typing {
		return
	}
	e.typing = false
	if e.selected >= 0 {
		if strings.TrimSpace(e.text) != "" && e.text != e.marks[e.selected].text {
			e.record(e.marks)
			e.marks[e.selected].text = e.text
		}
		return
	}
	if strings.TrimSpace(e.text) == "" {
		return
	}
	e.record(e.marks)
	e.marks = append(e.marks, mark{kind: textTool, points: []image.Point{e.textAt}, ink: ui.Hex(inks[e.color]), width: e.strokeWidth(textTool, e.size), text: e.text})
}

func (e *editor) colorAt(f *snapshotFrame) string {
	r, g, b, _ := f.image.At(e.cursor.X, e.cursor.Y).RGBA()
	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

func (s *snipScreen) complete(r *snipRound, action string) {
	if s.round != r || !r.task.Valid() || r.selection.submitted {
		return
	}
	e := r.editor
	var rect *Rect
	if action != "" {
		e.commitText()
		if action != "color" && e.box.Empty() {
			return
		}
		b := e.logical(e.box, r.content)
		rect = &b
	}
	e.action = action
	r.selection.submitted = true
	s.submit(r, rect)
}

func (s *snipScreen) editInput(r *snipRound, ev ui.InputEvent) bool {
	if s.round != r || !r.task.Valid() || r.selection.submitted {
		return false
	}
	e := r.editor
	switch ev.Kind {
	case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
		q := e.pixel(ev.X, ev.Y)
		e.cursor, e.hasCursor = q, true
		if ev.Kind == ui.InputPointerDown {
			if ev.Button == 1 {
				s.complete(r, "")
				return true
			}
			if ev.Button != 0 || e.drag != idle {
				return false
			}
			if e.typing {
				e.commitText()
				return true
			}
			if q.In(e.box) && (e.tool == textTool || ev.Clicks == 2 && e.tool == selectTool) {
				i := e.markAt(q)
				if i >= 0 && e.marks[i].kind == textTool {
					e.selected = i
					e.hideTools = false
					e.textAt, e.text, e.typing = e.marks[i].points[0], e.marks[i].text, true
					return true
				}
				if e.tool == selectTool && i < 0 && e.resizeEdge(q) == (image.Point{}) {
					s.complete(r, "copy")
					return true
				}
			}
			e.snap(r)
			e.start(q)
		} else if e.drag != idle {
			if ev.X >= e.view.x+e.view.sx*float32(e.limits.Max.X-1) {
				q.X = e.limits.Max.X
			}
			if ev.Y >= e.view.y+e.view.sy*float32(e.limits.Max.Y-1) {
				q.Y = e.limits.Max.Y
			}
			e.move(q, ev.Mods&ui.Shift != 0)
			if ev.Kind == ui.InputPointerUp && ev.Button == 0 {
				mode := e.drag
				e.release(ev.Canceled)
				if mode == movingMark || mode == drawing {
					s.refreshEffects(r)
				}
			}
		} else if e.box.Empty() {
			e.snap(r)
		}
		return true
	case ui.InputCommand:
		if e.drag != idle {
			return false
		}
		switch ev.Text {
		case "selectAll":
			e.selectDisplay()
		case "copy":
			s.complete(r, "copy")
		case "undo", "redo":
			e.history(ev.Text == "redo")
			s.refreshEffects(r)
		default:
			return false
		}
		return true
	case ui.InputKeyUp:
		if ev.Key == ui.KeySpace && e.hideTools {
			e.hideTools = false
			return true
		}
	case ui.InputKeyDown:
		if ev.Key == ui.KeySpace && ev.Mods == 0 && !e.box.Empty() {
			e.hideTools = true
			return true
		}
		if ev.Key == ui.KeyEscape {
			if e.drag != idle {
				e.release(true)
				return true
			}
			s.complete(r, "")
			return true
		}
		if e.drag != idle {
			return false
		}
		if direction, ok := map[ui.Key]image.Point{ui.KeyLeft: {X: -1}, ui.KeyRight: {X: 1}, ui.KeyUp: {Y: -1}, ui.KeyDown: {Y: 1}}[ev.Key]; ok {
			if e.box.Empty() || ev.Mods&ui.Alt != 0 {
				e.cursor = e.clamp(e.cursor.Add(direction))
				e.hasCursor = true
				e.snap(r)
			} else if ev.Mods&ui.Shift != 0 {
				b := e.box
				b.Max = b.Max.Add(direction)
				if b.In(e.limits) && b.Dx() >= e.scale(8) && b.Dy() >= e.scale(8) {
					e.box = b
				}
			} else if e.selected >= 0 {
				m := e.marks[e.selected]
				e.record(e.marks)
				e.marks[e.selected] = m.moved(boundedDelta(m.bounds(), e.box, direction))
				s.refreshEffects(r)
			} else {
				e.box = e.box.Add(boundedDelta(e.box, e.limits, direction))
			}
			return true
		}
		switch ev.Key {
		case ui.KeyA:
			if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				return false
			}
			e.selectDisplay()
		case ui.KeyC:
			if ev.Mods == 0 && e.hasCursor {
				s.complete(r, "color")
			} else {
				s.complete(r, "copy")
			}
		case ui.KeyEnter:
			s.complete(r, "copy")
		case ui.KeyS:
			if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				return false
			}
			s.complete(r, "save")
		case ui.KeyZ, ui.KeyY:
			if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				return false
			}
			e.history(ev.Key == ui.KeyY || ev.Mods&ui.Shift != 0)
			s.refreshEffects(r)
		case ui.KeyDelete, ui.KeyBackspace:
			if e.selected >= 0 {
				e.record(e.marks)
				e.marks = slices.Delete(e.marks, e.selected, e.selected+1)
				e.selected = -1
				s.refreshEffects(r)
			}
		default:
			return false
		}
		return true
	}
	return false
}

type effectKey struct {
	box   image.Rectangle
	kind  tool
	width int
}

func (m mark) key() effectKey { return effectKey{m.bounds(), m.kind, m.width} }

// Use a separate cache for the live preview. History retains only geometry,
// and an obsolete worker cannot publish into a later selection.
func (s *snipScreen) refreshEffects(r *snipRound) {
	e := r.editor
	if e.cancelFilter != nil {
		e.cancelFilter()
	}
	e.revision++
	revision := e.revision
	next := map[effectKey]*ui.Bitmap{}
	var pending []mark
	for _, m := range e.marks {
		if m.effect() {
			if b := e.filters[m.key()]; b != nil {
				next[m.key()] = b
			} else {
				pending = append(pending, m)
			}
		}
	}
	e.filters = next
	if len(pending) == 0 {
		return
	}
	src := r.frame.image
	ctx, cancel := context.WithCancel(r.task.Context())
	e.cancelFilter = cancel
	go func() {
		defer cancel()
		result := map[effectKey]*ui.Bitmap{}
		for _, m := range pending {
			result[m.key()] = m.filter(ctx, src)
			if ctx.Err() != nil {
				return
			}
		}
		s.win.Update(func() {
			if s.round == r && revision == e.revision {
				for k, v := range result {
					e.filters[k] = v
				}
			}
		})
	}()
}
