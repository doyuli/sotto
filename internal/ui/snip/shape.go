package snip

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

const minGripSpan = 28 // DIPs required to show a midpoint between corners

func (t tool) shape() bool {
	return t == rectangle || t == ellipse || t == line || t == arrow
}

// Leave the interior available for drawing nested shapes with the same tool.
func (m mark) onOutline(q image.Point, tolerance int) bool {
	if m.kind == line || m.kind == arrow {
		return m.hit(q, tolerance)
	}
	reach := tolerance + (m.width+1)/2
	return m.contains(q, -reach) && !m.contains(q, reach)
}

func (m mark) contains(q image.Point, inset int) bool {
	b := m.bounds().Inset(inset)
	if !q.In(b) {
		return false
	}
	if m.kind == rectangle {
		return true
	}
	x := float64(2*q.X-b.Min.X-b.Max.X) / float64(b.Dx())
	y := float64(2*q.Y-b.Min.Y-b.Max.Y) / float64(b.Dy())
	return x*x+y*y <= 1
}

type shapeGrip struct {
	at   image.Point
	edge image.Point // -1, 0, +1 per axis. Both zero for a line endpoint.
}

// Drawing and hit testing must agree on which grips fit small shapes.
func (m mark) grips(minSpan int) []shapeGrip {
	switch m.kind {
	case line, arrow:
		return []shapeGrip{{at: m.points[0]}, {at: m.points[1]}}
	case rectangle, ellipse:
		r := m.bounds()
		grips := make([]shapeGrip, 0, 8)
		for x := -1; x <= 1; x++ {
			for y := -1; y <= 1; y++ {
				if x == 0 && y == 0 || x == 0 && r.Dx() < minSpan || y == 0 && r.Dy() < minSpan {
					continue
				}
				at := r.Min.Add(image.Pt((x+1)*r.Dx()/2, (y+1)*r.Dy()/2))
				grips = append(grips, shapeGrip{at, image.Pt(x, y)})
			}
		}
		return grips
	}
	return nil
}

func (e *editor) gripAt(q image.Point) (shapeGrip, bool) {
	// Shape coordinates include the crop's right and bottom edges, even
	// though image.Rectangle excludes those pixels from the output.
	if e.selected < 0 || e.hideTools || e.draft != nil || clampToBox(q, e.box) != q {
		return shapeGrip{}, false
	}
	radius := e.scale(6)
	best := radius*radius + 1
	var hit shapeGrip
	for _, g := range e.marks[e.selected].grips(e.scale(minGripSpan)) {
		if clampToBox(g.at, e.box) != g.at {
			continue
		}
		d := q.Sub(g.at)
		if dist := d.X*d.X + d.Y*d.Y; dist < best {
			best, hit = dist, g
		}
	}
	return hit, best <= radius*radius
}

func (e *editor) drawSelection(p *ui.Painter, m mark) {
	if !m.kind.shape() {
		drawMarkSelection(p, e.view.rect(m.bounds().Inset(-e.scale(5))))
		return
	}
	if m.kind == ellipse {
		drawMarkSelection(p, e.view.rect(m.bounds()))
	}
	for _, g := range m.grips(e.scale(minGripSpan)) {
		x, y := e.view.point(g.at)
		r := ui.Rect{X: x - 3.5, Y: y - 3.5, W: 7, H: 7}
		p.Fill(r, s.Hex("#ffffff"), 1.5)
		p.Border(r, s.Hex(design.SelectionLight), 1.5, 1.5)
	}
}

// Derive every frame from the press geometry. A grip may be grabbed off
// center, and crossing the opposite edge must not swap the anchored side.
func (m mark) reshaped(g shapeGrip, delta image.Point, box image.Rectangle, shift bool) mark {
	if delta == (image.Point{}) {
		return m
	}
	a, b := m.points[0], m.points[1]
	q := clampToBox(g.at.Add(delta), box)
	segment := m.kind == line || m.kind == arrow
	if shift && (segment || g.edge.X*g.edge.Y != 0) {
		opposite := a.Add(b).Sub(g.at)
		q = constrain(m.kind, opposite, q)
	}
	if segment {
		if g.at == a {
			a = q
		} else {
			b = q
		}
	} else {
		// Either diagonal may have been used to draw the shape.
		if g.edge.X != 0 {
			if g.at.X == a.X {
				a.X = q.X
			} else {
				b.X = q.X
			}
		}
		if g.edge.Y != 0 {
			if g.at.Y == a.Y {
				a.Y = q.Y
			} else {
				b.Y = q.Y
			}
		}
	}
	if a == b || !segment && (a.X == b.X || a.Y == b.Y) {
		return m
	}
	m.points = []image.Point{a, b}
	return m
}

func clampToBox(q image.Point, box image.Rectangle) image.Point {
	return image.Pt(max(box.Min.X, min(q.X, box.Max.X)), max(box.Min.Y, min(q.Y, box.Max.Y)))
}
