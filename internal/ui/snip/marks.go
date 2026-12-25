package snip

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"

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
	blur
)

// Marks and their history use snapshot pixels, so a one-pixel nudge survives
// both fractional display scaling and a subsequent change of crop.
type mark struct {
	kind   tool
	points []image.Point
	ink    ui.Color
	width  int
	text   string
	layout *textLayout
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
	if m.kind.effect() {
		r = r.Inset(-(m.width + 1) / 2)
	}
	return r
}

func (m mark) moved(d image.Point) mark {
	pts := make([]image.Point, len(m.points))
	for i, p := range m.points {
		pts[i] = p.Add(d)
	}
	m.points = pts
	return m
}

func (t tool) effect() bool   { return t == mosaic || t == blur }
func (t tool) freehand() bool { return t == pen || t.effect() }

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
	box   image.Rectangle
	kind  tool
	width int
}

// Use the same clipped area for sampling and placement in preview and export.
func (m mark) key(box image.Rectangle) effectKey {
	return effectKey{box, m.kind, m.width}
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
		if m.kind.effect() && m.bounds().Overlaps(box) {
			add(m.key(box))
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
	if m.kind.effect() {
		if !m.bounds().Overlaps(box) {
			return
		}
		filter := filters[m.key(box)]
		r := v.rect(box)
		m.clipBrush(p, v, func() {
			if filter != nil {
				p.ImageRegion(filter, ui.Rect{}, r, ui.ImageOptions{})
			} else {
				p.Fill(r, ui.Hex("#64748b"), 0)
			}
		})
		return
	}
	x, y := v.point(m.points[0])
	w := float32(m.width) * v.sx
	switch m.kind {
	case rectangle:
		p.Stroke(v.rect(m.bounds()), m.ink, 0, w)
	case textTool:
		m.layout.paint(p, x, y, v, m.ink)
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

// Average each tile before magnifying it. Mosaic keeps hard edges, blur
// uses smaller tiles with interpolated edges and a second smoothing pass.
func (m effectKey) filter(ctx context.Context, src image.Image) *ui.Bitmap {
	r := m.box.Intersect(src.Bounds())
	if r.Empty() {
		return nil
	}
	step := max(6, m.width/3)
	if m.kind == blur {
		step = max(4, step/2)
	}
	img := image.NewRGBA(image.Rect(0, 0, (r.Dx()+step-1)/step, (r.Dy()+step-1)/step))
	// Convert one strip at a time to avoid allocating an interface per pixel.
	strip := image.NewRGBA(image.Rect(0, 0, r.Dx(), step))
	for y := 0; y < img.Rect.Dy(); y++ {
		if ctx.Err() != nil {
			return nil
		}
		height := min(step, r.Dy()-y*step)
		draw.Draw(strip, image.Rect(0, 0, r.Dx(), height), src, image.Pt(r.Min.X, r.Min.Y+y*step), draw.Src)
		for x := 0; x < img.Rect.Dx(); x++ {
			var red, green, blue int
			width := min(step, r.Dx()-x*step)
			for j := range height {
				start := j*strip.Stride + x*step*4
				row := strip.Pix[start : start+width*4]
				for i := 0; i < len(row); i += 4 {
					red += int(row[i])
					green += int(row[i+1])
					blue += int(row[i+2])
				}
			}
			n := width * height
			img.SetRGBA(x, y, color.RGBA{uint8(red / n), uint8(green / n), uint8(blue / n), 255})
		}
	}
	if m.kind == mosaic {
		return ui.NewBitmap(img).Pixelated()
	}
	soft := image.NewRGBA(img.Rect)
	for y := 0; y < img.Rect.Dy(); y++ {
		if ctx.Err() != nil {
			return nil
		}
		for x := 0; x < img.Rect.Dx(); x++ {
			var a, b, c, n int
			area := image.Rect(x-1, y-1, x+2, y+2).Intersect(img.Rect)
			for j := area.Min.Y; j < area.Max.Y; j++ {
				for i := area.Min.X; i < area.Max.X; i++ {
					v := img.RGBAAt(i, j)
					a += int(v.R)
					b += int(v.G)
					c += int(v.B)
					n++
				}
			}
			soft.SetRGBA(x, y, color.RGBA{uint8(a / n), uint8(b / n), uint8(c / n), 255})
		}
	}
	return ui.NewBitmap(soft)
}

// Text can extend beyond its advance. Keep the full surface for glyph
// overhangs, but limit shape-only exports to the painted pixels.
func (m mark) paintBounds(box image.Rectangle) image.Rectangle {
	if m.kind == textTool {
		return box
	}
	if m.kind.effect() {
		return m.bounds().Intersect(box)
	}
	padding := m.width + 1
	if m.kind == arrow {
		padding += m.width * arrowHeadLength
	}
	return m.bounds().Inset(-padding).Intersect(box)
}

// Render only the annotation layer. The underlying pixels are never
// resampled, and neither handles nor editor chrome can enter the output.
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
	for _, m := range marks {
		layer = layer.Union(m.paintBounds(box))
	}
	if layer.Empty() {
		return crop, nil
	}
	v := projection{-float32(layer.Min.X), -float32(layer.Min.Y), 1, 1}
	overlay := ui.Render(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
			for _, m := range marks {
				m.paint(p, v, box, filters)
			}
		})
	}, layer.Dx(), layer.Dy(), 1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	draw.Draw(crop, layer.Sub(box.Min), overlay, image.Point{}, draw.Over)
	return crop, nil
}
