package imgtrans

import (
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func anchorX(b image.Rectangle, width float32, align s.Alignment) float32 {
	switch align {
	case s.End:
		return float32(b.Max.X) - width
	case s.Center:
		return (float32(b.Min.X+b.Max.X) - width) / 2
	default:
		return float32(b.Min.X)
	}
}

func weight(r Region) int {
	if r.IsHeading {
		return 600
	}
	return 400
}

// Solve each row in physical order. A right-to-left pass reserves the
// minimum room for every suffix. The forward pass can then stay as close
// as possible to each source anchor without starving a later label.
func (l *Layout) fitRow(row []int, bounds image.Rectangle) bool {
	size := l.doc.styles[row[0]].size
	for _, i := range row {
		style := l.doc.styles[i]
		size = min(size, style.size)
		// Staggered baselines can reach the same strip from opposite sides.
		for _, other := range l.patches {
			if style.lane.Overlaps(other.box) {
				return false
			}
		}
	}
	gutter := max(1, int(size*.25))
	trial := make([]patch, len(row))
	fit := func(px float32) bool {
		right := bounds.Max.X
		for k := len(row) - 1; k >= 0; k-- {
			i := row[k]
			r, style := l.Regions[i], l.doc.styles[i]
			text := ui.ShapeText(r.Translation, s.Of(s.FontSize(px), s.FontWeight(weight(r))), 0)
			w := int(math.Ceil(float64(text.Width)))
			area := style.lane.Intersect(bounds)
			right = min(right, area.Max.X)
			if area.Empty() || text.Height > float32(area.Dy()) || len(text.Lines) != 1 ||
				right-w < area.Min.X || right < r.Box.Intersect(bounds).Max.X {
				return false
			}
			trial[k] = patch{text: text, reserved: true, align: style.align, box: image.Rect(right-w, area.Min.Y, right, area.Max.Y)}
			right = min(right-w, r.Box.Min.X) - gutter
		}
		left := bounds.Min.X
		for k, i := range row {
			r, style, p := l.Regions[i], l.doc.styles[i], &trial[k]
			left = max(left, style.lane.Min.X)
			if float32(left)+p.text.Width > float32(p.box.Max.X) {
				return false
			}
			x := max(float32(left), min(anchorX(r.Box, p.text.Width, style.align), float32(p.box.Max.X)-p.text.Width))
			y := float32(p.box.Min.Y) + (float32(p.box.Dy())-p.text.Height)/2
			p.box = r.Box.Union(image.Rect(int(x), p.box.Min.Y, int(math.Ceil(float64(x+p.text.Width))), p.box.Max.Y))
			p.x, p.y = x-float32(p.box.Min.X), y-float32(p.box.Min.Y)
			left = p.box.Max.X + gutter
		}
		for k, i := range row {
			l.patches[i] = trial[k]
		}
		return true
	}
	// A single outlier should not reduce an entire toolbar to tiny print.
	fraction := float32(.72)
	if len(row) == 2 {
		fraction = .6
	}
	return fitFontSize(size, fraction, fit)
}

// Only reserved patches exist during the row pass. An unchanged prefix
// therefore has exactly the same constraints as the previous snapshot.
func (l *Layout) planRows(size image.Point, previous *Layout) {
	for _, row := range l.doc.rows {
		if previous != nil {
			for _, i := range row {
				if l.Regions[i].Translation != previous.Regions[i].Translation {
					previous = nil
					break
				}
			}
		}
		if previous != nil {
			for _, i := range row {
				if previous.patches[i].reserved {
					l.patches[i] = previous.patches[i]
				}
			}
			continue
		}
		for len(row) > 0 {
			n := 0
			for _, i := range row {
				if !l.Regions[i].needsText() {
					break
				}
				n++
			}
			if n >= 2 {
				group := row[:n]
				if !l.fitRow(group, textBounds(size)) {
					l.fitRow(group, image.Rectangle{Max: size})
				}
			}
			row = row[min(n+1, len(row)):]
		}
	}
}
