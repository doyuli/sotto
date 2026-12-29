package imgtrans

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// A tall fallback font on Windows made even a short translation expand
// into the gap below a code line. Simulate the extra leading on every OS.
func TestLiteralRowFitsTallText(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 240, 60))
	white := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), white)
	r := Region{
		Box: image.Rect(20, 10, 220, 34), LineHeight: 30, LineCount: 1, IsLiteral: true,
		Text: "var first = 1", Translation: "第一项", Bg: white, Fg: color.RGBA{A: 255},
	}
	p := Prepare(img, []Region{r}, nil).patches[0]
	if p.text == nil || p.box != r.Box || p.y < 0 || p.y+p.text.Height > float32(r.Box.Dy()) {
		t.Fatalf("translation must fit inside %v, got %+v", r.Box, p)
	}
}

// Long translations should wrap into blank space, stopping at controls
// and separators even when OCR did not report them.
func TestWrapBetweenControls(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 220, 86))
	white, blue := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 100, 200, 255}
	fillRect(img, img.Bounds(), white)
	fillRect(img, image.Rect(124, 0, 126, 86), blue)
	fillRect(img, image.Rect(0, 65, 220, 66), blue)
	r := Region{Text: "提醒", Translation: "Receive alerts when new messages arrive", Box: image.Rect(0, 0, 100, 20), LineCount: 1, LineHeight: 20, Bg: white, Fg: color.RGBA{A: 255}}
	l := Prepare(img, []Region{r}, nil)
	if len(l.Unplaced) > 0 {
		t.Fatal("ignored room for extra lines")
	}
	out := l.Render(img)
	found := false
	for y := 0; y < 86; y++ {
		for x := 0; x < 220; x++ {
			pt := image.Pt(x, y)
			if x >= 124 || y >= 65 {
				if out.RGBAAt(x, y) != img.RGBAAt(x, y) {
					t.Fatal("painted over control", pt)
				}
			} else if y >= 20 && out.RGBAAt(x, y).R < 150 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("wrapped text missing from export")
	}
}

// A few pixels of shared leading are normal in OCR. Disputed larger
// areas should retain the original pixels instead of drawing twice.
func TestOverlappingRows(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 110, 60))
	white := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), white)
	fillRect(img, image.Rect(15, 10, 45, 17), color.RGBA{255, 0, 0, 255})
	a := Region{Box: image.Rect(0, 0, 90, 25), LineHeight: 25, Text: "保存", Translation: "Save", Bg: white, Fg: color.RGBA{A: 255}}
	b := a
	b.Text, b.Translation = "取消", "Cancel"
	b.Box = b.Box.Add(image.Pt(0, 23))
	l := Prepare(img, []Region{a, b}, nil)
	if len(l.Unplaced) > 0 || l.patches[0].box.Overlaps(l.patches[1].box) {
		t.Fatal("could not separate rows")
	}
	b.Box = b.Box.Sub(image.Pt(0, 10))
	l = Prepare(img, []Region{a, b}, nil)
	if len(l.Unplaced) != 2 || !bytes.Equal(l.Render(img).Pix, img.Pix) {
		t.Fatal("disputed pixels overwritten")
	}
}

// Out-of-order streaming can give two labels the same clear space.
// Reusing an earlier preview must not leave one over the other.
func TestStreamedLabelsShareSpace(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 170, 26))
	white := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), white)
	a := Region{Box: image.Rect(0, 0, 40, 26), LineHeight: 26, Text: "提醒", Bg: white, Fg: color.RGBA{A: 255}}
	b := a
	b.Box = image.Rect(130, 0, 170, 26)
	b.Text, b.Translation = "通知", "Notifications"
	before := Prepare(img, []Region{a, b}, nil)
	if len(before.Unplaced) != 0 || before.patches[1].box.Min.X >= 130 {
		t.Fatal("did not use clean space on left")
	}
	a.Translation = "Reminders"
	after := Prepare(img, []Region{a, b}, before)
	if after.patches[0].text == nil || after.patches[0].box.Overlaps(after.patches[1].box) {
		t.Fatal("new translation collided with cached text")
	}
}

// A provisional label may shrink or disappear in the final response.
// Later labels must reclaim the released space just as in a fresh layout.
func TestStreamingReclaimsSpace(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 170, 26))
	white := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), white)
	a := Region{Box: image.Rect(0, 0, 40, 26), LineHeight: 26, Text: "提醒", Translation: "Reminders", Bg: white, Fg: color.RGBA{A: 255}}
	b := a
	b.Box = image.Rect(130, 0, 170, 26)
	b.Text, b.Translation = "通知", "Notifications"
	partial := Prepare(img, []Region{a, b}, nil)
	a.Translation = a.Text
	final := []Region{a, b}
	got, want := Prepare(img, final, partial), Prepare(img, final, nil)
	if !bytes.Equal(got.Render(img).Pix, want.Render(img).Pix) {
		t.Fatal("streaming retained an obsolete layout")
	}
}
