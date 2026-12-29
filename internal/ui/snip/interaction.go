package snip

import (
	"image"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pointerTarget struct {
	mode  gesture
	grip  shapeGrip
	index int
}

// Hover, press and double click must agree when a handle overlaps a mark.
func (e *editor) targetAt(q image.Point) pointerTarget {
	if e.box.Empty() {
		return pointerTarget{mode: framing}
	}
	if g, ok := e.gripAt(q); ok {
		return pointerTarget{mode: reshaping, grip: g, index: e.selected}
	}
	// Keep the inside drawable to the edge while a tool is active.
	if e.tool == selectTool || !q.In(e.box) {
		if edge := e.handle(q); edge != (image.Point{}) {
			return pointerTarget{mode: resizing, grip: shapeGrip{edge: edge}}
		}
	}
	if !q.In(e.box) {
		return pointerTarget{mode: framing}
	}
	if i := e.draggableMarkAt(q); i >= 0 {
		return pointerTarget{mode: movingMark, index: i}
	}
	if e.tool == selectTool {
		return pointerTarget{mode: pendingMove}
	}
	return pointerTarget{mode: drawing}
}

func (e *editor) pointer() style.CursorShape {
	if !e.hasCursor || e.box.Empty() {
		return style.CursorCrosshair
	}
	mode, grip := e.drag, e.grip
	if mode == idle {
		target := e.targetAt(e.cursor)
		mode, grip = target.mode, target.grip
	}
	switch mode {
	case reshaping, resizing:
		return resizeCursor(grip.edge)
	case moving, movingMark:
		if e.drag == idle {
			return style.CursorGrab
		}
		return style.CursorGrabbing
	case pendingMove:
		return style.CursorDefault
	case drawing:
		if e.tool == textTool {
			return style.CursorText
		}
	}
	return style.CursorCrosshair
}

func resizeCursor(edge image.Point) style.CursorShape {
	switch {
	case edge.X*edge.Y > 0:
		return style.CursorResizeNWSE
	case edge.X*edge.Y < 0:
		return style.CursorResizeNESW
	case edge.X != 0:
		return style.CursorResizeEW
	case edge.Y != 0:
		return style.CursorResizeNS
	}
	return style.CursorCrosshair
}

// Prefer visible strokes and text over the empty interior of a shape
// drawn around them. Keep interiors free for nested drawings until the
// user turns the tool off.
func (e *editor) draggableMarkAt(q image.Point) int {
	if e.translation != nil || e.tool.freehand() {
		return -1
	}
	inside := -1
	tolerance := e.scale(4)
	for i := len(e.marks) - 1; i >= 0; i-- {
		m := e.marks[i]
		if m.kind == rectangle || m.kind == ellipse {
			if m.onOutline(q, tolerance) {
				return i
			}
			if e.tool == selectTool && inside < 0 && m.contains(q, 0) {
				inside = i
			}
		} else if (e.tool == selectTool || !m.kind.freehand()) && m.hit(q, tolerance) {
			return i
		}
	}
	return inside
}

func (e *editor) toggleTool(id tool) {
	e.commitText()
	e.selected = -1
	if e.tool == id {
		id = selectTool
	}
	e.tool = id
}

func (e *editor) selectDisplay() {
	e.box = e.limits
	e.selected = -1
}

// Work in physical pixels so a square remains square in the exported PNG.
func constrain(kind tool, origin, point image.Point) image.Point {
	d := point.Sub(origin)
	x, y := math.Abs(float64(d.X)), math.Abs(float64(d.Y))
	switch kind {
	case line, arrow:
		if y < x*(math.Sqrt2-1) {
			return image.Pt(point.X, origin.Y)
		}
		if x < y*(math.Sqrt2-1) {
			return image.Pt(origin.X, point.Y)
		}
	case rectangle, ellipse:
	default:
		return point
	}
	side := min(x, y)
	return origin.Add(image.Pt(int(math.Copysign(side, float64(d.X))), int(math.Copysign(side, float64(d.Y)))))
}

var textSizes = [...]int{14, 20, 26}

func (e *editor) strokeWidth(kind tool, size int) int {
	if kind == mosaic {
		return e.scale([...]int{20, 36, 60}[size])
	}
	if kind == textTool {
		return e.scale(textSizes[size])
	}
	return e.scale(widths[size])
}

// Changing an existing mark is undoable and leaves the next drawing's
// defaults alone. Filtering always uses the original snapshot.
func (s *snipScreen) restyle(r *snipRound, inkIndex, sizeIndex int) {
	if s.round != r || !r.task.Valid() {
		return
	}
	e := r.editor
	if d := e.draft; d != nil {
		if inkIndex >= 0 {
			d.ink = style.Hex(inks[inkIndex])
		}
		if sizeIndex >= 0 {
			d.width = e.strokeWidth(textTool, sizeIndex)
		}
		if e.selected >= 0 {
			return
		}
	}
	if e.selected < 0 {
		if inkIndex >= 0 {
			e.color = inkIndex
		}
		if sizeIndex >= 0 {
			e.size = sizeIndex
		}
		return
	}
	m := e.marks[e.selected]
	if inkIndex >= 0 {
		m.ink = style.Hex(inks[inkIndex])
	}
	if sizeIndex >= 0 {
		m.width = e.strokeWidth(m.kind, sizeIndex)
	}
	old := e.marks[e.selected]
	if old.ink == m.ink && old.width == m.width {
		return
	}
	if m.kind == textTool && m.width != old.width {
		e.layoutText(&m, m.points[0], ui.Rect{})
	}
	e.record(e.marks)
	e.marks[e.selected] = m
	if m.kind == mosaic {
		s.refreshEffects(r)
	}
}
