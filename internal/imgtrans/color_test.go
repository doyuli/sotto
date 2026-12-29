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
