package imgtrans

import (
	"image"
	"image/color"
	"testing"

	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

// ClearType fringes used to tint each OCR row differently depending on
// which side of the strokes landed on the sampling grid.
func TestForegroundIgnoresSubpixelFringes(t *testing.T) {
	bg := color.RGBA{13, 17, 23, 255}
	ink := color.RGBA{240, 246, 252, 255}
	warm, cool := color.RGBA{230, 205, 165, 255}, color.RGBA{108, 195, 224, 255}
	img := image.NewRGBA(image.Rect(0, 0, 1120, 64))
	fillRect(img, img.Bounds(), bg)
	var lines []pipeline.Line
	for i, top := range []int{4, 36} {
		lines = append(lines, pipeline.Line{Text: "Text", Quad: quad(4, float64(top), 1092, float64(top+24))})
		for x := 4 + i; x < 1088; x += 17 {
			for y := top + 3; y < top+20; y++ {
				img.SetRGBA(x, y, warm)
				img.SetRGBA(x+1, y, ink)
				img.SetRGBA(x+2, y, cool)
			}
		}
	}
	rows := ExtractRegions(img, ocr.Text{Lines: lines})
	if len(rows) != 2 || rows[0].Fg != ink || rows[1].Fg != ink {
		t.Fatalf("expected both rows to recover %v, got %+v", ink, rows)
	}
}

func TestForegroundPreservesColoredInk(t *testing.T) {
	bg := color.RGBA{255, 255, 255, 255}
	blue := color.RGBA{0, 102, 204, 255}
	img := image.NewRGBA(image.Rect(0, 0, 80, 24))
	fillRect(img, img.Bounds(), bg)
	fillRect(img, image.Rect(12, 6, 64, 18), color.RGBA{82, 150, 220, 255})
	fillRect(img, image.Rect(13, 7, 63, 17), blue)
	// A stray dark pixel has stronger contrast than the actual link.
	img.SetRGBA(4, 4, color.RGBA{A: 255})
	if _, fg := sampleColors(img, img.Bounds()); fg != blue {
		t.Fatalf("got %v, want link color %v", fg, blue)
	}
}

// The darkest pixels in a paragraph can belong to an icon beside a short
// line. The same icon should neither tint the translation nor trigger its hint.
func TestParagraphInkExcludesArtwork(t *testing.T) {
	src := image.NewRGBA(image.Rect(17, 31, 377, 143))
	origin := src.Bounds().Min
	blue := color.RGBA{0, 102, 204, 255}
	fillRect(src, src.Bounds(), color.RGBA{255, 255, 255, 255})
	fillRect(src, image.Rect(30, 24, 315, 31).Add(origin), blue)
	fillRect(src, image.Rect(30, 65, 105, 73).Add(origin), blue)
	fillRect(src, image.Rect(240, 54, 300, 82).Add(origin), color.RGBA{A: 255})
	rs := ExtractRegions(src, ocr.Text{
		Lines: []pipeline.Line{
			{Text: "First", Quad: quad(20, 15, 320, 39)},
			{Text: "second", Quad: quad(20, 55, 110, 79)},
		},
		Blocks: []pipeline.Block{{Kind: "paragraph", Text: "First second", Rows: [][]int{{0}, {1}}}},
	})
	if len(rs) != 1 || rs[0].Fg != blue {
		t.Errorf("expected blue ink, got %+v", rs)
	}
	l := Layout{Unplaced: rs}
	if _, ok := l.UnplacedAt(image.Pt(70, 65)); !ok {
		t.Error("missing hint on text")
	}
	for _, pt := range []image.Point{{270, 65}, {75, 45}} {
		if _, ok := l.UnplacedAt(pt); ok {
			t.Errorf("hint outside text at %v", pt)
		}
	}
}

// A regular grid over stacked lines can land on the same empty padding
// in every row when a long paragraph exceeds the vertical sample budget.
func TestTallParagraphInk(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 1600))
	fillRect(img, img.Bounds(), color.RGBA{255, 255, 255, 255})
	blue := color.RGBA{0, 102, 204, 255}
	text := ocr.Text{}
	block := pipeline.Block{Kind: "paragraph", Text: "Document"}
	for i := range 64 {
		top := i*25 + 2
		fillRect(img, image.Rect(20, top+5, 135, top+15), blue)
		text.Lines = append(text.Lines, pipeline.Line{Text: "Text", Quad: quad(10, float64(top), 150, float64(top+20))})
		block.Rows = append(block.Rows, []int{i})
	}
	text.Blocks = []pipeline.Block{block}
	if got := ExtractRegions(img, text)[0].Fg; got != blue {
		t.Fatalf("got %v, want %v", got, blue)
	}
}
