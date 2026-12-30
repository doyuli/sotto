package imgtrans

import (
	"image"
	"math"
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/ocr/pipeline"
)

func bodyRow(r Region, style blockStyle) bool {
	return !style.fixed && style.align == s.Start && !r.IsHeading && !r.IsLiteral &&
		r.Translation != r.Text && r.LineHeight > 0 && !r.Box.Empty() &&
		(r.IsList || float64(r.Box.Dx()) >= 6*r.LineHeight)
}

// Multiline prose has its own source pitch and top anchor. Only lists and
// aligned single rows need to share the available height.
func bodyRun(rows []Region, styles []blockStyle) int {
	canShare := func(i int) bool {
		r := rows[i]
		return (r.IsList || r.LineCount <= 1) && bodyRow(r, styles[i])
	}
	first := rows[0]
	h := first.LineHeight
	if !canShare(0) {
		return 1
	}
	for i := 1; i < len(rows); i++ {
		r := rows[i]
		gap := float64(r.Box.Min.Y - rows[i-1].Box.Max.Y)
		if !canShare(i) || r.LineHeight < .75*h || r.LineHeight > 1.32*h ||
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
	clean := func(area image.Rectangle) bool {
		return cleanBackground(src, area, rows[0].Bg)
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

func fitBodySize(rows []Region, area, content image.Rectangle, base float32, out []patch) bool {
	// Multiline items can use their original line spacing to estimate a
	// shared size. A single compact row keeps the whole run at its usual size.
	high := maxFontSize
	for _, r := range rows {
		high = min(high, int(paragraphSize(r, base)))
		if high == int(base) {
			break
		}
	}
	// Whole source pixels suffice for a shared type size. Keep the last
	// successful trial, so a failed measurement never leaks into a preview.
	low := min(int(base), max(10, int(math.Ceil(float64(base)*.7))))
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
	bounds := content.Sub(area.Min)
	for i, r := range rows {
		p := &trial[i]
		if !p.shapeBody(r.Translation, style, size, bounds, r.LineCount > 1) {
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
	// Keep each item's source center whenever possible. Reserve the minimum
	// space for the remaining items before letting a wrapped line move down.
	remaining := used + (len(rows)-1)*gap
	y, top := content.Min.Y, area.Min.Y
	for i := range trial {
		p := &trial[i]
		h := int(math.Ceil(float64(p.text.Height)))
		y = max(y, min(centerY(rows[i].Box)-h/2, content.Max.Y-remaining))
		bottom := y + h + gap/2
		if i == len(trial)-1 {
			bottom = area.Max.Y
		}
		p.box = image.Rect(area.Min.X, top, area.Max.X, bottom)
		p.y = float32(y - top)
		p.flowed = true
		remaining -= h + gap
		top, y = bottom, y+h+gap
	}
	return true
}

const paragraphLeading = 1.36

// OCR rectangles measure ink, not the distance between lines. Recover
// that distance from the source, limiting the effect of unusually wide gaps.
func paragraphSize(r Region, base float32) float32 {
	if r.geometry == nil || len(r.geometry.rows) < 2 {
		return base
	}
	rows := r.geometry.rows
	pitch := float32(centerY(rows[len(rows)-1])-centerY(rows[0])) / float32(len(rows)-1)
	return max(base, min(maxFontSize, float32(r.LineHeight)*1.1, pitch/paragraphLeading))
}

// Keep the first line anchored when a translation needs fewer rows.
func fitParagraph(r Region, box, anchor image.Rectangle, base float32) patch {
	target := paragraphSize(r, base)
	var best patch
	fit := func(size, leading float32) bool {
		p := patch{box: box, align: s.Start}
		font := s.Of(s.FontSize(size), s.FontWeight(400), s.LineHeight(leading))
		if !p.shapeBody(r.Translation, font, size, anchor.Sub(box.Min), true) {
			return false
		}
		if prev := best.text; prev != nil && size > target {
			// A larger font can force ordinary wrapping, leaving less ink
			// vertically or just a few characters on an extra line.
			if p.text.Height < prev.Height || (len(p.text.Lines) > len(prev.Lines) && shortLastLine(p.text)) {
				return false
			}
		}
		p.y = float32(anchor.Min.Y - box.Min.Y)
		best = p
		return true
	}
	if !fitFontSize(target, base/target, func(size float32) bool { return fit(size, paragraphLeading) }) {
		return patch{}
	}
	// Share excess height between the font and line spacing. Keep a short
	// translation in the same type hierarchy as the surrounding text.
	text := best.text
	height := float32(anchor.Dy()) - .01 // Allow for fractional line rounding.
	n := len(text.Lines)
	if n < 2 || text.Height >= height*.92 || text.Params.Style.Size < target {
		return best
	}
	scale := min(float32(1.15), float32(math.Sqrt(float64(height/text.Height))))
	size := min(maxFontSize, target*scale)
	line := height / float32(n)
	if fit(size, min(1.56, line/size)) {
		return best
	}
	// A wider glyph may move a sentence onto a new line. Try that line
	// at normal spacing before retaining the original font size.
	extra := height / float32(n+1) / paragraphLeading
	if extra > target && fit(min(size, extra), paragraphLeading) {
		return best
	}
	fit(target, min(1.56, line/target))
	return best
}

// Keep the marker outside the line measure so wrapped lines start under
// the first word, including when the crop contains just one list item.
func (p *patch) shapeBody(text string, style s.Attr, size float32, content image.Rectangle, multiline bool) bool {
	text = strings.TrimSpace(text)
	p.x = float32(content.Min.X)
	if marker := pipeline.ListMarker(text); marker != "" && marker != text {
		p.markerX = p.x
		p.marker = ui.ShapeText(marker, style, 0)
		p.x += max(size*.85, p.marker.Width+size*.25)
		text = strings.TrimSpace(text[len(marker):])
	}
	width := float32(content.Max.X) - p.x
	if width <= 0 {
		return false
	}
	height := float32(content.Dy())
	p.text = ui.ShapeText(text, style, 0)
	if p.text.Width <= width {
		return p.text.Height <= height
	}
	// A trailing space at a wrap can extend past the line measure.
	// Allow a small right inset while checking against the full painted box.
	measure := width - min(width*.05, size*.4)
	wrap := func(value string, balance bool) *ui.TextLayout {
		return ui.ShapeRichTextWith([]ui.Span{{Text: value}}, style, ui.TextShape{Width: measure, NoBreakWords: true, Pretty: true, Balance: balance})
	}
	paragraph := multiline && len(p.text.Lines) == 1
	if paragraph {
		if hint := paragraphBreaks(p.text, measure); hint != "" {
			lines := wrap(hint, false)
			if lines.Width <= width && lines.Height <= height && !shortLastLine(lines) {
				p.text = lines
				return true
			}
		}
	}
	p.text = wrap(text, false)
	// Keep the full source measure unless only a few characters spill over.
	if paragraph && shortLastLine(p.text) && p.text.Height <= height {
		lines := wrap(text, true)
		if lines.Width <= width && lines.Height <= p.text.Height {
			p.text = lines
		}
	}
	return p.text.Width <= width && p.text.Height <= height
}

func shortLastLine(l *ui.TextLayout) bool {
	return len(l.Lines) > 1 && l.Lines[len(l.Lines)-1].Width < l.Width*.3
}

// A short sentence in the middle of a paragraph should flow straight
// into the next one. Only prefer punctuation close to the right edge,
// leaving the rest to the native line breaker.
func paragraphBreaks(l *ui.TextLayout, width float32) string {
	const stops = "。！？；，、"
	if !strings.ContainsAny(l.Params.Text, stops) {
		return ""
	}
	var b strings.Builder
	start, last := 0, 0
	var left, end float32
	for _, g := range l.Lines[0].Glyphs {
		if g.RTL {
			return ""
		}
		i := g.Cluster
		if i > 0 && i < len(l.Runes) && strings.ContainsRune(stops, l.Runes[i-1]) && !unicode.IsPunct(l.Runes[i]) && !unicode.IsMark(l.Runes[i]) {
			last, end = i, g.X
		}
		if g.X+g.Advance-left <= width {
			continue
		}
		if last <= start || end-left < width*.8 {
			break
		}
		b.WriteString(strings.TrimSpace(string(l.Runes[start:last])))
		b.WriteByte('\n')
		start, left = last, end
	}
	if start == 0 {
		return ""
	}
	b.WriteString(strings.TrimSpace(string(l.Runes[start:])))
	return b.String()
}
