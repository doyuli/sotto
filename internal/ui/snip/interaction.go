package snip

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

func (e *editor) pointer() ui.Cursor {
	if !e.hasCursor || e.box.Empty() {
		return ui.CursorCrosshair
	}
	switch e.drag {
	case moving, movingMark:
		return ui.CursorGrabbing
	case drawing, framing:
		return ui.CursorCrosshair
	}
	edge := e.edge
	if e.drag != resizing {
		edge = e.resizeEdge(e.cursor)
	}
	switch {
	case edge.X*edge.Y > 0:
		return ui.CursorResizeNWSE
	case edge.X*edge.Y < 0:
		return ui.CursorResizeNESW
	case edge.X != 0:
		return ui.CursorResizeEW
	case edge.Y != 0:
		return ui.CursorResizeNS
	}
	if e.cursor.In(e.box) {
		switch e.tool {
		case selectTool:
			return ui.CursorGrab
		case textTool:
			return ui.CursorText
		}
	}
	return ui.CursorCrosshair
}

// Keep the inside of the crop drawable right up to its edge. With a
// drawing tool active, only the exterior half of each grip resizes it.
func (e *editor) resizeEdge(q image.Point) image.Point {
	if e.box.Empty() || e.tool != selectTool && q.In(e.box) {
		return image.Point{}
	}
	return e.handle(q)
}

func (e *editor) markAt(q image.Point) int {
	for i := len(e.marks) - 1; i >= 0; i-- {
		if e.marks[i].hit(q, e.scale(4)) {
			return i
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

func (e *editor) strokeWidth(kind tool, size int) int {
	if kind == textTool {
		return e.scale(14 + 6*size)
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
		m.ink = ui.Hex(inks[inkIndex])
	}
	if sizeIndex >= 0 {
		m.width = e.strokeWidth(m.kind, sizeIndex)
	}
	old := e.marks[e.selected]
	if old.ink == m.ink && old.width == m.width {
		return
	}
	e.record(e.marks)
	e.marks[e.selected] = m
	if m.effect() {
		s.refreshEffects(r)
	}
}
