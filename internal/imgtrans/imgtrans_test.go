package imgtrans

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync/atomic"
	"testing"

	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

func fillRect(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(dst, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

func quad(x0, y0, x1, y1 float64) pipeline.Quad {
	return pipeline.Quad{
		{X: x0, Y: y0},
		{X: x1, Y: y0},
		{X: x1, Y: y1},
		{X: x0, Y: y1},
	}
}

func TestExtractRegionsFromBlocksAndLines(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	fillRect(img, img.Bounds(), color.RGBA{255, 255, 255, 255})

	recognized := ocr.Text{
		Lines: []pipeline.Line{
			{Text: "Hello", Quad: quad(20, 20, 120, 44)},
			{Text: "world", Quad: quad(20, 48, 120, 72)},
			{Text: "docs", Quad: quad(20, 100, 90, 120)},
			{Text: "scripts", Quad: quad(20, 130, 110, 150)},
		},
		Blocks: []pipeline.Block{
			{Kind: "paragraph", Rows: [][]int{{0}, {1}}, Text: "Hello world"},
			{Kind: "lines", Rows: [][]int{{2}, {3}}, Text: "docs\nscripts"},
		},
	}

	regions := ExtractRegions(img, recognized)
	if len(regions) != 3 {
		t.Fatalf("got %d regions, want 3 (1 merged paragraph + 2 literal lines): %+v", len(regions), regions)
	}
	if regions[0].Text != "Hello world" || regions[0].LineCount != 2 {
		t.Fatalf("paragraph region = %+v, want merged 2-line block", regions[0])
	}
	if regions[1].Text != "docs" || regions[2].Text != "scripts" {
		t.Fatalf("literal rows = %q, %q, want docs, scripts", regions[1].Text, regions[2].Text)
	}

	// Plain-text fallback when an online vision engine returns no coordinates.
	plain := ExtractRegions(img, ocr.Text{Text: "Line one\nLine two"})
	if len(plain) != 1 || plain[0].LineCount != 2 || plain[0].Box.Empty() {
		t.Fatalf("plain fallback = %+v", plain)
	}
}

func TestColorSamplingIgnoresBorderNoiseAndEnforcesContrast(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	bg := color.RGBA{248, 250, 252, 255}
	ink := color.RGBA{30, 41, 59, 255}
	fillRect(img, img.Bounds(), bg)
	// Paint a thin red divider touching one edge of the perimeter ring.
	fillRect(img, image.Rect(0, 28, 200, 29), color.RGBA{220, 38, 38, 255})
	// Paint simulated text strokes inside the box.
	box := image.Rect(30, 30, 150, 56)
	fillRect(img, image.Rect(40, 38, 120, 46), ink)

	gotBg, gotFg := sampleColors(img, box)
	if colorDistance(gotBg, bg) > 15 {
		t.Fatalf("sampled bg = %+v, want near %+v", gotBg, bg)
	}
	if contrastRatio(gotFg, gotBg) < 4.5 {
		t.Fatalf("contrast(%+v, %+v) = %.2f, want >= 4.5", gotFg, gotBg, contrastRatio(gotFg, gotBg))
	}

	// Dark background with faint ink must still meet WCAG AA contrast.
	darkImg := image.NewRGBA(image.Rect(0, 0, 200, 100))
	darkBg := color.RGBA{18, 22, 28, 255}
	fillRect(darkImg, darkImg.Bounds(), darkBg)
	fillRect(darkImg, image.Rect(40, 38, 120, 46), color.RGBA{60, 68, 80, 255})

	gotDarkBg, gotDarkFg := sampleColors(darkImg, box)
	if colorDistance(gotDarkBg, darkBg) > 15 {
		t.Fatalf("sampled dark bg = %+v, want near %+v", gotDarkBg, darkBg)
	}
	if contrastRatio(gotDarkFg, gotDarkBg) < 4.5 {
		t.Fatalf("dark contrast(%+v, %+v) = %.2f, want >= 4.5", gotDarkFg, gotDarkBg, contrastRatio(gotDarkFg, gotDarkBg))
	}
}

func TestTranslateRegionsDedupIndexedStreamAndFallback(t *testing.T) {
	regions := []Region{
		{Text: "docs"},
		{Text: "2026"},
		{Text: "scripts"},
		{Text: "docs"}, // duplicate must be translated once
	}

	// Machine-translator batching deduplicates repeated strings and skips pure numbers.
	var calls atomic.Int32
	got, detected, target, err := TranslateRegions(context.Background(), regions, TranslateOptions{}, func(_ context.Context, text string, _ func(string)) (TranslateResult, error) {
		calls.Add(1)
		if text != "docs\nscripts" {
			t.Fatalf("batch input = %q, want deduplicated unique lines", text)
		}
		return TranslateResult{Text: "文档\n脚本", DetectedLang: "en", TargetLang: "zh-HANS"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || detected != "en" || target != "zh-HANS" {
		t.Fatalf("calls=%d detected=%q target=%q", calls.Load(), detected, target)
	}
	if got[0].Translation != "文档" || got[1].Translation != "2026" || got[2].Translation != "脚本" || got[3].Translation != "文档" {
		t.Fatalf("translations = %+v", got)
	}

	// Indexed LLM mode parses [1]..[N], emits progressive updates while streaming,
	// and retries ONLY missing indices instead of the entire batch.
	var progressCount atomic.Int32
	var indexedCalls atomic.Int32
	got, _, _, err = TranslateRegions(context.Background(), regions, TranslateOptions{
		Indexed: true,
		OnProgress: func(partial []Region, _, _ string) {
			if partial[0].Translation == "文档" && partial[3].Translation == "文档" {
				progressCount.Add(1)
			}
		},
	}, func(_ context.Context, text string, emit func(string)) (TranslateResult, error) {
		indexedCalls.Add(1)
		if strings.Contains(text, "[1]") {
			if emit != nil {
				emit("[1] 文档\n[2] 脚")
			}
			// Simulate model dropping item [2] so only "scripts" needs a retry.
			return TranslateResult{Text: "[1] 文档\n"}, nil
		}
		if text != "scripts" {
			t.Fatalf("expected selective retry of missing item only, got %q", text)
		}
		return TranslateResult{Text: "脚本"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if indexedCalls.Load() != 2 {
		t.Fatalf("indexed calls = %d, want 1 batch + 1 selective retry", indexedCalls.Load())
	}
	if progressCount.Load() == 0 {
		t.Fatal("expected progressive update during indexed streaming")
	}
	if got[0].Translation != "文档" || got[2].Translation != "脚本" || got[3].Translation != "文档" {
		t.Fatalf("indexed translations = %+v", got)
	}
}

func TestRenderReplacesTextInPlace(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 240, 100))
	white := color.RGBA{255, 255, 255, 255}
	blue := color.RGBA{0, 102, 204, 255}
	fillRect(src, src.Bounds(), white)
	// Paint an icon on the left that must remain untouched.
	fillRect(src, image.Rect(10, 20, 30, 40), blue)
	// Paint original "text" pixels inside the target box.
	box := image.Rect(44, 18, 180, 42)
	fillRect(src, image.Rect(50, 25, 160, 34), color.RGBA{200, 0, 0, 255})

	out := Render(src, []Region{{
		Box:         box,
		Text:        "documentation",
		Translation: "文档说明",
		Bg:          white,
		Fg:          color.RGBA{20, 20, 20, 255},
		LineCount:   1,
		LineHeight:  24,
	}})

	if out.Bounds().Size() != src.Bounds().Size() {
		t.Fatalf("output size = %v, want %v", out.Bounds().Size(), src.Bounds().Size())
	}
	// Icon on the left must remain intact.
	if got := out.RGBAAt(20, 30); got != blue {
		t.Fatalf("left icon pixel = %+v, want untouched %+v", got, blue)
	}
	// Original red pixels must be erased and replaced with white bg + dark glyphs.
	darkPixels := 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			c := out.RGBAAt(x, y)
			if c.R > 150 && c.G < 50 && c.B < 50 {
				t.Fatalf("original red pixel remained at (%d,%d): %+v", x, y, c)
			}
			if c.R < 180 && c.G < 180 && c.B < 180 {
				darkPixels++
			}
		}
	}
	if darkPixels == 0 {
		t.Fatal("rendered image has no translated glyph pixels inside target box")
	}
}
