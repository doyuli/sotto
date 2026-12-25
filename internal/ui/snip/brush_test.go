package snip

import (
	"image"
	"image/color"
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

// The two effects used to cover the whole rectangle between press and release.
func TestEffectBrushStroke(t *testing.T) {
	for _, label := range []string{"马赛克", "模糊"} {
		t.Run(label, func(t *testing.T) {
			s, tt, _ := editScreen(t)
			next := watchFilterUpdates(t, s)
			img := stripedImage(1200, 900)
			s.round.frame.image, s.round.frame.bitmap = img, ui.NewBitmap(img)
			tt.SetScale(1.5)
			tt.Press(60, 60)
			tt.Release(700, 460)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click(label)
			next()()
			tt.Move(120, 140)
			tt.Press(120, 140)
			tt.Move(520, 140)
			tt.Move(520, 340)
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
			check(tt.Image(), image.Point{})
			tt.Release(520, 340)
			e := s.round.editor
			shot := Capture{Action: "copy", image: img, pixels: e.box, marks: e.marks}
			out, err := shot.Crop(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			check(out, e.box.Min)

			// A tap is one round stamp. Esc cancels only the stroke in progress.
			tt.ClickAt(280, 300)
			tt.Press(260, 200)
			tt.Move(400, 240)
			tt.Key(0, ui.KeyEscape)
			tt.Release(400, 240)
			tt.Move(40, 50)
			if len(e.marks) != 2 || tt.Image().RGBAAt(420, 450) == img.RGBAAt(420, 450) {
				t.Fatal("lost tap or kept canceled stroke")
			}
			tt.Command("undo")
			if tt.Image().RGBAAt(420, 450) != img.RGBAAt(420, 450) || len(e.marks) != 1 {
				t.Fatal("undo did not remove just the stamp")
			}
			tt.Command("redo")
			click("选择")
			tt.ClickAt(280, 300)
			tt.Key(0, ui.KeyDelete)
			if len(e.marks) != 1 {
				t.Fatal("could not select and delete the stamp")
			}
			tt.ClickAt(300, 240)
			if e.selected >= 0 {
				t.Fatal("hit the empty center of the stroke")
			}
			tt.Press(200, 140)
			tt.Move(200, 180)
			tt.Release(200, 180)
			if tt.Image().RGBAAt(300, 210) != img.RGBAAt(300, 210) || tt.Image().RGBAAt(300, 270) == img.RGBAAt(300, 270) {
				t.Fatal("moving the stroke did not move its effect")
			}
			click("粗")
			next()()
			tt.Frame()
			if tt.Image().RGBAAt(300, 300) == img.RGBAAt(300, 300) {
				t.Fatal("wider brush did not extend the stroke")
			}
		})
	}
}

// Large, sparse pointer deltas must form one continuous stroke even on a
// display wider than a single path mask.
func TestLongBrushSwipe(t *testing.T) {
	img := stripedImage(9400, 80)
	for _, kind := range []tool{mosaic, blur} {
		m := mark{kind: kind, points: []image.Point{{10, 40}, {9390, 40}}, width: 24}
		shot := Capture{Action: "pin", image: img, pixels: img.Bounds(), marks: []mark{m}}
		out, err := shot.Crop(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for x := 10; x <= 9390; x++ {
			if pixel := out.At(x, 40); pixel == img.At(x, 40) {
				t.Fatalf("tool %d left a gap at x=%d", kind, x)
			}
		}
	}
}
