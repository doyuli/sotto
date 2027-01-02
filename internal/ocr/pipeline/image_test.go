package pipeline

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
)

// The wrapper forces sampling through the image.Image interface.
type genericImage struct{ image.Image }

func smallConfig() Config { c := DefaultConfig(); c.DetectorSide = 32; return c }

func TestScreenshotDetectionSizes(t *testing.T) {
	balanced := DefaultConfig()
	legacy := balanced
	legacy.DetectorSide, legacy.MaxDetectorPixels = 736, 4<<20
	bounded := balanced
	bounded.DetectorSide, bounded.DetectorLongSide, bounded.DetectorRoundUp = 64, 960, true
	for _, tc := range []struct {
		w, h                      int
		balanced, legacy, bounded [2]int
	}{
		{658, 137, [2]int{2144, 448}, [2]int{3520, 736}, [2]int{672, 160}},
		{800, 180, [2]int{1984, 448}, [2]int{3264, 736}, [2]int{800, 192}},
		{1920, 1080, [2]int{1344, 768}, [2]int{1920, 1088}, [2]int{960, 544}},
		{2048, 2048, [2]int{1024, 1024}, [2]int{2048, 2048}, [2]int{960, 960}},
		{225, 46, [2]int{2176, 448}, [2]int{3584, 736}, [2]int{320, 64}},
	} {
		for _, profile := range []struct {
			name string
			c    Config
			want [2]int
		}{
			{"balanced", balanced, tc.balanced}, {"legacy", legacy, tc.legacy}, {"bounded", bounded, tc.bounded},
		} {
			t.Run(fmt.Sprintf("%s/%dx%d", profile.name, tc.w, tc.h), func(t *testing.T) {
				w, h, err := detectorSize(tc.w, tc.h, profile.c)
				if err != nil || [2]int{w, h} != profile.want {
					t.Fatalf("got %dx%d %v want %v", w, h, err, profile.want)
				}
			})
		}
	}
}

func TestDetectorStripKeepsPaddingAndAvoidsEnlargement(t *testing.T) {
	// The 976x77 feedback crop was unnecessarily enlarged to 1792x448.
	for _, tc := range []struct {
		label         string
		width, height int
		keepScale     bool
		want          detectorTransform
	}{
		{"wide", 976, 77, true, detectorTransform{960, 256, 976, 77, 83, 243}},
		{"wide without optimization", 976, 77, false, detectorTransform{1792, 448, 976, 77, 83, 243}},
		{"short strip", 976, 47, true, detectorTransform{1792, 448, 976, 47, 98, 243}},
		{"regular crop", 800, 180, true, detectorTransform{1984, 448, 800, 180, 0, 180}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			c := DefaultConfig()
			c.KeepStripScale = tc.keepScale
			if got, err := detectorGeometry(tc.width, tc.height, c); err != nil || got != tc.want {
				t.Fatalf("geometry = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestDetectorAreaUsesFractionalSourceCoverage(t *testing.T) {
	// A 3:2 reduction crosses source-pixel boundaries. Both shared edges must contribute.
	img := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	for row := range 3 {
		for col := range 3 {
			img.SetNRGBA(col, row, color.NRGBA{R: uint8(45 * (row + col)), G: uint8(90 * row), B: uint8(90 * col), A: 255})
		}
	}
	src, _ := source(img, DefaultConfig())
	tr := detectorTransform{2, 2, 3, 3, 0, 3}
	data := make([]float32, 12)
	if err := fillDetectorArea(t.Context(), src, tr, data); err != nil {
		t.Fatal(err)
	}
	for i, value := range []float32{30, 150, 30, 150, 30, 30, 150, 150, 30, 90, 90, 150} {
		if want := (value/255 - .5) / .5; data[i] != want {
			t.Fatalf("sample %d: got %v, want %v", i, data[i], want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := fillDetectorArea(ctx, src, tr, data); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled area resize: %v", err)
	}
}

func BenchmarkScreenshotPreprocessing(b *testing.B) {
	for _, size := range [][2]int{{658, 137}, {1920, 1080}} {
		for _, legacy := range []bool{false, true} {
			b.Run(fmt.Sprintf("%dx%d/legacy=%t", size[0], size[1], legacy), func(b *testing.B) {
				c := DefaultConfig()
				if legacy {
					c.DetectorSide, c.MaxDetectorPixels = 736, 4<<20
				}
				// Snip crops are opaque RGBA images.
				img := image.NewRGBA(image.Rect(0, 0, size[0], size[1]))
				for i := 3; i < len(img.Pix); i += 4 {
					img.Pix[i] = 255
				}
				src, err := source(img, c)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, _, err := detectorInput(context.Background(), src, c); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestAreaDownsamplePaddedStrip(t *testing.T) {
	// Padding is black, including the fractional parts of rows touching the screenshot.
	config := DefaultConfig()
	config.DetectorArea, config.DetectorLongSide = true, 128
	img := image.NewGray(image.Rect(0, 0, 1024, 50))
	for index := range img.Pix {
		img.Pix[index] = 255
	}
	src, _ := source(img, config)
	input, tr, err := detectorInput(t.Context(), src, config)
	if err != nil || tr.width != 128 || tr.height != 32 || tr.padTop != 103 {
		t.Fatalf("geometry = %+v, err = %v", tr, err)
	}
	for row := range tr.height {
		want := float32(-1)
		if row >= 13 && row < 19 {
			want = 1
		} else if row == 12 || row == 19 {
			want = (float32(32)/255 - .5) / .5
		}
		if got := input.Data[row*tr.width]; got != want {
			t.Fatalf("row %d: got %v, want %v", row, got, want)
		}
	}
}

func TestOverwideCropAfterRotation(t *testing.T) {
	// Even a fraction over 3520 normalized pixels needs a second pass.
	config := DefaultConfig()
	for _, size := range []image.Point{{3594, 49}, {49, 3594}} {
		width, height := float64(size.X), float64(size.Y)
		box := Quad{{0, 0}, {width, 0}, {width, height}, {0, height}}
		src, err := source(image.NewRGBA(image.Rectangle{Max: size}), config)
		if err != nil {
			t.Fatal(err)
		}
		img, err := cropQuad(t.Context(), src, box, config)
		if err != nil {
			t.Fatal(err)
		}
		if count, _ := recognitionParts(img.w, img.h, config.MaxRecWidth); count != 2 {
			t.Fatalf("%v: got %d passes", size, count)
		}
	}
}

func TestRGBASamplingMatchesGeneric(t *testing.T) {
	// A cropped RGBA image can retain its parent's stride and nonzero origin.
	parent := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img := parent.SubImage(image.Rect(3, 4, 5, 6)).(*image.RGBA)
	img.SetRGBA(3, 4, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	img.SetRGBA(4, 4, color.RGBA{R: 85, G: 63, B: 7, A: 128})
	img.SetRGBA(3, 5, color.RGBA{R: 1, A: 1})
	// The remaining pixel is fully transparent.
	src, err := source(img, smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := source(genericImage{img}, smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	for y := -1; y <= src.h; y++ {
		for x := -1; x <= src.w; x++ {
			if got, want := src.at(x, y), ref.at(x, y); got != want {
				t.Fatalf("pixel (%d,%d): got %v, want %v", x, y, got, want)
			}
		}
	}
	// Sampling through image.Image.At used to allocate once per screenshot sample.
	if allocs := testing.AllocsPerRun(100, func() { src.at(0, 0) }); allocs != 0 {
		t.Fatalf("RGBA sampling allocated %v times per pixel", allocs)
	}
}

func TestDetectorColorAndBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(11, 17, 43, 49))
	for y := 17; y < 49; y++ {
		for x := 11; x < 43; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 128, B: 0, A: 255})
		}
	}
	for _, input := range []image.Image{img, genericImage{img}} {
		src, err := source(input, smallConfig())
		if err != nil {
			t.Fatal(err)
		}
		tensor, tr, err := detectorInput(context.Background(), src, smallConfig())
		if err != nil {
			t.Fatal(err)
		}
		if tr.padTop != 0 || tr.width != 32 || tr.height != 32 {
			t.Fatalf("transform: %+v", tr)
		}
		for k, want := range []float32{-1, 128.0/255*2 - 1, 1} {
			for _, offset := range []int{0, 511, 1023} {
				if math.Abs(float64(tensor.Data[k*1024+offset]-want)) > 1e-6 {
					t.Fatalf("BGR channel %d: %v", k, tensor.Data[k*1024+offset])
				}
			}
		}
	}
}

func TestAlphaAndBilinear(t *testing.T) {
	img := image.NewNRGBA(image.Rect(-2, -2, 0, 0))
	img.SetNRGBA(-2, -2, color.NRGBA{R: 255, A: 128})
	for _, input := range []image.Image{img, genericImage{img}} {
		s, err := source(input, smallConfig())
		if err != nil {
			t.Fatal(err)
		}
		p := s.at(0, 0)
		if math.Abs(p[0]-127) > .01 || p[2] != 255 {
			t.Fatalf("alpha: %v", p)
		}
		if s.at(1, 1) != [3]float64{255, 255, 255} {
			t.Fatal("transparent background")
		}
	}
	get := func(x, y int) [3]float64 { return [3]float64{float64(x*100 + y*20), 0, 0} }
	if got := bilinear(get, .25, .5)[0]; got != 35 {
		t.Fatalf("bilinear %v", got)
	}
}

func TestDetectorPaddingRoundingAndLimits(t *testing.T) {
	c := smallConfig()
	s, _ := source(image.NewNRGBA(image.Rect(0, 0, 160, 16)), c)
	_, tr, err := detectorInput(context.Background(), s, c)
	if err != nil {
		t.Fatal(err)
	}
	if tr.padTop != 22 || tr.paddedHeight != 60 || tr.width != 160 || tr.height != 64 {
		t.Fatalf("padding %+v", tr)
	}
	// Balanced mode retains the measured half-to-even alignment.
	s, _ = source(image.NewNRGBA(image.Rect(0, 0, 80, 80)), c)
	_, tr, err = detectorInput(context.Background(), s, c)
	if err != nil || tr.width != 64 {
		t.Fatalf("ties to even %+v %v", tr, err)
	}
	c.MaxDetectorPixels = 1024
	_, tr, err = detectorInput(context.Background(), s, c)
	if err != nil || tr.width != 32 || tr.height != 32 {
		t.Fatalf("minimum-sized detector: %+v %v", tr, err)
	}
	c.MaxDetectorPixels = 1023
	if _, _, err := detectorInput(context.Background(), s, c); !errors.Is(err, ErrLimit) {
		t.Fatalf("want limit: %v", err)
	}
	if _, err := source(image.NewNRGBA(image.Rect(0, 0, 0, 3)), c); err == nil {
		t.Fatal("empty image accepted")
	}
	c.MaxImagePixels = 100
	if _, err := source(image.NewNRGBA(image.Rect(0, 0, 11, 10)), c); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestDetectorSizeFitsBudgets(t *testing.T) {
	defaults := DefaultConfig()
	unaligned := defaults
	unaligned.MaxDetectorSide = 4095
	unaligned.MaxDetectorPixels = 2_000_003
	tensorLimited := defaults
	tensorLimited.MaxTensorElements = 3*1024 + 2
	for _, c := range []Config{defaults, unaligned, tensorLimited} {
		for _, size := range [][2]int{{600, 100}, {800, 100}, {1200, 200}, {3840, 2160}, {16384, 32}, {32, 16384}} {
			t.Run(fmt.Sprintf("%dx%d/side=%d/elements=%d", size[0], size[1], c.MaxDetectorSide, c.MaxTensorElements), func(t *testing.T) {
				w, h, err := detectorSize(size[0], size[1], c)
				if err != nil {
					t.Fatal(err)
				}
				if w < 32 || h < 32 || w%32 != 0 || h%32 != 0 || w > c.MaxDetectorSide || h > c.MaxDetectorSide || w*h > c.MaxDetectorPixels || 3*w*h > c.MaxTensorElements {
					t.Fatalf("detector %dx%d exceeds budgets %+v", w, h, c)
				}
				// Alignment may change each dimension by one 32-pixel cell.
				ratio := float64(size[0]) / float64(size[1])
				if math.Abs(float64(w)-float64(h)*ratio) > 32*(1+ratio) {
					t.Fatalf("aspect ratio lost: %v -> %dx%d", size, w, h)
				}
			})
		}
	}
	c := defaults
	c.MaxTensorElements = 3*32*32 - 1
	if _, _, err := detectorSize(600, 100, c); !errors.Is(err, ErrLimit) {
		t.Fatalf("undersized tensor budget: %v", err)
	}
}

func TestWideScreenshotPreprocessingKeepsFullImage(t *testing.T) {
	c := DefaultConfig()
	img := image.NewNRGBA(image.Rect(0, 0, 600, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 600; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 255 / 599), A: 255})
		}
	}
	s, _ := source(img, c)
	tensor, tr, err := detectorInput(context.Background(), s, c)
	if err != nil {
		t.Fatal(err)
	}
	if tr.originalWidth != 600 || tr.originalHeight != 100 || tr.padTop != 0 || len(tensor.Data) != 3*tr.width*tr.height {
		t.Fatalf("transform %+v shape %v", tr, tensor.Shape)
	}
	red := tensor.Data[2*tr.width*tr.height:]
	if red[0] != -1 || red[tr.width-1] != 1 {
		t.Fatalf("cropped image edges: left=%v right=%v", red[0], red[tr.width-1])
	}
}

func TestRecognitionPaddingAndLongLine(t *testing.T) {
	c := DefaultConfig()
	img := crop{make([]byte, 3*16*8), 16, 8}
	for i := range img.data {
		img.data[i] = 255
	}
	tensor, err := recognitionInput(context.Background(), img, 0, img.w, c)
	if err != nil {
		t.Fatal(err)
	}
	if tensor.Shape[3] != 320 {
		t.Fatal(tensor.Shape)
	}
	for k := 0; k < 3; k++ {
		for y := 0; y < 48; y++ {
			if tensor.Data[k*48*320+y*320+95] != 1 || tensor.Data[k*48*320+y*320+96] != 0 {
				t.Fatal("content or normalized zero padding")
			}
		}
	}
	img = crop{make([]byte, 3*1000), 1000, 1}
	if _, err := recognitionInput(context.Background(), img, 0, img.w, c); !errors.Is(err, ErrLimit) {
		t.Fatalf("long line squeezed: %v", err)
	}
}

func TestRecognitionFitsSlightlyOverwideLineWithoutClipping(t *testing.T) {
	// A 2564-wide normalized line used to discard the entire Go documentation screenshot.
	config := DefaultConfig()
	for _, width := range []int{2144, 2564, 3200, 3520, 3521} {
		line := crop{make([]byte, 3*width*48), width, 48}
		for row := range line.h {
			for offset := (row*width + width - 4) * 3; offset < (row+1)*width*3; offset++ {
				line.data[offset] = 255
			}
		}
		input, err := recognitionInput(t.Context(), line, 0, line.w, config)
		if width == 3521 {
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("width %d: %v", width, err)
			}
			continue
		}
		want := min(width, 3200)
		if err != nil || input.Shape[3] != int64(want) || input.Data[want-1] != 1 || input.Data[0] != -1 {
			t.Fatalf("width %d lost line boundaries: shape=%v, error=%v", width, input.Shape, err)
		}
	}
}

func TestPerspectiveCropAndRotation(t *testing.T) {
	img := image.NewNRGBA(image.Rect(20, 30, 40, 50))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			img.SetNRGBA(x+20, y+30, color.NRGBA{R: uint8(x * 10), G: uint8(y * 10), A: 255})
		}
	}
	s, _ := source(img, smallConfig())
	out, err := cropQuad(context.Background(), s, Quad{{2, 3}, {12, 3}, {12, 9}, {2, 9}}, smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	if out.w != 10 || out.h != 6 || out.at(0, 0) != [3]float64{0, 30, 20} || out.at(9, 5) != [3]float64{0, 80, 110} {
		t.Fatalf("crop dimensions or pixels %+v %v", out, out.at(9, 5))
	}
	rot, err := cropQuad(context.Background(), s, Quad{{2, 3}, {6, 3}, {6, 13}, {2, 13}}, smallConfig())
	if err != nil {
		t.Fatal(err)
	}
	if rot.w != 10 || rot.h != 4 || rot.at(0, 0) != [3]float64{0, 30, 50} {
		t.Fatalf("rotation %dx%d %v", rot.w, rot.h, rot.at(0, 0))
	}
	// Counterclockwise: the source's right edge becomes the top row, and
	// its left edge becomes the bottom row. Check all four corners.
	if rot.at(9, 0) != [3]float64{0, 120, 50} || rot.at(0, 3) != [3]float64{0, 30, 20} || rot.at(9, 3) != [3]float64{0, 120, 20} {
		t.Fatal("crop rotation is not counterclockwise")
	}
	q := Quad{{2, 1}, {12, 3}, {10, 15}, {4, 11}}
	m, err := projective(q)
	if err != nil {
		t.Fatal(err)
	}
	for i, uv := range [][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		den := m[6]*uv[0] + m[7]*uv[1] + 1
		p := Point{(m[0]*uv[0] + m[1]*uv[1] + m[2]) / den, (m[3]*uv[0] + m[4]*uv[1] + m[5]) / den}
		if distance(p, q[i]) > 1e-8 {
			t.Fatalf("corner %d: %v want %v", i, p, q[i])
		}
	}
	if _, err := projective(Quad{{0, 0}, {2, 2}, {0, 2}, {2, 0}}); err == nil {
		t.Fatal("crossed quad accepted")
	}
	c := smallConfig()
	c.MaxCropPixels = 10
	if _, err := cropQuad(context.Background(), s, q, c); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}
