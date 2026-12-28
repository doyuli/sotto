package imgtrans

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

type placedRegion struct {
	patch  image.Rectangle
	clip   image.Rectangle
	layout *ui.TextLayout
	textX  float32
	textY  float32
	bg     ui.Color
	fg     ui.Color
}

// Render draws every region's translated text back onto a copy of src at 1:1
// physical pixel resolution. Regions with empty translations keep src intact.
func Render(src image.Image, regions []Region) *image.RGBA {
	if src == nil {
		return nil
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
	if w <= 0 || h <= 0 || len(regions) == 0 {
		return dst
	}

	canvas := image.Rect(0, 0, w, h)
	placed := planRender(dst, canvas, regions)
	if len(placed) == 0 {
		return dst
	}

	overlay := ui.Render(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
			// Erase all original text regions first so neighboring text glyphs
			// are never partially covered by a subsequent background patch.
			for _, item := range placed {
				r := rectToUI(item.patch)
				p.Fill(r, item.bg, 2)
			}
			for _, item := range placed {
				p.Clip(rectToUI(item.clip), 0, func() {
					p.TextLayout(item.layout, item.textX, item.textY, item.fg)
				})
			}
		})
	}, w, h, 1)
	draw.Draw(dst, dst.Bounds(), overlay, image.Point{}, draw.Over)
	return dst
}

func planRender(img *image.RGBA, canvas image.Rectangle, regions []Region) []placedRegion {
	placed := make([]placedRegion, 0, len(regions))
	for i, r := range regions {
		text := strings.TrimSpace(r.Translation)
		if text == "" {
			continue
		}
		box := r.Box.Intersect(canvas)
		if box.Dx() < 2 || box.Dy() < 2 {
			continue
		}
		lineH := r.LineHeight
		if lineH <= 0 {
			lineH = float64(box.Dy()) / float64(max(1, r.LineCount))
		}
		pad := max(1, min(3, int(math.Round(lineH*0.12))))
		patch := box.Inset(-pad).Intersect(canvas)
		patch = avoidNeighborOverlap(patch, box, i, regions)

		drawBox := expandRightIfClear(img, canvas, patch, i, regions, r.Bg)
		weight := 400
		if r.IsHeading {
			weight = 600
		}
		layout, usedW, usedH := fitTextLayout(text, drawBox, lineH, r.LineCount, weight)

		// Only erase the extra right margin actually needed by the shaped text.
		neededRight := min(drawBox.Max.X, box.Min.X+int(math.Ceil(float64(usedW)))+pad)
		if neededRight > patch.Max.X {
			patch.Max.X = neededRight
		}
		clip := patch

		textX := float32(box.Min.X)
		textY := float32(box.Min.Y) + (float32(box.Dy())-usedH)/2
		if r.LineCount > 1 && usedH > float32(box.Dy()) {
			textY = float32(box.Min.Y)
		}
		if textY < float32(clip.Min.Y) {
			textY = float32(clip.Min.Y)
		}

		placed = append(placed, placedRegion{
			patch:  patch,
			clip:   clip,
			layout: layout,
			textX:  textX,
			textY:  textY,
			bg:     ui.RGB(r.Bg.R, r.Bg.G, r.Bg.B),
			fg:     ui.RGB(r.Fg.R, r.Fg.G, r.Fg.B),
		})
	}
	return placed
}

// avoidNeighborOverlap trims patch padding so it does not encroach on adjacent
// text regions.
func avoidNeighborOverlap(patch, orig image.Rectangle, self int, regions []Region) image.Rectangle {
	for i, other := range regions {
		if i == self || other.Box.Empty() {
			continue
		}
		ob := other.Box
		if patch.Min.Y < ob.Max.Y && patch.Max.Y > ob.Min.Y {
			if ob.Min.X >= orig.Max.X && patch.Max.X > ob.Min.X-1 {
				patch.Max.X = max(orig.Max.X, ob.Min.X-1)
			}
			if ob.Max.X <= orig.Min.X && patch.Min.X < ob.Max.X+1 {
				patch.Min.X = min(orig.Min.X, ob.Max.X+1)
			}
		}
		if patch.Min.X < ob.Max.X && patch.Max.X > ob.Min.X {
			if ob.Min.Y >= orig.Max.Y && patch.Max.Y > ob.Min.Y-1 {
				patch.Max.Y = max(orig.Max.Y, ob.Min.Y-1)
			}
			if ob.Max.Y <= orig.Min.Y && patch.Min.Y < ob.Max.Y+1 {
				patch.Min.Y = min(orig.Min.Y, ob.Max.Y+1)
			}
		}
	}
	return patch
}

// expandRightIfClear lets a slightly longer single-line translation borrow
// clean same-colored background to its right without covering icons, borders,
// or neighboring columns.
func expandRightIfClear(img *image.RGBA, canvas, patch image.Rectangle, self int, regions []Region, bg color.RGBA) image.Rectangle {
	maxRight := min(canvas.Max.X-2, patch.Max.X+max(24, patch.Dx()/2))
	for i, other := range regions {
		if i == self || other.Box.Empty() {
			continue
		}
		ob := other.Box
		if patch.Min.Y < ob.Max.Y && patch.Max.Y > ob.Min.Y && ob.Min.X >= patch.Max.X {
			maxRight = min(maxRight, ob.Min.X-4)
		}
	}
	if maxRight <= patch.Max.X {
		return patch
	}

	stepY := max(1, patch.Dy()/6)
	clearRight := patch.Max.X
	for x := patch.Max.X; x < maxRight; x += 2 {
		uniform := true
		for y := patch.Min.Y; y < patch.Max.Y; y += stepY {
			if colorDistance(readPixel(img, x, y), bg) > 26 {
				uniform = false
				break
			}
		}
		if !uniform {
			break
		}
		clearRight = x
	}
	out := patch
	if clearRight > out.Max.X {
		out.Max.X = clearRight
	}
	return out
}

func fitTextLayout(text string, box image.Rectangle, lineHeight float64, lineCount, weight int) (*ui.TextLayout, float32, float32) {
	maxW := float32(max(4, box.Dx()))
	maxH := float32(max(4, box.Dy()))
	baseSize := float32(max(10.0, min(64.0, lineHeight*0.76)))

	if lineCount <= 1 {
		// Try single-line first so short labels and table cells stay crisp.
		layout := ui.ShapeText(text, ui.Font{Size: baseSize, Weight: weight}, 0)
		w, h := layout.Size()
		if w <= maxW && h <= maxH*1.15 {
			return layout, w, h
		}
		// Proportionally shrink single-line text down to a readable floor.
		minSingle := max(float32(9.0), baseSize*0.62)
		if w > 0 {
			scaled := baseSize * (maxW / w)
			if scaled >= minSingle {
				layout = ui.ShapeText(text, ui.Font{Size: scaled, Weight: weight}, 0)
				w, h = layout.Size()
				if w <= maxW*1.02 {
					return layout, w, h
				}
			}
		}
		// If the box is tall enough for two lines, allow wrapping; otherwise
		// fit on one line at the floor size.
		if maxH >= minSingle*2.2 {
			return fitWrapped(text, maxW, maxH, min(baseSize, maxH*0.48), 9, weight)
		}
		layout = ui.ShapeText(text, ui.Font{Size: minSingle, Weight: weight}, maxW)
		w, h = layout.Size()
		return layout, w, h
	}

	return fitWrapped(text, maxW, maxH, baseSize, 9, weight)
}

func fitWrapped(text string, maxW, maxH, startSize, minSize float32, weight int) (*ui.TextLayout, float32, float32) {
	best := ui.ShapeText(text, ui.Font{Size: startSize, Weight: weight}, maxW)
	w, h := best.Size()
	if h <= maxH*1.08 {
		return best, w, h
	}
	lo, hi := minSize, startSize
	best = ui.ShapeText(text, ui.Font{Size: lo, Weight: weight}, maxW)
	w, h = best.Size()
	for range 6 {
		mid := (lo + hi) / 2
		cand := ui.ShapeText(text, ui.Font{Size: mid, Weight: weight}, maxW)
		cw, ch := cand.Size()
		if ch <= maxH*1.05 {
			lo = mid
			best, w, h = cand, cw, ch
		} else {
			hi = mid
		}
	}
	return best, w, h
}

func rectToUI(r image.Rectangle) ui.Rect {
	return ui.Rect{
		X: float32(r.Min.X),
		Y: float32(r.Min.Y),
		W: float32(r.Dx()),
		H: float32(r.Dy()),
	}
}
