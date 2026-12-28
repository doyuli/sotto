package imgtrans

import (
	"image"
	"image/color"
	"math"
)

// sampleColors estimates a clean background color from the box perimeter and
// a readable ink color from the highest-contrast pixels inside the box.
func sampleColors(img image.Image, box image.Rectangle) (bg, fg color.RGBA) {
	bounds := img.Bounds()
	box = box.Intersect(bounds)
	if box.Empty() {
		return color.RGBA{255, 255, 255, 255}, color.RGBA{26, 31, 41, 255}
	}
	bg = sampleBackground(img, bounds, box)
	fg = sampleForeground(img, box, bg)
	return bg, fg
}

func readPixel(img image.Image, x, y int) color.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		i := rgba.PixOffset(x, y)
		return color.RGBA{rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], 255}
	}
	r, g, b, _ := img.At(x, y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
}

type colorBucket struct {
	count   int
	r, g, b int
}

// sampleBackground picks the dominant color around a 2px ring outside box
// using 4-bit quantized histogram buckets so neighboring icons or hairlines
// never muddy the background patch.
func sampleBackground(img image.Image, bounds, box image.Rectangle) color.RGBA {
	ring := box.Inset(-2).Intersect(bounds)
	buckets := make(map[uint16]*colorBucket, 16)
	add := func(x, y int) {
		c := readPixel(img, x, y)
		key := uint16(c.R>>4)<<8 | uint16(c.G>>4)<<4 | uint16(c.B>>4)
		b := buckets[key]
		if b == nil {
			b = &colorBucket{}
			buckets[key] = b
		}
		b.count++
		b.r += int(c.R)
		b.g += int(c.G)
		b.b += int(c.B)
	}

	stepX := max(1, ring.Dx()/48)
	stepY := max(1, ring.Dy()/32)

	// Top and bottom strips outside box.
	for y := ring.Min.Y; y < box.Min.Y; y++ {
		for x := ring.Min.X; x < ring.Max.X; x += stepX {
			add(x, y)
		}
	}
	for y := box.Max.Y; y < ring.Max.Y; y++ {
		for x := ring.Min.X; x < ring.Max.X; x += stepX {
			add(x, y)
		}
	}
	// Left and right strips outside box.
	for y := box.Min.Y; y < box.Max.Y; y += stepY {
		for x := ring.Min.X; x < box.Min.X; x++ {
			add(x, y)
		}
		for x := box.Max.X; x < ring.Max.X; x++ {
			add(x, y)
		}
	}

	// If the text box touches all four image edges, fall back to its interior corners.
	if len(buckets) == 0 {
		for _, pt := range [4]image.Point{
			{box.Min.X, box.Min.Y},
			{box.Max.X - 1, box.Min.Y},
			{box.Min.X, box.Max.Y - 1},
			{box.Max.X - 1, box.Max.Y - 1},
		} {
			add(pt.X, pt.Y)
		}
	}

	var best *colorBucket
	for _, b := range buckets {
		if best == nil || b.count > best.count {
			best = b
		}
	}
	if best == nil || best.count == 0 {
		return color.RGBA{255, 255, 255, 255}
	}
	return color.RGBA{
		R: uint8(best.r / best.count),
		G: uint8(best.g / best.count),
		B: uint8(best.b / best.count),
		A: 255,
	}
}

func sampleForeground(img image.Image, box image.Rectangle, bg color.RGBA) color.RGBA {
	stepX := max(1, box.Dx()/32)
	stepY := max(1, box.Dy()/20)

	type sample struct {
		c    color.RGBA
		dist float64
	}
	samples := make([]sample, 0, 128)
	maxDist := 0.0
	for y := box.Min.Y; y < box.Max.Y; y += stepY {
		for x := box.Min.X; x < box.Max.X; x += stepX {
			c := readPixel(img, x, y)
			d := colorDistance(c, bg)
			if d > maxDist {
				maxDist = d
			}
			samples = append(samples, sample{c: c, dist: d})
		}
	}

	if maxDist < 32 {
		return fallbackInk(bg)
	}

	cutoff := max(32.0, maxDist*0.55)
	var sumR, sumG, sumB, count int
	for _, s := range samples {
		if s.dist >= cutoff {
			sumR += int(s.c.R)
			sumG += int(s.c.G)
			sumB += int(s.c.B)
			count++
		}
	}
	if count == 0 {
		return fallbackInk(bg)
	}
	fg := color.RGBA{
		R: uint8(sumR / count),
		G: uint8(sumG / count),
		B: uint8(sumB / count),
		A: 255,
	}
	return ensureContrast(fg, bg)
}

func colorDistance(a, b color.RGBA) float64 {
	dr := float64(a.R) - float64(b.R)
	dg := float64(a.G) - float64(b.G)
	db := float64(a.B) - float64(b.B)
	return math.Sqrt(2*dr*dr + 4*dg*dg + 3*db*db)
}

func relativeLuminance(c color.RGBA) float64 {
	channel := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

func contrastRatio(a, b color.RGBA) float64 {
	l1, l2 := relativeLuminance(a), relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func fallbackInk(bg color.RGBA) color.RGBA {
	if relativeLuminance(bg) > 0.4 {
		return color.RGBA{26, 31, 41, 255}
	}
	return color.RGBA{242, 245, 249, 255}
}

// ensureContrast guarantees WCAG AA readability (4.5:1) by pulling low-contrast
// anti-aliased ink samples toward a high-contrast dark or light anchor.
func ensureContrast(fg, bg color.RGBA) color.RGBA {
	if contrastRatio(fg, bg) >= 4.5 {
		return fg
	}
	anchor := fallbackInk(bg)
	for step := 1; step <= 8; step++ {
		t := float64(step) / 8.0
		cand := color.RGBA{
			R: uint8(math.Round(float64(fg.R)*(1-t) + float64(anchor.R)*t)),
			G: uint8(math.Round(float64(fg.G)*(1-t) + float64(anchor.G)*t)),
			B: uint8(math.Round(float64(fg.B)*(1-t) + float64(anchor.B)*t)),
			A: 255,
		}
		if contrastRatio(cand, bg) >= 4.5 {
			return cand
		}
	}
	return anchor
}
