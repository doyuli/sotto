package snip

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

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
}

func (m mark) bounds() image.Rectangle {
	a := m.points[0]
	if m.kind == textTool {
		return image.Rect(a.X, a.Y, a.X+utf8.RuneCountInString(m.text)*m.width, a.Y+m.width*3/2)
	}
	r := image.Rectangle{Min: a, Max: a}
	for _, b := range m.points[1:] {
		r.Min.X = min(r.Min.X, b.X)
		r.Min.Y = min(r.Min.Y, b.Y)
		r.Max.X = max(r.Max.X, b.X)
		r.Max.Y = max(r.Max.Y, b.Y)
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

func (m mark) effect() bool { return m.kind == mosaic || m.kind == blur }

func (m mark) hit(q image.Point, tolerance int) bool {
	if !q.In(m.bounds().Inset(-tolerance)) {
		return false
	}
	if m.kind != line && m.kind != arrow && m.kind != pen {
		return true
	}
	for i := 1; i < len(m.points); i++ {
		v, d := m.points[i].Sub(m.points[i-1]), q.Sub(m.points[i-1])
		t := max(0., min(1., float64(v.X*d.X+v.Y*d.Y)/float64(max(1, v.X*v.X+v.Y*v.Y))))
		if math.Hypot(float64(d.X)-t*float64(v.X), float64(d.Y)-t*float64(v.Y)) <= float64(tolerance+m.width/2) {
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

func (m mark) paint(p *ui.Painter, v projection, filter *ui.Bitmap) {
	r := v.rect(m.bounds())
	x, y := v.point(m.points[0])
	w := float32(m.width) * v.sx
	switch m.kind {
	case mosaic, blur:
		if filter != nil {
			p.ImageRegion(filter, ui.Rect{}, r, ui.ImageOptions{})
		} else {
			p.Fill(r, ui.Hex("#64748b"), 0)
		}
	case rectangle:
		p.Stroke(r, m.ink, 0, w)
	case textTool:
		p.Text(x, y, m.text, w, m.ink)
	case ellipse:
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
			size := min(float64(w*5), math.Hypot(float64(z-y), float64(u-x))*.6)
			for _, angle := range []float64{theta - .53, theta + .53} {
				path.MoveTo(u, z).LineTo(u-float32(size*math.Cos(angle)), z-float32(size*math.Sin(angle)))
			}
		}
		p.StrokePath(&path, w, m.ink)
	}
}

// Average each tile before magnifying it. Mosaic keeps hard edges, blur
// uses smaller tiles with interpolated edges and a second smoothing pass.
func (m mark) filter(ctx context.Context, src image.Image) *ui.Bitmap {
	r := m.bounds().Intersect(src.Bounds())
	if r.Empty() {
		return nil
	}
	step := max(6, m.width*5)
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
			var red, green, blue, n uint64
			for j := range height {
				for i := x * step; i < min(r.Dx(), (x+1)*step); i++ {
					a, b, c, _ := strip.RGBAAt(i, j).RGBA()
					red += uint64(a)
					green += uint64(b)
					blue += uint64(c)
					n++
				}
			}
			img.SetRGBA(x, y, color.RGBA{uint8(red / n >> 8), uint8(green / n >> 8), uint8(blue / n >> 8), 255})
		}
	}
	if m.kind == mosaic {
		return ui.NewBitmap(img).Pixelated()
	}
	soft := image.NewRGBA(img.Rect)
	for y := 0; y < img.Rect.Dy(); y++ {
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

// Render only the annotation layer. The underlying pixels are never
// resampled, and neither handles nor editor chrome can enter the output.
func renderMarks(ctx context.Context, crop *image.RGBA, src image.Image, box image.Rectangle, marks []mark) (image.Image, error) {
	filters := make([]*ui.Bitmap, len(marks))
	for i, m := range marks {
		if m.effect() {
			filters[i] = m.filter(ctx, src)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	v := projection{-float32(box.Min.X), -float32(box.Min.Y), 1, 1}
	overlay := ui.Render(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
			for i, m := range marks {
				m.paint(p, v, filters[i])
			}
		})
	}, box.Dx(), box.Dy(), 1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	draw.Draw(crop, crop.Rect, overlay, image.Point{}, draw.Over)
	return crop, nil
}
