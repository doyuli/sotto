package imgtrans

import (
	"image"
	"math"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OCR bounding boxes often share a few pixels of leading. Split that
// sliver between the rows instead of discarding both translations.
func separate(box, neighbor image.Rectangle, tolerance int) image.Rectangle {
	overlap := box.Intersect(neighbor)
	if overlap.Empty() {
		return box
	}
	if overlap.Dy() <= tolerance && overlap.Dy() < min(box.Dy(), neighbor.Dy())/2 {
		mid := overlap.Min.Y + overlap.Dy()/2
		if box.Min.Y < neighbor.Min.Y {
			box.Max.Y = mid
		} else {
			box.Min.Y = mid
		}
	} else if overlap.Dx() <= tolerance && overlap.Dx() < min(box.Dx(), neighbor.Dx())/2 {
		mid := overlap.Min.X + overlap.Dx()/2
		if box.Min.X < neighbor.Min.X {
			box.Max.X = mid
		} else {
			box.Min.X = mid
		}
	} else {
		return image.Rectangle{}
	}
	return box
}

// Extend in whole strips only. A single divider, icon or change of
// background stops expansion even when the OCR engine missed it.
func extend(src image.Image, r Region, box image.Rectangle, delta image.Point, limit int, obstacles []image.Rectangle) image.Rectangle {
	// Code and table rows must stay aligned with neighboring columns.
	// Let the font shrink when its line metrics exceed the OCR row height.
	if r.IsLiteral && delta.Y != 0 {
		return box
	}
	bounds := image.Rectangle{Max: src.Bounds().Size()}
	reach := box.Union(box.Add(delta.Mul(limit))).Intersect(bounds)
	for _, other := range obstacles {
		if !reach.Overlaps(other) {
			continue
		}
		switch {
		case delta.X > 0:
			reach.Max.X = min(reach.Max.X, max(box.Max.X, other.Min.X-1))
		case delta.X < 0:
			reach.Min.X = max(reach.Min.X, min(box.Min.X, other.Max.X+1))
		case delta.Y > 0:
			reach.Max.Y = min(reach.Max.Y, max(box.Max.Y, other.Min.Y-1))
		case delta.Y < 0:
			reach.Min.Y = max(reach.Min.Y, min(box.Min.Y, other.Max.Y+1))
		}
	}
	origin := src.Bounds().Min
	for step := 0; step < limit && box != reach; step++ {
		strip := box
		switch {
		case delta.X > 0:
			strip.Min.X = box.Max.X
			strip.Max.X++
		case delta.X < 0:
			strip.Max.X = box.Min.X
			strip.Min.X--
		case delta.Y > 0:
			strip.Min.Y = box.Max.Y
			strip.Max.Y++
		case delta.Y < 0:
			strip.Max.Y = box.Min.Y
			strip.Min.Y--
		}
		for y := strip.Min.Y; y < strip.Max.Y; y++ {
			for x := strip.Min.X; x < strip.Max.X; x++ {
				if distanceSquared(readPixel(src, x+origin.X, y+origin.Y), r.Bg) > 28*28 {
					return box
				}
			}
		}
		box = box.Union(strip)
	}
	return box
}

func preferredSize(height float64) float32 {
	return max(float32(8), min(72, float32(height)*.76))
}

// The inset belongs to the whole crop. Keep the original OCR rectangles
// for erasing source pixels, including those inside the margin.
func textBounds(size image.Point) image.Rectangle {
	inset := min(12, min(size.X, size.Y)/12)
	return image.Rectangle{Max: size}.Inset(inset)
}

func place(src image.Image, regions []Region, i int, placed []patch, obstacles []image.Rectangle) patch {
	r := regions[i]
	b := r.Box.Intersect(image.Rectangle{Max: src.Bounds().Size()})
	if b.Empty() {
		return patch{}
	}
	margin := max(1, int(math.Round(r.LineHeight*.18)))
	for j, n := range regions {
		if i == j {
			continue
		}
		other := n.Box
		if b.Overlaps(other) {
			b = separate(b, other, margin)
			if b.Empty() {
				return patch{}
			}
		}
		if j < i && !placed[j].box.Empty() {
			other = placed[j].box
			if b.Overlaps(other) {
				return patch{}
			}
		}
		obstacles = append(obstacles, other)
	}
	size := src.Bounds().Size()
	bounds := textBounds(size)
	p := fitLabel(src, r, b, bounds, margin, obstacles)
	// Even an interior label can need the outer margin when a nearby
	// divider blocks expansion on the opposite side.
	full := image.Rectangle{Max: size}
	if p.text == nil && bounds != full {
		return fitLabel(src, r, b, full, margin, obstacles)
	}
	return p
}

func fitLabel(src image.Image, r Region, b, bounds image.Rectangle, margin int, obstacles []image.Rectangle) patch {
	anchor := b.Intersect(bounds)
	if anchor.Empty() {
		return patch{}
	}
	weight := 400
	if r.IsHeading {
		weight = 600
	}
	// A label such as "Notifications" must not break mid-word just
	// because there is vertical room below a two-character source.
	singleWord := strings.IndexFunc(r.Translation, func(c rune) bool {
		return unicode.IsSpace(c) || unicode.In(c, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}) < 0
	shape := func(size, width float32) *ui.TextLayout {
		if singleWord {
			width = 0
		}
		return ui.ShapeText(r.Translation, s.Of(s.FontSize(size), s.FontWeight(weight)), width)
	}
	size := preferredSize(r.LineHeight)
	text := shape(size, 0)
	fits := func(area image.Rectangle, l *ui.TextLayout) bool {
		return l.Width <= float32(area.Dx()) && l.Height <= float32(area.Dy())
	}
	// Keep the original alignment if possible. Only cover the extra
	// background occupied by the final layout.
	finish := func(area image.Rectangle, l *ui.TextLayout) patch {
		w, h := max(anchor.Dx(), int(math.Ceil(float64(l.Width)))), max(anchor.Dy(), int(math.Ceil(float64(l.Height))))
		x := min(anchor.Min.X, area.Max.X-w)
		y := max(area.Min.Y, min(area.Max.Y-h, anchor.Min.Y-(h-anchor.Dy())/2))
		box := b.Union(image.Rect(x, y, x+w, y+h))
		return patch{box: box, text: l, x: float32(x - box.Min.X), y: float32(y-box.Min.Y) + (float32(h)-l.Height)/2}
	}
	if fits(anchor, text) {
		return finish(anchor, text)
	}
	if r.LineCount > 1 {
		if wrapped := shape(size, float32(anchor.Dx())); fits(anchor, wrapped) {
			return finish(anchor, wrapped)
		}
	}
	// Try horizontal space first, including the free leading inset of a
	// centered button. Then allow up to two more lines on a uniform surface.
	extra := min(int(math.Ceil(float64(text.Width)))-anchor.Dx(), max(b.Dx(), int(18*r.LineHeight)))
	wide := b
	if extra > 0 {
		wide = extend(src, r, b, image.Pt(1, 0), min(extra, bounds.Max.X-anchor.Max.X), obstacles)
		if left := extra - (wide.Dx() - b.Dx()); left > 0 {
			wide = extend(src, r, wide, image.Pt(-1, 0), left, obstacles)
		}
	}
	available := wide.Intersect(bounds)
	if fits(available, text) {
		return finish(available, text)
	}
	candidates := []image.Rectangle{available}
	for _, area := range []image.Rectangle{wide, b} {
		h := max(2, int(r.LineHeight*2.2))
		if singleWord {
			h = margin * 2
		}
		tall := extend(src, r, area, image.Pt(0, 1), h, obstacles)
		tall = extend(src, r, tall, image.Pt(0, -1), min(h-(tall.Dy()-area.Dy()), max(margin, int(r.LineHeight))), obstacles)
		if tall != area {
			candidates = append(candidates, tall.Intersect(bounds))
		}
		if wide == b || singleWord {
			break
		}
	}
	fit := func(size float32) patch {
		for _, area := range candidates {
			// Prefer a wrapped paragraph aligned with the other labels
			// over reclaiming a few pixels of its left inset.
			if !singleWord && area.Min.X < anchor.Min.X {
				aligned := area
				aligned.Min.X = anchor.Min.X
				if l := shape(size, float32(aligned.Dx())); fits(aligned, l) {
					return finish(aligned, l)
				}
			}
			l := shape(size, float32(area.Dx()))
			if fits(area, l) {
				return finish(area, l)
			}
		}
		return patch{}
	}
	if p := fit(size); p.text != nil {
		return p
	}
	low, high := min(size, max(float32(10), size*.6)), size
	best := fit(low)
	if best.text == nil {
		return patch{}
	}
	for range 5 {
		mid := (low + high) / 2
		if p := fit(mid); p.text != nil {
			low, best = mid, p
		} else {
			high = mid
		}
	}
	return best
}
