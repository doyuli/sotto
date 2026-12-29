package imgtrans

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// A tight crop must erase the entire source but leave breathing room
// for translated text only along the outer edges, including list markers.
func TestTranslationCropMargin(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 360, 180))
	bg, fg := color.RGBA{245, 245, 245, 255}, color.RGBA{A: 255}
	fillRect(src, src.Bounds(), bg)
	rows := []Region{
		{Box: image.Rect(0, 0, 210, 40), Text: "Title", Translation: "标题", IsHeading: true},
		{Box: image.Rect(0, 52, 305, 80), Text: "One", Translation: "• First item", IsList: true},
		{Box: image.Rect(0, 89, 305, 117), Text: "Two", Translation: "• Second item", IsList: true},
		{Box: image.Rect(70, 135, 148, 165), Text: "Save", Translation: "保存"},
		{Box: image.Rect(230, 140, 360, 180), Text: "Alerts", Translation: "Notifications"},
	}
	for i := range rows {
		r := &rows[i]
		r.Bg, r.Fg, r.LineCount, r.LineHeight = bg, fg, 1, 25
		fillRect(src, r.Box, fg)
	}
	l := Prepare(src, rows, nil)
	if len(l.Unplaced) > 0 {
		t.Fatal(l.Unplaced)
	}
	if p := l.patches[3]; p.x != 0 || p.box != rows[3].Box {
		t.Fatal("inset moved interior text", p)
	}
	check := func(img *image.RGBA, scale float32) {
		t.Helper()
		inset := int(10 * scale)
		inner := img.Bounds().Inset(inset)
		var inkBounds image.Rectangle
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if img.RGBAAt(x, y).R < 150 {
					inkBounds = inkBounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if inkBounds.Empty() || !inkBounds.In(inner) || inkBounds.Dx() < img.Bounds().Dx()*3/4 || inkBounds.Dy() < img.Bounds().Dy()*3/4 {
			t.Fatalf("scale %.2f: expected translated text across %v, got %v", scale, inner, inkBounds)
		}
	}
	check(l.Render(src), 1)
	for _, dpi := range []float32{1.25, 1.5, 2} {
		img := ui.RenderDraw(180, 90, dpi, func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ink(bg), 0)
			l.Draw(p, r, src.Bounds().Size())
		})
		check(img, dpi/2)
	}
}

// One proportional font correction still clipped the final period on
// Retina displays. Keep the original line breaks and the entire last line.
func TestPreviewTextFitsScaledBounds(t *testing.T) {
	const text = "This is an example with a long line of letters for testing the layout."
	ui.RenderDraw(360, 100, 2, func(p *ui.Painter, _ ui.Rect) {
		for _, width := range []float32{0, 280} {
			src := ui.ShapeText(text, style.FontSize(19), width)
			for _, scale := range []float32{.25, .5, 2.0 / 3} {
				got := previewText(p, src, scale, style.Start)
				if got.Width > src.Width*scale+.01 || got.Height > src.Height*scale+.01 {
					t.Errorf("scale %.3f: %.2f×%.2f exceeds %.2f×%.2f", scale, got.Width, got.Height, src.Width*scale, src.Height*scale)
				}
				if len(got.Lines) != len(src.Lines) {
					t.Fatalf("scale %.3f: changed line count", scale)
				}
				for i, line := range src.Lines {
					preview := got.Lines[i]
					if string(got.Runes[preview.Start:preview.End]) != string(src.Runes[line.Start:line.End]) {
						t.Errorf("scale %.3f: changed line %d", scale, i)
					}
				}
			}
		}
	})
}

// The full crop margin would consume most of a thin first row, and
// literal table rows cannot expand vertically to compensate.
func TestEdgeRowKeepsTranslation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 360, 180))
	r := Region{Box: image.Rect(0, 0, 90, 18), Text: "打开", Translation: "Open", LineHeight: 18, LineCount: 1, IsLiteral: true, Bg: color.RGBA{A: 255}, Fg: color.RGBA{255, 255, 255, 255}}
	l := Prepare(src, []Region{r}, nil)
	if len(l.Unplaced) > 0 || l.patches[0].box != r.Box {
		t.Fatal("edge row lost or moved")
	}
}

// An inset OCR box can still need the outer margin when a divider blocks
// expansion on the other side. Size the column for the platform font.
func TestInteriorLabelCanReclaimCropMargin(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 360, 180))
	bg, fg := color.RGBA{255, 255, 255, 255}, color.RGBA{A: 255}
	fillRect(src, src.Bounds(), bg)
	const text = "Preferences"
	right := int(ui.ShapeText(text, style.FontSize(10), 0).Width) + 5
	divider := image.Rect(right, 0, right+1, 180)
	fillRect(src, divider, fg)
	r := Region{Box: image.Rect(20, 40, right, 64), Text: "偏好", Translation: text, LineHeight: 20, LineCount: 1, IsLiteral: true, Bg: bg, Fg: fg}
	l := Prepare(src, []Region{r}, nil)
	if len(l.Unplaced) != 0 || l.patches[0].box.Overlaps(divider) {
		t.Fatal("translation must fit without erasing the divider")
	}
}
