package imgtrans

import (
	"image"
	"image/color"
	"math"
)

// sampleColors estimates a clean background color from the box perimeter and
// a readable ink color from the original text fragments in image coordinates.
func sampleColors(img image.Image, box image.Rectangle, fragments ...image.Rectangle) (bg, fg color.RGBA) {
	bounds := img.Bounds()
	box = box.Intersect(bounds)
	if box.Empty() {
		return color.RGBA{255, 255, 255, 255}, color.RGBA{26, 31, 41, 255}
	}
	bg = sampleBackground(img, bounds, box)
	if len(fragments) == 0 {
		fragments = []image.Rectangle{box}
	}
	fg = sampleForeground(img, fragments, bg)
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

const backgroundTolerance = 28 * 28

// Layout probes crop-local strips as well as large gaps between rows.
// Walk screenshot pixels directly, respecting the stride of subimages.
func cleanBackground(src image.Image, area image.Rectangle, bg color.RGBA) bool {
	if area.Empty() {
		return true
	}
	area = area.Add(src.Bounds().Min)
	rgba, _ := src.(*image.RGBA)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		if rgba != nil {
			i := rgba.PixOffset(area.Min.X, y)
			row := rgba.Pix[i : i+4*area.Dx()]
			for len(row) >= 4 {
				if distanceSquared(color.RGBA{row[0], row[1], row[2], 255}, bg) > backgroundTolerance {
					return false
				}
				row = row[4:]
			}
			continue
		}
		for x := area.Min.X; x < area.Max.X; x++ {
			if distanceSquared(readPixel(src, x, y), bg) > backgroundTolerance {
				return false
			}
		}
	}
	return true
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
	buckets := make(map[uint16]*colorBucket)
	var best *colorBucket
	add := func(x, y int) {
		c := readPixel(img, x, y)
		key := uint16(c.R>>4)<<8 | uint16(c.G>>4)<<4 | uint16(c.B>>4)
		b := buckets[key]
		if b == nil {
			b = &colorBucket{}
			buckets[key] = b
		}
		b.count++
		// Break ties by sampling order so identical crops pick the same color.
		if best == nil || b.count > best.count {
			best = b
		}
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

	return color.RGBA{
		R: uint8(best.r / best.count),
		G: uint8(best.g / best.count),
		B: uint8(best.b / best.count),
		A: 255,
	}
}

func sampleForeground(img image.Image, fragments []image.Rectangle, bg color.RGBA) color.RGBA {
	// Stagger the grid so repeated glyphs don't always contribute the same
	// subpixel edge. Limit work even for full-screen paragraph boxes.
	const columns, rows = 128, 32
	// Bin zero contains near-background noise. The channel weights in
	// distanceSquared sum to 9, so the histogram covers black through white.
	const binWidth = 32 * 32
	var counts [9*255*255/binWidth + 1]uint16
	type sample struct {
		c   color.RGBA
		bin int32
	}
	samples := make([]sample, 0, columns*rows)
	// Share the 32 scanlines across the paragraph. Sample inside each
	// selected fragment so evenly spaced lines cannot alias with padding.
	nBoxes := min(rows, len(fragments))
	offset := 0
	for i := range nBoxes {
		box := fragments[i*len(fragments)/nBoxes]
		budget := (i+1)*rows/nBoxes - i*rows/nBoxes
		stepY := (box.Dy() + budget - 1) / budget
		stepX := (box.Dx() + columns - 1) / columns
		for y := box.Min.Y + stepY/2; y < box.Max.Y; y += stepY {
			for x := box.Min.X + offset%stepX; x < box.Max.X; x += stepX {
				c := readPixel(img, x, y)
				bin := distanceSquared(c, bg) / binWidth
				if bin > 0 {
					counts[bin]++
					samples = append(samples, sample{c, bin})
				}
			}
			offset++
		}
	}
	if len(samples) == 0 {
		return fallbackInk(bg)
	}

	// The strongest 5% of non-background pixels usually cover the stroke
	// cores. Take their median so a stray high-contrast pixel cannot tint
	// the row, even when the original ink is colored.
	cutoff, n := len(counts), 0
	target := min(len(samples), max(3, len(samples)/20))
	for n < target {
		cutoff--
		n += int(counts[cutoff])
	}
	var red, green, blue [256]uint16
	for _, s := range samples {
		if int(s.bin) >= cutoff {
			red[s.c.R]++
			green[s.c.G]++
			blue[s.c.B]++
		}
	}
	median := func(hist *[256]uint16) uint8 {
		rank := n / 2
		for c, count := range hist {
			rank -= int(count)
			if rank < 0 {
				return uint8(c)
			}
		}
		return 0
	}
	return ensureContrast(color.RGBA{median(&red), median(&green), median(&blue), 255}, bg)
}

func distanceSquared(a, b color.RGBA) int32 {
	dr, dg, db := int32(a.R)-int32(b.R), int32(a.G)-int32(b.G), int32(a.B)-int32(b.B)
	return 2*dr*dr + 4*dg*dg + 3*db*db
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
	dark, light := color.RGBA{26, 31, 41, 255}, color.RGBA{242, 245, 249, 255}
	if contrastRatio(dark, bg) >= 4.5 {
		return dark
	}
	if contrastRatio(light, bg) >= 4.5 {
		return light
	}
	// On midtones, one of pure black or white always reaches 4.5:1.
	black := color.RGBA{A: 255}
	if contrastRatio(black, bg) >= 4.5 {
		return black
	}
	return color.RGBA{255, 255, 255, 255}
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
