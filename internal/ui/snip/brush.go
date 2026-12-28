package snip

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Circles at the sample points and connecting strips wind the same way.
// The nonzero clip therefore stays solid at corners and self-intersections.
func (m mark) clipBrush(p *ui.Painter, v projection, paint func()) {
	radius := float32(m.width) * v.sx / 2
	x, y := v.point(m.points[0])
	var path ui.Path
	path.Circle(x, y, radius)
	// Keep each mask local to part of the stroke. A fast diagonal swipe
	// otherwise allocates a screen-sized mask and can exceed MyGo's clip limit.
	limit := 512 / p.Scale()
	var length float32
	for _, pt := range m.points[1:] {
		endX, endY := v.point(pt)
		dx, dy := endX-x, endY-y
		dist := float32(math.Hypot(float64(dx), float64(dy)))
		if dist == 0 {
			continue
		}
		nx, ny := dy*radius/dist, -dx*radius/dist
		parts := int(math.Ceil(float64(dist / limit)))
		step := dist / float32(parts)
		for i := 1; i <= parts; i++ {
			if length+step > limit {
				p.ClipPath(&path, paint)
				path.Reset().Circle(x, y, radius)
				length = 0
			}
			t := float32(parts-i) / float32(parts)
			a, b := endX-dx*t, endY-dy*t
			path.MoveTo(x+nx, y+ny).LineTo(a+nx, b+ny).
				LineTo(a-nx, b-ny).LineTo(x-nx, y-ny).Close()
			path.Circle(a, b, radius)
			x, y = a, b
			length += step
		}
	}
	p.ClipPath(&path, paint)
}

func (e *editor) brushCursor(p *ui.Painter) {
	x, y := e.view.point(e.cursor)
	radius := float32(e.strokeWidth(e.tool, e.size)) * e.view.sx / 2
	var path ui.Path
	path.Circle(x, y, radius)
	p.StrokePath(&path, 2.5, s.Hex("#101828b3"))
	p.StrokePath(&path, 1, s.Hex("#ffffff"))
}
