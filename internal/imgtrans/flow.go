package imgtrans

import (
	"image"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func bodyRow(r Region, style blockStyle) bool {
	return !style.fixed && style.align == s.Start && !r.IsHeading && !r.IsLiteral &&
		r.Translation != r.Text && r.LineHeight > 0 && !r.Box.Empty() &&
		(r.IsList || float64(r.Box.Dx()) >= 6*r.LineHeight)
}

// Keep short UI labels, headings and neighboring columns anchored. Long
// aligned rows can share a line measure even when OCR missed a list marker.
func bodyRun(rows []Region, styles []blockStyle) int {
	first := rows[0]
	h := first.LineHeight
	if !bodyRow(first, styles[0]) {
		return 1
	}
	for i := 1; i < len(rows); i++ {
		r := rows[i]
		gap := float64(r.Box.Min.Y - rows[i-1].Box.Max.Y)
		if !bodyRow(r, styles[i]) || r.LineHeight < .75*h || r.LineHeight > 1.32*h ||
			gap < -.15*h || gap > h || math.Abs(float64(r.Box.Min.X-first.Box.Min.X)) > .55*h ||
			distanceSquared(r.Bg, first.Bg) > 18*18 || distanceSquared(r.Fg, first.Fg) > 85*85 {
			return i
		}
	}
	return len(rows)
}

// Reflow only across clean background. A rule, icon or other label between
// OCR boxes must not be erased when the translated rows change height.
func cleanGaps(src image.Image, rows []Region, box image.Rectangle) bool {
	origin := src.Bounds().Min
	clean := func(area image.Rectangle) bool {
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				if distanceSquared(readPixel(src, x+origin.X, y+origin.Y), rows[0].Bg) > 28*28 {
					return false
				}
			}
		}
		return true
	}
	top := box.Min.Y
	for _, r := range rows {
		b := r.Box
		if top < b.Min.Y && !clean(image.Rect(box.Min.X, top, box.Max.X, b.Min.Y)) {
			return false
		}
		if !clean(image.Rect(box.Min.X, b.Min.Y, b.Min.X, b.Max.Y)) || !clean(image.Rect(b.Max.X, b.Min.Y, box.Max.X, b.Max.Y)) {
			return false
		}
		top = b.Max.Y
	}
	return true
}

func (l *Layout) flow(src image.Image, start, end int, obstacles []image.Rectangle) bool {
	rows := l.Regions[start:end]
	var area image.Rectangle
	for _, r := range rows {
		if r.Translation == "" {
			return false
		}
		area = area.Union(r.Box)
	}
	if !area.In(image.Rectangle{Max: src.Bounds().Size()}) {
		return false
	}
	for i, r := range l.Regions {
		if i >= start && i < end {
			continue
		}
		b := r.Box
		if !l.patches[i].box.Empty() {
			b = l.patches[i].box
		}
		if area.Overlaps(b) {
			return false
		}
		obstacles = append(obstacles, b)
	}
	if !cleanGaps(src, rows, area) {
		return false
	}

	heights := make([]float64, len(rows))
	for i, r := range rows {
		heights[i] = r.LineHeight
	}
	slices.Sort(heights)
	h := heights[len(rows)/2]
	// Keep the left edge fixed and leave a gutter on the right.
	wide := extend(src, rows[0], area, image.Pt(1, 0), min(area.Dx(), int(18*h)), obstacles)
	wide.Max.X = max(area.Max.X, wide.Max.X-int(h*.4))
	content := wide.Intersect(textBounds(src.Bounds().Size()))
	size := preferredSize(h)
	out := l.patches[start:end]
	if !content.Empty() && fitBodySize(rows, area, content, size, out) {
		return true
	}
	// A wrapped item may need space from its neighbors. Give up the crop
	// inset before giving up the shared layout, keeping the checked gutter.
	return content != wide && fitBodySize(rows, area, wide, size, out)
}

func fitBodySize(rows []Region, area, content image.Rectangle, size float32, out []patch) bool {
	// Whole source pixels suffice for a shared type size. Keep the last
	// successful trial, so a failed measurement never leaks into a preview.
	high := int(size)
	low := min(high, max(10, int(math.Ceil(float64(size)*.7))))
	trial := make([]patch, len(rows))
	fit := func(px int) bool {
		if !fitBody(rows, area, content, float32(px), trial) {
			return false
		}
		copy(out, trial)
		return true
	}
	if fit(high) {
		return true
	}
	for low < high {
		mid := (low + high) / 2
		if fit(mid) {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return out[0].text != nil
}

func fitBody(rows []Region, area, content image.Rectangle, size float32, trial []patch) bool {
	style := s.Of(s.FontSize(size), s.FontWeight(400), s.LineHeight(1.22))
	used := 0
	gap := max(1, int(math.Ceil(float64(size)*.25)))
	for i, r := range rows {
		text := strings.TrimSpace(r.Translation)
		p := &trial[i]
		p.x = float32(content.Min.X - area.Min.X)
		for _, marker := range []string{"•", "●", "▪", "- "} {
			if rest, ok := strings.CutPrefix(text, marker); ok && strings.TrimSpace(rest) != "" {
				p.markerX = p.x
				p.marker = ui.ShapeText(strings.TrimSpace(marker), style, 0)
				p.x += max(size*.85, p.marker.Width+size*.25)
				text = strings.TrimSpace(rest)
				break
			}
		}
		width := float32(content.Max.X-area.Min.X) - p.x
		if width <= 0 {
			return false
		}
		// A trailing space at a wrap can extend past the line measure.
		// Allow a small right inset while checking against the full painted box.
		inset := min(width*.05, size*.4)
		p.text = ui.ShapeText(text, style, 0)
		if p.text.Width > width {
			p.text = ui.ShapeRichTextWith([]ui.Span{{Text: text}}, style, ui.TextShape{Width: width - inset, NoBreakWords: true, Pretty: true})
		}
		if p.text.Width > width {
			return false
		}
		// Erase all the original rows, but only use as much of the clear
		// margin as the new glyphs actually need.
		area.Max.X = max(area.Max.X, area.Min.X+int(math.Ceil(float64(p.x+p.text.Width))))
		used += int(math.Ceil(float64(p.text.Height)))
		if used+(len(rows)-1)*gap > content.Dy() {
			return false
		}
	}
	gap = min(int(size*.85), (content.Dy()-used)/(len(rows)-1))
	y := content.Min.Y + (content.Dy()-used-gap*(len(rows)-1))/2
	top := area.Min.Y
	for i := range trial {
		p := &trial[i]
		yEnd := y + int(math.Ceil(float64(p.text.Height)))
		bottom := yEnd + gap/2
		if i == len(trial)-1 {
			bottom = area.Max.Y
		}
		p.box = image.Rect(area.Min.X, top, area.Max.X, bottom)
		p.y = float32(y - top)
		p.flowed = true
		top, y = bottom, yEnd+gap
	}
	return true
}
