package snip

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
)

func stripedImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := uint8((x / 2 % 2) * 255)
			img.SetRGBA(x, y, color.RGBA{c, c, c, 255})
		}
	}
	return img
}

// Averaging repeated detail used to turn the entire stroke into one gray band.
func TestMosaicTexture(t *testing.T) {
	background := color.RGBA{31, 57, 78, 255}
	source := stripedImage(192, 96)
	draw.Draw(source, image.Rect(120, 0, 192, 96), image.NewUniform(background), image.Point{}, draw.Src)
	stroke := mark{kind: mosaic, width: 60, points: []image.Point{{12, 48}, {180, 48}}}
	export := func(marks ...mark) image.Image {
		t.Helper()
		shot := Capture{Action: "copy", image: source, pixels: source.Bounds(), marks: marks}
		out, err := shot.Crop(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	original := export(stroke)
	for row := range source.Rect.Dy() {
		for column := range 120 {
			shade := 255 - source.RGBAAt(column, row).R
			source.SetRGBA(column, row, color.RGBA{shade, shade, shade, 255})
		}
	}
	overlap := export(stroke, stroke)
	shades := make(map[uint8]bool)
	for column := 24; column < 168; column++ {
		pixel := original.At(column, 48)
		if pixel != overlap.At(column, 48) {
			t.Fatalf("texture changed with stripe position or overlapping strokes at %d", column)
		}
		if column < 120 {
			// High-contrast detail used to produce distracting bright and dark speckles.
			shade := pixel.(color.RGBA).R
			if shade < 115 || shade > 140 {
				t.Fatalf("excessive grain on averaged stripes: %v", pixel)
			}
			shades[shade] = true
		} else if pixel != background {
			t.Fatalf("added noise to a solid background at %d: %v", column, pixel)
		}
	}
	if len(shades) < 2 {
		t.Fatalf("expected distinct averaged shades, got %v", shades)
	}
}

// A partial last tile used to stretch a single column across a whole block
// and shift the earlier blocks when the selection grew by one pixel.
func TestMosaicCropEdge(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 150, 60))
	draw.Draw(source, source.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(source, image.Rect(57, 0, 89, 60), image.White, image.Point{}, draw.Src)
	draw.Draw(source, image.Rect(129, 0, 130, 60), image.White, image.Point{}, draw.Src)
	stroke := mark{kind: mosaic, width: 20, points: []image.Point{{9, 30}, {129, 30}}}
	export := func(right int) image.Image {
		t.Helper()
		shot := Capture{Action: "copy", image: source, pixels: image.Rect(9, 10, right, 50), marks: []mark{stroke}}
		out, err := shot.Crop(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	original, expanded := export(129), export(130)
	for column := 0; column < 100; column++ {
		if original.At(column, 20) != expanded.At(column, 20) {
			t.Fatalf("interior block moved at column %d", column)
		}
	}
	if edge := expanded.At(120, 20).(color.RGBA); edge.R == 0 || edge.R > 64 || edge.A != 255 {
		t.Fatalf("last column was not averaged with its neighbors: %v", edge)
	}
}

// Mosaic used to cover the whole rectangle between press and release.
func TestEffectBrushStroke(t *testing.T) {
	s, tt, _ := editScreen(t)
	next := watchFilterUpdates(t, s)
	img := stripedImage(1200, 900)
	s.round.frame.image, s.round.frame.bitmap = img, ui.NewBitmap(img)
	tt.SetScale(1.5)
	tt.Press(ui.Point{X: 60, Y: 60}, 0)
	tt.Release(ui.Point{X: 700, Y: 460})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("马赛克")
	next()()
	tt.MoveTo(ui.Point{X: 120, Y: 140})
	tt.Press(ui.Point{X: 120, Y: 140}, 0)
	tt.MoveTo(ui.Point{X: 520, Y: 140})
	tt.MoveTo(ui.Point{X: 520, Y: 340})
	check := func(out image.Image, offset image.Point) {
		t.Helper()
		for _, q := range []image.Point{{180, 210}, {300, 210}, {780, 210}, {780, 360}, {780, 510}} {
			at := q.Sub(offset)
			pixel := out.At(at.X, at.Y).(color.RGBA)
			if pixel.R < 40 || pixel.R > 215 || pixel.R != pixel.B {
				t.Errorf("missing filtered stroke at %v: %v", q, pixel)
			}
		}
		for _, q := range []image.Point{{300, 360}, {480, 360}, {300, 240}, {167, 197}} {
			at := q.Sub(offset)
			if got := out.At(at.X, at.Y); got != img.At(q.X, q.Y) {
				t.Errorf("changed pixels off the path at %v: %v", q, got)
			}
		}
	}
	preview := tt.Image()
	check(preview, image.Point{})
	tt.Release(ui.Point{X: 520, Y: 340})
	e := s.round.editor
	shot := Capture{Action: "copy", image: img, pixels: e.box, marks: e.marks}
	out, err := shot.Crop(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check(out, e.box.Min)
	for column := 210; column < 750; column++ {
		if preview.At(column, 210) != out.At(column-e.box.Min.X, 210-e.box.Min.Y) {
			t.Fatalf("mosaic texture differs between preview and export at column %d", column)
		}
	}

	// A tap is one round stamp. Esc cancels only the stroke in progress.
	tt.ClickAt(ui.Point{X: 280, Y: 300})
	tt.Press(ui.Point{X: 260, Y: 200}, 0)
	tt.MoveTo(ui.Point{X: 400, Y: 240})
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: 400, Y: 240})
	tt.MoveTo(ui.Point{X: 40, Y: 50})
	if len(e.marks) != 2 || tt.Image().RGBAAt(420, 450) == img.RGBAAt(420, 450) {
		t.Fatal("lost tap or kept canceled stroke")
	}
	tt.Command("undo")
	if tt.Image().RGBAAt(420, 450) != img.RGBAAt(420, 450) || len(e.marks) != 1 {
		t.Fatal("undo did not remove just the stamp")
	}
	tt.Command("redo")
	click("马赛克")
	tt.ClickAt(ui.Point{X: 280, Y: 300})
	tt.Key(0, ui.KeyDelete)
	if len(e.marks) != 1 {
		t.Fatal("could not select and delete the stamp")
	}
	tt.ClickAt(ui.Point{X: 300, Y: 240})
	if e.selected >= 0 {
		t.Fatal("hit the empty center of the stroke")
	}
	tt.Press(ui.Point{X: 200, Y: 140}, 0)
	tt.MoveTo(ui.Point{X: 200, Y: 180})
	tt.Release(ui.Point{X: 200, Y: 180})
	if tt.Image().RGBAAt(300, 210) != img.RGBAAt(300, 210) || tt.Image().RGBAAt(300, 270) == img.RGBAAt(300, 270) {
		t.Fatal("moving the stroke did not move its effect")
	}
	// Resizing used to change the texture even inside the original stroke.
	before := tt.Image().RGBAAt(300, 270)
	click("粗")
	tt.Frame()
	if tt.Image().RGBAAt(300, 270) != before {
		t.Fatal("wider brush changed the existing texture")
	}
	if tt.Image().RGBAAt(300, 300) == img.RGBAAt(300, 300) {
		t.Fatal("wider brush did not extend the stroke")
	}
}

// Large, sparse pointer deltas must form one continuous stroke even on a
// display wider than a single path mask.
func TestLongBrushSwipe(t *testing.T) {
	img := stripedImage(9400, 80)
	m := mark{kind: mosaic, points: []image.Point{{10, 40}, {9390, 40}}, width: 24}
	shot := Capture{Action: "pin", image: img, pixels: img.Bounds(), marks: []mark{m}}
	out, err := shot.Crop(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for x := 10; x <= 9390; x++ {
		if pixel := out.At(x, 40); pixel == img.At(x, 40) {
			t.Fatalf("mosaic left a gap at x=%d", x)
		}
	}
}
