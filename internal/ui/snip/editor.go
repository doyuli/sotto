package snip

import (
	"context"
	"fmt"
	"image"
	"maps"
	"math"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type gesture int

const (
	idle gesture = iota
	framing
	pendingMove
	moving
	resizing
	drawing
	movingMark
	reshaping
)

type markStyle struct{ color, size int }

var inks = []string{"#ff4b50", "#ffbc33", "#29c77e", "#388bfd", "#ffffff", "#121822"}
var widths = []int{2, 4, 7}

type editor struct {
	markStyle
	translation                  *imagePreview
	view                         projection
	limits, box, hover, original image.Rectangle
	cursor, anchor               image.Point
	pressPoint                   ui.Point
	hasCursor                    bool
	hideTools                    bool
	drag                         gesture
	grip                         shapeGrip
	tool                         tool
	selected                     int
	marks                        []mark
	originalMark                 mark
	undo, redo                   [][]mark
	draft                        *textDraft
	action                       string
	filters                      map[effectKey]*ui.Bitmap
	cancelFilter                 context.CancelFunc
	revision                     int
}

func (e *editor) project(r *snipRound) ui.Rect {
	e.limits = r.frame.image.Bounds()
	area := r.frame.inContent(r.content)
	e.view = projection{area.X, area.Y, area.W / float32(e.limits.Dx()), area.H / float32(e.limits.Dy())}
	return area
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

func (s *snipScreen) press(r *snipRound, ev ui.PointerEvent) {
	e := r.editor
	q := e.cursor
	editing := e.draft != nil
	if editing {
		e.commitText()
		e.selected = -1
	}
	target := e.targetAt(q)
	// Finishing text may start a drag on another mark, but should never
	// draw, recrop or submit the screenshot.
	if editing && target.mode != movingMark {
		return
	}
	if !editing && ev.Clicks == 2 {
		switch target.mode {
		case pendingMove:
			s.complete(r, "copy")
			return
		case movingMark:
			if m := e.marks[target.index]; m.kind == textTool {
				e.beginText(m.points[0], target.index)
				return
			}
		}
	}
	if target.mode == drawing && e.tool == textTool {
		e.beginText(q, -1)
		return
	}
	e.anchor, e.original = q, e.box
	e.drag, e.grip, e.selected = target.mode, target.grip, -1
	switch e.drag {
	case framing:
		e.snap(r)
		e.box = image.Rectangle{}
	case pendingMove:
		e.pressPoint = ui.Point{X: ev.X, Y: ev.Y}
	case movingMark, reshaping:
		e.selected, e.originalMark = target.index, e.marks[target.index]
	case drawing:
		m := mark{kind: e.tool, points: []image.Point{q, q}, width: e.strokeWidth(e.tool, e.size), ink: style.Hex(inks[e.color])}
		if m.kind == mosaic {
			m.mosaicStep = e.scale(mosaicStepDIP)
		}
		if m.kind.freehand() {
			m.points = m.points[:1]
		}
		e.marks = append(e.marks, m)
	}
}

func (e *editor) move(q image.Point, ev ui.PointerEvent) {
	shift := ev.Mods&ui.Shift != 0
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
				lo = max(0, min(hi-e.scale(minSnipSide), lo+delta))
			}
			if edge > 0 {
				hi = max(lo+e.scale(minSnipSide), hi+delta)
			}
			return lo, hi
		}
		r := e.original
		r.Min.X, r.Max.X = adjust(r.Min.X, r.Max.X, e.grip.edge.X, d.X)
		r.Min.Y, r.Max.Y = adjust(r.Min.Y, r.Max.Y, e.grip.edge.Y, d.Y)
		e.box = r.Intersect(e.limits)
	case pendingMove:
		// Ignore click jitter, but allow fine positioning once a drag starts.
		const thresholdDIP = 4
		dx, dy := ev.X-e.pressPoint.X, ev.Y-e.pressPoint.Y
		if dx*dx+dy*dy < thresholdDIP*thresholdDIP {
			return
		}
		e.drag = moving
		fallthrough
	case moving:
		e.box = e.original.Add(boundedDelta(e.original, e.limits, d))
	case movingMark:
		m := e.originalMark
		e.marks[e.selected] = m.moved(boundedDelta(m.bounds(), e.box, d))
	case reshaping:
		e.marks[e.selected] = e.originalMark.reshaped(e.grip, d, e.box, shift)
	case drawing:
		q = clampToBox(q, e.box)
		m := &e.marks[len(e.marks)-1]
		if shift {
			q = constrain(m.kind, e.anchor, q)
		}
		if m.kind.freehand() {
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
	switch mode {
	case drawing:
		last := len(e.marks) - 1
		m := e.marks[last]
		if canceled || !m.drawable() {
			e.marks = slices.Delete(e.marks, last, len(e.marks))
			return
		}
		if m.kind.shape() {
			e.selected = last
		}
		e.record(e.marks[:last])
	case movingMark, reshaping:
		// Only one mark changed. Save an undo snapshot only on commit.
		original := e.originalMark
		e.originalMark = mark{}
		if canceled {
			e.marks[e.selected] = original
			if mode == movingMark {
				e.selected = -1
			}
		} else if !slices.Equal(e.marks[e.selected].points, original.points) {
			old := slices.Clone(e.marks)
			old[e.selected] = original
			e.pushUndo(old)
		}
	default:
		if canceled {
			e.box = e.original
		} else if mode == framing && (e.box.Dx() < e.scale(minSnipSide) || e.box.Dy() < e.scale(minSnipSide)) {
			// A long, thin drag is not a click on the window under its origin.
			e.box = e.original
			if !e.hover.Empty() {
				e.box = e.hover
			}
		}
	}
}

func (e *editor) record(old []mark) {
	e.pushUndo(slices.Clone(old))
}

func (e *editor) pushUndo(old []mark) {
	e.undo = append(e.undo, old)
	if len(e.undo) > 100 {
		e.undo[0] = nil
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
		(*from)[n-1] = nil
		*from = (*from)[:n-1]
		e.selected = -1
	}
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
		if action == "imageTranslate" {
			e.selected, e.tool = -1, selectTool
			e.undo, e.redo = nil, nil
			e.translation = &imagePreview{}
			s.refreshEffects(r)
			return
		}
		if t := e.translation; t != nil && !t.canSubmit(action, e.box) {
			return
		}
		b := e.logical(e.box, r.content)
		rect = &b
	}
	e.action = action
	r.selection.submitted = true
	s.submit(r, rect)
}

// Native edit commands and physical shortcuts must agree, including while
// the snapshot is still pending.
func editorCommand(ev ui.KeyEvent) string {
	switch ev.Key {
	case ui.KeyEnter:
		return "copy"
	case ui.KeyC:
		if ev.Mods == 0 {
			return "color"
		}
	case ui.KeyDelete, ui.KeyBackspace:
		return "delete"
	}
	if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
		return ""
	}
	switch ev.Key {
	case ui.KeyA:
		return "selectAll"
	case ui.KeyC:
		return "copy"
	case ui.KeyS:
		return "save"
	case ui.KeyZ, ui.KeyY:
		if ev.Key == ui.KeyY || ev.Mods&ui.Shift != 0 {
			return "redo"
		}
		return "undo"
	}
	return ""
}

func (s *snipScreen) editPointer(r *snipRound, ev ui.PointerEvent) {
	e := r.editor
	if ev.Kind == ui.PointerCancel {
		if e.drag != idle {
			e.release(true)
			s.refreshEffects(r)
		}
		return
	}
	q := e.pixel(ev.X, ev.Y)
	e.cursor, e.hasCursor = q, true
	if t := e.translation; t != nil && e.drag == idle {
		r.hoverTranslation(ev.X, ev.Y)
		if ev.Kind == ui.PointerPress && t.ready() && t.mode == comparison && !e.hideTools {
			g := e.previewAt(r.selection.width, r.selection.height)
			point := ui.Point{X: ev.X, Y: ev.Y}
			if g.result.Contains(point) || g.split && g.source.Contains(point) {
				return
			}
		}
	}
	if ev.Kind == ui.PointerPress {
		if ev.Button != 0 || e.drag != idle {
			return
		}
		s.press(r, ev)
	} else if e.drag != idle {
		if ev.X >= e.view.x+e.view.sx*float32(e.limits.Max.X-1) {
			q.X = e.limits.Max.X
		}
		if ev.Y >= e.view.y+e.view.sy*float32(e.limits.Max.Y-1) {
			q.Y = e.limits.Max.Y
		}
		e.move(q, ev)
		if ev.Kind == ui.PointerRelease && ev.Button == 0 {
			e.release(false)
			s.refreshEffects(r)
		}
	} else if e.box.Empty() {
		e.snap(r)
	}
}

func (s *snipScreen) editKey(r *snipRound, ev ui.KeyEvent) bool {
	e := r.editor
	if ev.Key == ui.KeySpace && ev.Mods == 0 && !e.box.Empty() {
		if e.translation != nil {
			e.translation.clearHint()
		}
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
			if b.In(e.limits) && b.Dx() >= e.scale(minSnipSide) && b.Dy() >= e.scale(minSnipSide) {
				e.box = b
			}
		} else if e.selected >= 0 {
			m := e.marks[e.selected]
			delta := boundedDelta(m.bounds(), e.box, direction)
			if delta == (image.Point{}) {
				return true
			}
			e.record(e.marks)
			e.marks[e.selected] = m.moved(delta)
		} else {
			e.box = e.box.Add(boundedDelta(e.box, e.limits, direction))
		}
		if t := e.translation; t != nil && (t.delay != nil || t.box != e.box) {
			s.deferPreview(r)
		}
		s.refreshEffects(r)
		return true
	}
	return s.command(r, editorCommand(ev))
}

func (s *snipScreen) command(r *snipRound, action string) bool {
	if r.pending != nil {
		return r.pending.command(action)
	}
	e := r.editor
	if e.drag != idle {
		return false
	}
	switch action {
	case "selectAll":
		e.selectDisplay()
		s.refreshEffects(r)
	case "color":
		if e.hasCursor {
			s.complete(r, action)
		}
	case "copy", "save":
		s.complete(r, action)
	case "undo", "redo":
		if e.translation != nil {
			return true
		}
		e.history(action == "redo")
		s.refreshEffects(r)
	case "delete":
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

const mosaicStepDIP = 12

// Use a separate cache for the live preview. History retains only geometry,
// and an obsolete worker cannot publish into a later selection.
func (s *snipScreen) refreshEffects(r *snipRound) {
	e := r.editor
	// All brush widths share one grid, including overlapping strokes.
	var active effectKey
	if e.tool == mosaic {
		active = effectKey{e.box, e.scale(mosaicStepDIP)}
	}
	next, pending := planEffects(e.marks, e.box, e.filters, active)
	// An unrelated edit must not restart an in-flight filter.
	if maps.Equal(next, e.filters) {
		return
	}
	if e.cancelFilter != nil {
		e.cancelFilter()
		e.cancelFilter = nil
	}
	e.revision++
	revision := e.revision
	e.filters = next
	if len(pending) == 0 {
		return
	}
	src := r.frame.image
	ctx, cancel := context.WithCancel(r.task.Context())
	e.cancelFilter = cancel
	go func() {
		defer cancel()
		result, err := renderEffects(ctx, src, pending)
		if err != nil {
			return
		}
		s.update(func() {
			if s.round == r && revision == e.revision {
				maps.Copy(e.filters, result)
				r.canvas.Repaint()
			}
		})
	}()
}
