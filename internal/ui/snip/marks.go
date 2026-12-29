package snip

import (
	"cmp"
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const arrowHeadLength = 5 // multiple of the stroke width

type tool int

const (
	selectTool tool = iota
	rectangle
	ellipse
	line
	arrow
	pen
	textTool
	mosaic
)

// Marks and their history use snapshot pixels, so a one-pixel nudge survives
// both fractional display scaling and a subsequent change of crop.
type mark struct {
	kind       tool
	points     []image.Point
	ink        s.Color
	width      int
	mosaicStep int
	text       string
	layout     *textLayout
}

func (m mark) bounds() image.Rectangle {
	a := m.points[0]
	if m.kind == textTool {
		return image.Rectangle{Min: a, Max: a.Add(m.layout.size)}
	}
	r := image.Rectangle{Min: a, Max: a}
	for _, b := range m.points[1:] {
		r.Min.X = min(r.Min.X, b.X)
		r.Min.Y = min(r.Min.Y, b.Y)
		r.Max.X = max(r.Max.X, b.X)
		r.Max.Y = max(r.Max.Y, b.Y)
	}
	if m.kind == mosaic {
		r = r.Inset(-(m.width + 1) / 2)
	}
	return r
}

// A tap leaves a mosaic stamp, while lines and boxes need a nonzero span.
func (m mark) drawable() bool {
	switch m.kind {
	case rectangle, ellipse:
		return !m.bounds().Empty()
	case line, arrow:
		return m.points[0] != m.points[1]
	case pen:
		return len(m.points) > 1
	default:
		return true
	}
}

func (m mark) moved(d image.Point) mark {
	if d == (image.Point{}) {
		return m
	}
	pts := make([]image.Point, len(m.points))
	for i, p := range m.points {
		pts[i] = p.Add(d)
	}
	m.points = pts
	return m
}

func (t tool) freehand() bool { return t == pen || t == mosaic }

func (m mark) hit(q image.Point, tolerance int) bool {
	if !q.In(m.bounds().Inset(-tolerance)) {
		return false
	}
	if m.kind != line && m.kind != arrow && !m.kind.freehand() {
		return true
	}
	reach := float64(tolerance) + float64(m.width)/2
	if len(m.points) == 1 {
		d := q.Sub(m.points[0])
		return math.Hypot(float64(d.X), float64(d.Y)) <= reach
	}
	for i := 1; i < len(m.points); i++ {
		v, d := m.points[i].Sub(m.points[i-1]), q.Sub(m.points[i-1])
		t := max(0., min(1., float64(v.X*d.X+v.Y*d.Y)/float64(max(1, v.X*v.X+v.Y*v.Y))))
		if math.Hypot(float64(d.X)-t*float64(v.X), float64(d.Y)-t*float64(v.Y)) <= reach {
			return true
		}
	}
	return false
}

type projection struct{ x, y, sx, sy float32 }

func (v projection) point(q image.Point) (float32, float32) {
	return v.x + float32(q.X)*v.sx, v.y + float32(q.Y)*v.sy
}

func (v projection) rect(b image.Rectangle) ui.Rect {
	x, y := v.point(b.Min)
	return ui.Rect{X: x, Y: y, W: float32(b.Dx()) * v.sx, H: float32(b.Dy()) * v.sy}
}

type effectKey struct {
	box  image.Rectangle
	step int
}

// Use the same clipped area for sampling and placement in preview and export.
func (m mark) mosaicKey(box image.Rectangle) effectKey {
	return effectKey{box, cmp.Or(m.mosaicStep, mosaicStepDIP)}
}

// Nil entries reserve a preview slot while its worker is running. Export
// uses a fresh cache so it never shares renderer-owned bitmaps with the UI.
func planEffects(marks []mark, box image.Rectangle, cached map[effectKey]*ui.Bitmap, active effectKey) (map[effectKey]*ui.Bitmap, []effectKey) {
	var next map[effectKey]*ui.Bitmap
	var pending []effectKey
	add := func(key effectKey) {
		if _, seen := next[key]; seen || key.box.Empty() {
			return
		}
		if next == nil {
			next = make(map[effectKey]*ui.Bitmap)
		}
		next[key] = cached[key]
		if next[key] == nil {
			pending = append(pending, key)
		}
	}
	add(active)
	for _, m := range marks {
		if m.kind == mosaic && m.bounds().Overlaps(box) {
			add(m.mosaicKey(box))
		}
	}
	return next, pending
}

func renderEffects(ctx context.Context, src image.Image, pending []effectKey) (map[effectKey]*ui.Bitmap, error) {
	result := make(map[effectKey]*ui.Bitmap, len(pending))
	for _, key := range pending {
		result[key] = key.filter(ctx, src)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (m mark) paint(p *ui.Painter, v projection, box image.Rectangle, filters map[effectKey]*ui.Bitmap) {
	if m.kind == mosaic {
		if !m.bounds().Overlaps(box) {
			return
		}
		key := m.mosaicKey(box)
		filter := filters[key]
		r := v.rect(box)
		if filter != nil {
			columns, rows := key.grid()
			r.W, r.H = float32(columns*key.step)*v.sx, float32(rows*key.step)*v.sy
		}
		m.clipBrush(p, v, func() {
			if filter != nil {
				p.ImageRegion(filter, ui.Rect{}, r, ui.ImageOptions{})
			} else {
				p.Fill(r, s.Hex("#64748b"), 0)
			}
		})
		return
	}
	x, y := v.point(m.points[0])
	w := float32(m.width) * v.sx
	switch m.kind {
	case rectangle:
		p.Border(v.rect(m.bounds()), m.ink, w, 0)
	case textTool:
		m.paintText(p, x, y, v)
	case ellipse:
		r := v.rect(m.bounds())
		var path ui.Path
		a, b := r.W/2, r.H/2
		cx, cy := r.X+a, r.Y+b
		const k = 0.55228475
		path.MoveTo(cx+a, cy).CubeTo(cx+a, cy+k*b, cx+k*a, cy+b, cx, cy+b).
			CubeTo(cx-k*a, cy+b, cx-a, cy+k*b, cx-a, cy).
			CubeTo(cx-a, cy-k*b, cx-k*a, cy-b, cx, cy-b).
			CubeTo(cx+k*a, cy-b, cx+a, cy-k*b, cx+a, cy).Close()
		p.StrokePath(&path, w, m.ink)
	default:
		var path ui.Path
		path.MoveTo(x, y)
		for _, pt := range m.points[1:] {
			u, z := v.point(pt)
			path.LineTo(u, z)
		}
		if m.kind == arrow {
			u, z := v.point(m.points[1])
			theta := math.Atan2(float64(z-y), float64(u-x))
			size := min(float64(w*arrowHeadLength), math.Hypot(float64(z-y), float64(u-x))*.6)
			for _, angle := range []float64{theta - .53, theta + .53} {
				path.MoveTo(u, z).LineTo(u-float32(size*math.Cos(angle)), z-float32(size*math.Sin(angle)))
			}
		}
		p.StrokePath(&path, w, m.ink)
	}
}

func (m effectKey) grid() (columns, rows int) {
	return (m.box.Dx() + m.step - 1) / m.step, (m.box.Dy() + m.step - 1) / m.step
}

// Shift edge samples inward so a partial tile never magnifies a lone pixel.
func (m effectKey) filter(ctx context.Context, src image.Image) *ui.Bitmap {
	r := m.box.Intersect(src.Bounds())
	if r.Empty() {
		return nil
	}
	step := m.step
	width, height := min(step, r.Dx()), min(step, r.Dy())
	columns, rows := m.grid()
	img := image.NewRGBA(image.Rect(0, 0, columns*2, rows*2))
	// Convert one strip at a time to avoid allocating an interface per pixel.
	strip := image.NewRGBA(image.Rect(0, 0, r.Dx(), height))
	for y := range rows {
		if ctx.Err() != nil {
			return nil
		}
		top := min(y*step, r.Dy()-height)
		draw.Draw(strip, strip.Rect, src, image.Pt(r.Min.X, r.Min.Y+top), draw.Src)
		// Restart each row so a wider crop doesn't shift the texture below it.
		texture := rand.New(rand.NewPCG(0, uint64(y)))
		for x := range columns {
			left := min(x*step, r.Dx()-width)
			base, mean, contrast := mosaicSample(strip, left, width)
			// Give each sample four shades without resolving finer source detail.
			// Bias text away from its background; flat colors have zero contrast.
			bias := contrast * (128 - mean) / 640
			for dy := range 2 {
				for dx := range 2 {
					// Cap grain on high-contrast edges so text does not sparkle.
					grain := min(12., .11*contrast) * (2*texture.Float64() - 1)
					tone := int(bias + grain)
					channel := func(value uint8) uint8 { return uint8(max(0, min(255, int(value)+tone))) }
					img.SetRGBA(x*2+dx, y*2+dy, color.RGBA{channel(base.R), channel(base.G), channel(base.B), 255})
				}
			}
		}
	}
	return ui.NewBitmap(img).Pixelated()
}

func mosaicSample(strip *image.RGBA, left, width int) (base color.RGBA, mean, contrast float64) {
	var red, green, blue, sum, squares int
	for line := range strip.Rect.Dy() {
		start := line*strip.Stride + left*4
		row := strip.Pix[start : start+width*4]
		for offset := 0; offset < len(row); offset += 4 {
			rv, gv, bv := int(row[offset]), int(row[offset+1]), int(row[offset+2])
			red += rv
			green += gv
			blue += bv
			luma := (rv + 2*gv + bv) / 4
			sum += luma
			squares += luma * luma
		}
	}
	count := width * strip.Rect.Dy()
	base = color.RGBA{uint8(red / count), uint8(green / count), uint8(blue / count), 255}
	mean = float64(sum) / float64(count)
	contrast = math.Sqrt(max(0, float64(squares)/float64(count)-mean*mean))
	return base, mean, contrast
}

// Text can extend beyond its advance. Keep the full surface for glyph
// overhangs, but limit shape-only exports to the painted pixels.
func (m mark) paintBounds(box image.Rectangle) image.Rectangle {
	if m.kind == textTool {
		return box
	}
	if m.kind == mosaic {
		return m.bounds().Intersect(box)
	}
	padding := m.width + 1
	if m.kind == arrow {
		padding += m.width * arrowHeadLength
	}
	return m.bounds().Inset(-padding).Intersect(box)
}

// Bound scratch images even for full-screen text or widely separated marks.
// Tiles use the original projection and mosaic grid, including at their seams.
func renderMarks(ctx context.Context, crop *image.RGBA, src image.Image, box image.Rectangle, marks []mark) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, pending := planEffects(marks, box, nil, effectKey{})
	filters, err := renderEffects(ctx, src, pending)
	if err != nil {
		return nil, err
	}
	var layer image.Rectangle
	bounds := make([]image.Rectangle, len(marks))
	for i, m := range marks {
		bounds[i] = m.paintBounds(box)
		layer = layer.Union(bounds[i])
	}
	if layer.Empty() {
		return crop, nil
	}
	// The tight RGBA crop can back one bitmap directly. Each non-overlapping
	// region is read before the worker writes its final pixels.
	background := ui.NewBitmap(crop)
	const tileSize = 1024
	for y := layer.Min.Y; y < layer.Max.Y; y += tileSize {
		for x := layer.Min.X; x < layer.Max.X; x += tileSize {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			cell := image.Rect(x, y, x+tileSize, y+tileSize)
			var tile image.Rectangle
			for _, area := range bounds {
				tile = tile.Union(area.Intersect(cell))
			}
			if tile.Empty() {
				continue
			}
			dst := crop.SubImage(tile.Sub(box.Min)).(*image.RGBA)
			v := projection{-float32(tile.Min.X), -float32(tile.Min.Y), 1, 1}
			paint := func(p *ui.Painter) {
				for i, m := range marks {
					if bounds[i].Overlaps(tile) {
						m.paint(p, v, box, filters)
					}
				}
			}
			compositeTile(dst, background, paint)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return crop, nil
}

// RenderDraw has an opaque background. Supply the exact source pixels at
// 1:1 for screenshots, so uncovered pixels never pick up the theme color.
func compositeTile(dst *image.RGBA, background *ui.Bitmap, paint func(*ui.Painter)) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	if dst.Opaque() {
		out := ui.RenderDraw(w, h, 1, func(p *ui.Painter, r ui.Rect) {
			src := ui.Rect{X: float32(dst.Rect.Min.X), Y: float32(dst.Rect.Min.Y), W: r.W, H: r.H}
			p.ImageRegion(background, src, r)
			paint(p)
		})
		draw.Draw(dst, dst.Rect, out, image.Point{}, draw.Src)
		return
	}
	// For a translucent source recover the premultiplied layer. Black
	// gives the ink, white adds just the uncovered fraction of each pixel.
	render := func(bg s.Color) *image.RGBA {
		return ui.RenderDraw(w, h, 1, func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, bg, 0)
			paint(p)
		})
	}
	ink, white := render(s.Hex("#000000")), render(s.Hex("#ffffff"))
	for i := 0; i < len(ink.Pix); i += 4 {
		ink.Pix[i+3] = 255 - (white.Pix[i] - ink.Pix[i])
	}
	draw.Draw(dst, dst.Rect, ink, image.Point{}, draw.Over)
}
