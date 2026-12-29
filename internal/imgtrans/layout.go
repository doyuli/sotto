package imgtrans

import (
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/ui/composite"
)

// Layout is an immutable snapshot. Unchanged patches share text layouts with
// the previous preview, with positions and wrapping in source pixels.
type Layout struct {
	Regions  []Region
	patches  []patch
	doc      *structure
	Unplaced []Region // Kept as original pixels, with the translation available on hover.
}

type patch struct {
	box           image.Rectangle
	text, marker  *ui.TextLayout
	x, y, markerX float32
	flowed        bool
	reserved      bool
	align         s.Alignment
}

func Prepare(src image.Image, regions []Region, previous *Layout) *Layout {
	// A stream's last complete preview often matches its final response.
	if previous != nil && slices.Equal(previous.Regions, regions) {
		return previous
	}
	l := &Layout{Regions: regions, patches: make([]patch, len(regions))}
	if previous != nil && slices.EqualFunc(previous.Regions, regions, func(a, b Region) bool {
		a.Translation, b.Translation = "", ""
		return a == b
	}) {
		l.doc = previous.doc
	} else {
		previous = nil
		l.doc = analyze(src, regions)
	}
	l.planRows(src.Bounds().Size(), previous)
	if previous != nil && !l.sameReservations(previous) {
		previous = nil
	}
	obstacles := make([]image.Rectangle, 0, len(regions))
	for start := 0; start < len(regions); {
		end := start + bodyRun(regions[start:], l.doc.styles[start:])
		complete := false
		if previous != nil && !l.patches[start].reserved && slices.Equal(regions[start:end], previous.Regions[start:end]) {
			copy(l.patches[start:end], previous.patches[start:end])
			complete = true
		} else if end-start > 1 {
			complete = l.flow(src, start, end, obstacles)
		}
		for i := start; i < end; i++ {
			r := regions[i]
			needsText := r.needsText()
			if needsText && !complete && l.patches[i].text == nil {
				if previous != nil && previous.Regions[i] == r && !previous.patches[i].flowed {
					l.patches[i] = previous.patches[i]
				} else {
					l.patches[i] = l.place(src, i, obstacles)
				}
			}
			if needsText && l.patches[i].text == nil {
				l.Unplaced = append(l.Unplaced, r)
			}
			// The next label may reclaim space even when a translation vanished.
			if previous != nil && previous.patches[i].box != l.patches[i].box {
				previous = nil
			}
		}
		start = end
	}
	return l
}

// A completed row can claim space before a paragraph earlier in OCR
// order. Reuse that paragraph only if the same space is still available.
func (l *Layout) sameReservations(prev *Layout) bool {
	for i, r := range l.Regions {
		old, next := prev.patches[i], l.patches[i]
		if (r.Translation == r.Text) != (prev.Regions[i].Translation == r.Text) ||
			old.reserved != next.reserved || (next.reserved && old.box != next.box) {
			return false
		}
	}
	return true
}

func ink(c color.RGBA) s.Color { return s.RGB(c.R, c.G, c.B) }

func lineText(l *ui.TextLayout) string {
	text := l.Params.Text
	if len(l.Lines) > 1 {
		var b strings.Builder
		for i, line := range l.Lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(string(l.Runes[line.Start:line.End]))
		}
		text = b.String()
	}
	return text
}

// A painter transform disables glyph grid fitting at non-unit scales on
// Windows. Shape directly in display DIPs, keeping the source line breaks
// even when font metrics change at the smaller comparison size.
func previewText(p *ui.Painter, l *ui.TextLayout, scale float32, align s.Alignment) *ui.TextLayout {
	if scale == 1 {
		return l
	}
	text := lineText(l)
	font := l.Params.Style
	shape := func(size float32) *ui.TextLayout {
		st := s.Of(s.FontSize(size), s.FontWeight(font.Weight), s.LineHeight(font.LineHeight))
		if len(l.Lines) > 1 && (align == s.Center || align == s.End) {
			return ui.ShapeRichTextWith([]ui.Span{{Text: text}}, st, ui.TextShape{Align: align})
		}
		return p.ShapeText(text, st, 0)
	}
	size := font.Size * scale
	out := shape(size)
	// Optical sizing can change advances nonlinearly. Remeasure after
	// each correction and bound the work done during a paint.
	width, height := l.Width*scale, l.Height*scale
	for range 4 {
		ratio := float32(1)
		if width > 0 && out.Width > width+.01 {
			ratio = width / out.Width
		}
		if height > 0 && out.Height > height+.01 {
			ratio = min(ratio, height/out.Height)
		}
		if ratio == 1 {
			break
		}
		// Make progress even if a tiny change rounds to the same metrics.
		size *= min(ratio, .995)
		out = shape(size)
	}
	return out
}

// A source line can straddle several translated rows. Erase it once from
// the current snapshot so cached patches need no references to old regions.
func (l *Layout) erase(fill func(image.Rectangle, color.RGBA)) {
	for i, p := range l.patches {
		if p.text == nil {
			continue
		}
		r := l.Regions[i]
		for b := range r.Fragments {
			if !p.flowed {
				// Two OCR boxes can share a sliver of leading. Honor the
				// boundary chosen by separate even when a neighbor stayed put.
				b = b.Intersect(p.box)
			}
			if !b.Empty() {
				fill(b, r.Bg)
			}
		}
	}
}

func (l *Layout) paint(p *ui.Painter, i int, box ui.Rect) {
	t, r := l.patches[i], l.Regions[i]
	sx, sy := box.W/float32(t.box.Dx()), box.H/float32(t.box.Dy())
	scale := min(sx, sy)
	p.Clip(box, 0, func() {
		if t.marker != nil {
			marker := previewText(p, t.marker, scale, s.Start)
			p.Text(marker, box.X+t.markerX*sx, box.Y+t.y*sy, ink(r.Fg))
		}
		text := previewText(p, t.text, scale, t.align)
		y := box.Y + t.y*sy + (t.text.Height*sy-text.Height)/2
		x := box.X + t.x*sx
		if t.align == s.Center {
			x += (t.text.Width*sx - text.Width) / 2
		} else if t.align == s.End {
			x += t.text.Width*sx - text.Width
		}
		p.Text(text, x, y, ink(r.Fg))
	})
}

func (l *Layout) Draw(p *ui.Painter, area ui.Rect, size image.Point) {
	sx, sy := area.W/float32(size.X), area.H/float32(size.Y)
	project := func(b image.Rectangle) ui.Rect {
		return ui.Rect{
			X: area.X + float32(b.Min.X)*sx, Y: area.Y + float32(b.Min.Y)*sy,
			W: float32(b.Dx()) * sx, H: float32(b.Dy()) * sy,
		}
	}
	l.erase(func(b image.Rectangle, bg color.RGBA) { p.Fill(project(b), ink(bg), 0) })
	for i, t := range l.patches {
		if t.text != nil {
			l.paint(p, i, project(t.box))
		}
	}
}

// UnplacedAt limits hover hints to the underlined source regions.
func (l *Layout) UnplacedAt(pt image.Point) (Region, bool) {
	for _, r := range l.Unplaced {
		for b := range r.Fragments {
			if pt.In(b) {
				return r, true
			}
		}
	}
	return Region{}, false
}

// Composite only the painted pixels so transparent PNGs and untouched
// screenshot pixels survive a round trip without resampling.
func (l *Layout) Render(src image.Image) *image.RGBA {
	dst := image.NewRGBA(image.Rectangle{Max: src.Bounds().Size()})
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	l.erase(func(b image.Rectangle, bg color.RGBA) {
		draw.Draw(dst, b, &image.Uniform{C: bg}, image.Point{}, draw.Src)
	})
	background := ui.NewBitmap(dst)
	for i, t := range l.patches {
		if t.text == nil {
			continue
		}
		tile := dst.SubImage(t.box).(*image.RGBA)
		composite.Tile(tile, background, func(p *ui.Painter) {
			l.paint(p, i, ui.Rect{W: float32(t.box.Dx()), H: float32(t.box.Dy())})
		})
	}
	return dst
}
