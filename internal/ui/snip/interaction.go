package snip

import (
	"image"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (e *editor) pointer() style.CursorShape {
	if !e.hasCursor || e.box.Empty() {
		return style.CursorCrosshair
	}
	switch e.drag {
	case moving, movingMark:
		return style.CursorGrabbing
	case drawing, framing:
		return style.CursorCrosshair
	case reshaping:
		return resizeCursor(e.grip.edge)
	case resizing:
		return resizeCursor(e.edge)
	}
	if g, ok := e.gripAt(e.cursor); ok {
		return resizeCursor(g.edge)
	}
	if edge := e.resizeEdge(e.cursor); edge != (image.Point{}) {
		return resizeCursor(edge)
	}
	if e.cursor.In(e.box) {
		if e.draggableMarkAt(e.cursor) >= 0 {
			return style.CursorGrab
		}
		switch e.tool {
		case selectTool:
			return style.CursorDefault
		case textTool:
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

// Keep the inside of the crop drawable right up to its edge. With a
// drawing tool active, only the exterior half of each grip resizes it.
func (e *editor) resizeEdge(q image.Point) image.Point {
	if e.box.Empty() || e.tool != selectTool && q.In(e.box) {
		return image.Point{}
	}
	return e.handle(q)
}

// Prefer visible strokes and text over the empty interior of a shape
// drawn around them. The interior still moves the shape when it is empty.
func (e *editor) markAt(q image.Point) int {
	inside := -1
	tolerance := e.scale(4)
	for i := len(e.marks) - 1; i >= 0; i-- {
		m := e.marks[i]
		if m.kind == rectangle || m.kind == ellipse {
			if m.onOutline(q, tolerance) {
				return i
			}
			if inside < 0 && m.contains(q, 0) {
				inside = i
			}
		} else if m.hit(q, tolerance) {
			return i
		}
	}
	return inside
}

func (e *editor) draggableMarkAt(q image.Point) int {
	switch {
	case e.tool == selectTool || e.draft != nil:
		return e.markAt(q)
	case e.tool == textTool:
		if i := e.markAt(q); i >= 0 && e.marks[i].kind == textTool {
			return i
		}
	case e.tool.shape():
		for i := len(e.marks) - 1; i >= 0; i-- {
			m := e.marks[i]
			if m.kind == e.tool && m.onOutline(q, e.scale(4)) {
				return i
			}
		}
	}
	return -1
}

func (e *editor) selectDisplay() {
	e.box = e.limits
	e.selected = -1
	e.tool = selectTool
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
