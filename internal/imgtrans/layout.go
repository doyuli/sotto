package imgtrans

import (
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Layout is an immutable snapshot. Unchanged patches share text layouts with
// the previous preview, with positions and wrapping in source pixels.
type Layout struct {
	Regions  []Region
	patches  []patch
	Unplaced []Region // Kept as original pixels, with the translation available on hover.
}

type patch struct {
	box           image.Rectangle
	text, marker  *ui.TextLayout
	x, y, markerX float32
	flowed        bool
}

func Prepare(src image.Image, regions []Region, previous *Layout) *Layout {
	// A stream's last complete preview often matches its final response.
	if previous != nil && slices.Equal(previous.Regions, regions) {
		return previous
	}
	l := &Layout{Regions: regions, patches: make([]patch, len(regions))}
	// A previously translated row can become a fixed label or vice versa.
	// Its neighbors must then recompute both their group and its font size.
	reuse := previous != nil && slices.EqualFunc(previous.Regions, regions, func(a, b Region) bool {
		if (a.Translation == a.Text) != (b.Translation == b.Text) {
			return false
		}
		a.Translation, b.Translation = "", ""
		return a == b
	})
	obstacles := make([]image.Rectangle, 0, len(regions))
	for start := 0; start < len(regions); {
		end := start + bodyRun(regions[start:])
		complete := false
		if reuse && slices.Equal(regions[start:end], previous.Regions[start:end]) {
			copy(l.patches[start:end], previous.patches[start:end])
			complete = true
		} else if end-start > 1 {
			complete = l.flow(src, start, end, obstacles)
		}
		for i := start; i < end; i++ {
			r := regions[i]
			needsText := r.Translation != "" && r.Translation != r.Text
			if needsText && !complete {
				if reuse && previous.Regions[i] == r && !previous.patches[i].flowed {
					l.patches[i] = previous.patches[i]
				} else {
					l.patches[i] = place(src, regions, i, l.patches[:i], obstacles)
				}
			}
			if needsText && l.patches[i].text == nil {
				l.Unplaced = append(l.Unplaced, r)
			}
			// The next label may reclaim space even when a translation vanished.
			if reuse && previous.patches[i].box != l.patches[i].box {
				reuse = false
			}
		}
		start = end
	}
	return l
}

func ink(c color.RGBA) s.Color { return s.RGB(c.R, c.G, c.B) }

// A painter transform disables glyph grid fitting at non-unit scales on
// Windows. Shape directly in display DIPs, keeping the source line breaks
// even when font metrics change at the smaller comparison size.
func previewText(p *ui.Painter, l *ui.TextLayout, scale float32) *ui.TextLayout {
	if scale == 1 {
		return l
	}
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
	font := l.Params.Style
	shape := func(size float32) *ui.TextLayout {
		return p.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(font.Weight), s.LineHeight(font.LineHeight)), 0)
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

func (l *Layout) paint(p *ui.Painter, i int, box ui.Rect) {
	t, r := l.patches[i], l.Regions[i]
	sx, sy := box.W/float32(t.box.Dx()), box.H/float32(t.box.Dy())
	scale := min(sx, sy)
	p.Fill(box, ink(r.Bg), 0)
	p.Clip(box, 0, func() {
		if t.marker != nil {
			marker := previewText(p, t.marker, scale)
			p.Text(marker, box.X+t.markerX*sx, box.Y+t.y*sy, ink(r.Fg))
		}
		text := previewText(p, t.text, scale)
		y := box.Y + t.y*sy + (t.text.Height*sy-text.Height)/2
		p.Text(text, box.X+t.x*sx, y, ink(r.Fg))
	})
}

func (l *Layout) Draw(p *ui.Painter, area ui.Rect, size image.Point) {
	sx, sy := area.W/float32(size.X), area.H/float32(size.Y)
	for i, t := range l.patches {
		if t.text == nil {
			continue
		}
		l.paint(p, i, ui.Rect{
			X: area.X + float32(t.box.Min.X)*sx, Y: area.Y + float32(t.box.Min.Y)*sy,
			W: float32(t.box.Dx()) * sx, H: float32(t.box.Dy()) * sy,
		})
	}
}

// UnplacedAt limits hover hints to the underlined source regions.
func (l *Layout) UnplacedAt(pt image.Point) (Region, bool) {
	for _, r := range l.Unplaced {
		if pt.In(r.Box) {
			return r, true
		}
	}
	return Region{}, false
}

// Composite only the opaque patches so transparent PNGs and untouched
// screenshot pixels survive a round trip without resampling.
func (l *Layout) Render(src image.Image) *image.RGBA {
	dst := image.NewRGBA(image.Rectangle{Max: src.Bounds().Size()})
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	for i, t := range l.patches {
		if t.text == nil {
			continue
		}
		tile := ui.RenderDraw(t.box.Dx(), t.box.Dy(), 1, func(p *ui.Painter, r ui.Rect) { l.paint(p, i, r) })
		draw.Draw(dst, t.box, tile, image.Point{}, draw.Src)
	}
	return dst
}
