package imgtrans

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

// A longer button label used to grow entirely to the right. The borrowed
// space in a saved image must keep its color, even outside the old bounds.
func TestButtonCenter(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 320, 90))
	bg := color.RGBA{30, 90, 190, 255}
	white := color.RGBA{255, 255, 255, 255}
	fillRect(src, src.Bounds(), white)
	fillRect(src, image.Rect(32, 15, 288, 75), bg)
	fillRect(src, image.Rect(140, 36, 180, 54), white)
	regions := ExtractRegions(src, ocr.Text{Lines: []pipeline.Line{{Text: "保存", Quad: quad(136, 32, 184, 58)}}})
	regions[0].Translation = "Save changes"
	l := Prepare(src, regions, nil)
	p := l.patches[0]
	if p.text == nil || p.box.Dx() <= 48 || math.Abs(float64(float32(p.box.Min.X)+p.x+p.text.Width/2-160)) > 1 {
		t.Fatal("button text lost its center", p)
	}
	if got := l.Render(src).RGBAAt(p.box.Min.X, 32); got != bg {
		t.Fatalf("borrowed button padding changed to %v", got)
	}
}

// A column's labels have one trailing edge even when OCR returns boxes of
// different heights and the translations have very different widths.
func TestAlignedSettingsColumn(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 340, 180))
	bg := color.RGBA{255, 255, 255, 255}
	fillRect(src, src.Bounds(), bg)
	var rows []Region
	for i, word := range []string{"Enabled", "Work hours only", "Never"} {
		h := []int{22, 24, 26}[i]
		rows = append(rows, Region{Box: image.Rect(260-35*i, 20+i*50, 310, 20+i*50+h), Text: "状态", Translation: word, LineHeight: float64(h), LineCount: 1, Bg: bg, Fg: color.RGBA{A: 255}})
	}
	l := Prepare(src, rows, nil)
	for i, p := range l.patches {
		if p.text == nil || p.text.Params.Style.Size != l.patches[0].text.Params.Style.Size || math.Abs(float64(float32(p.box.Min.X)+p.x+p.text.Width-310)) > 1 {
			t.Fatalf("misaligned settings row %d: %+v", i, p)
		}
	}
}

// A greedy first label could consume the shared gap and force its neighbor
// into a much smaller font or a hover hint. Size the test for the system font.
func TestSharedRowSpace(t *testing.T) {
	bg := color.RGBA{255, 255, 255, 255}
	width := func(text string) int { return int(math.Ceil(float64(ui.ShapeText(text, s.FontSize(16), 0).Width))) }
	w := width("Reminders") + width("Notifications") + 16
	src := image.NewRGBA(image.Rect(0, 0, w, 56))
	fillRect(src, src.Bounds(), bg)
	rows := []Region{
		{Box: image.Rect(6, 15, 40, 41), Text: "提醒", Translation: "Reminders", LineHeight: 26, Bg: bg, Fg: color.RGBA{A: 255}},
		{Box: image.Rect(w-40, 15, w-6, 41), Text: "通知", Translation: "Notifications", LineHeight: 26, Bg: bg, Fg: color.RGBA{A: 255}},
	}
	l := Prepare(src, rows, nil)
	a, b := l.patches[0], l.patches[1]
	if a.text == nil || b.text == nil || a.box.Overlaps(b.box) || a.text.Params.Style.Size != b.text.Params.Style.Size || a.text.Params.Style.Size < 14 {
		t.Fatal("labels did not share the gap at a readable common size", a, b)
	}
	rev := slices.Clone(rows)
	slices.Reverse(rev)
	if !bytes.Equal(l.Render(src).Pix, Prepare(src, rev, nil).Render(src).Pix) {
		t.Fatal("layout depends on OCR order")
	}

	for _, word := range []string{"", "Alert", "提醒", "Reminders"} {
		next := slices.Clone(rows)
		next[0].Translation = word
		l = Prepare(src, next, l)
		if !bytes.Equal(l.Render(src).Pix, Prepare(src, next, nil).Render(src).Pix) {
			t.Fatal("obsolete reservation after", word)
		}
	}
}

// The union of centered lines used to erase the icon beyond the short
// second line and discard its alignment. Include a nonzero bitmap origin.
func TestParagraphFragments(t *testing.T) {
	for _, alpha := range []uint8{255, 120} {
		src := image.NewRGBA(image.Rect(9, 6, 329, 126))
		origin := src.Bounds().Min
		bg := color.RGBA{34, 34, 34, 255}
		fillRect(src, src.Bounds(), bg)
		icon := color.RGBA{0, 50, 100, alpha}
		fillRect(src, image.Rect(245, 58, 262, 78).Add(origin), icon)
		ink := color.RGBA{240, 240, 240, 255}
		fillRect(src, image.Rect(45, 26, 275, 42).Add(origin), ink)
		fillRect(src, image.Rect(105, 60, 215, 76).Add(origin), ink)
		rows := ExtractRegions(src, ocr.Text{
			Lines:  []pipeline.Line{{Text: "First", Quad: quad(40, 22, 280, 46)}, {Text: "second", Quad: quad(100, 56, 220, 80)}},
			Blocks: []pipeline.Block{{Kind: "paragraph", Text: "First second", Rows: [][]int{{0}, {1}}}},
		})
		rows[0].Translation = "标题"
		l := Prepare(src, rows, nil)
		p := l.patches[0]
		if p.text == nil || math.Abs(float64(float32(p.box.Min.X)+p.x+p.text.Width/2-160)) > 1 {
			t.Fatal("lost centered paragraph")
		}
		out := l.Render(src)
		if out.RGBAAt(250, 65) != icon || out.RGBAAt(50, 30) != bg || out.RGBAAt(110, 69) != bg {
			t.Fatal("damaged icon or retained source ink", alpha, out.RGBAAt(250, 65))
		}
	}
}

// A single wide source line must not give a translation permission to run
// through a control at the end of a shorter line.
func TestParagraphBesideControl(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 360, 120))
	bg, icon := color.RGBA{245, 245, 245, 255}, color.RGBA{0, 90, 180, 255}
	fillRect(src, src.Bounds(), bg)
	fillRect(src, image.Rect(206, 48, 245, 70), icon)
	rows := ExtractRegions(src, ocr.Text{
		Lines:  []pipeline.Line{{Text: "first", Quad: quad(16, 18, 340, 40)}, {Text: "second", Quad: quad(16, 46, 150, 72)}},
		Blocks: []pipeline.Block{{Text: "first second", Kind: "paragraph", Rows: [][]int{{0}, {1}}}},
	})
	rows[0].Translation = "Choose a language for translation"
	l := Prepare(src, rows, nil)
	p := l.patches[0]
	if p.text == nil || float32(p.box.Min.X)+p.x+p.text.Width > 206 || len(p.text.Lines) < 2 {
		t.Fatal("translation must wrap before the control", p)
	}
}

// A row reservation cannot jump across a divider or take space from a
// missing translation, even when the columns arrive out of reading order.
func TestTableColumnBoundaries(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 420, 130))
	bg, fg := color.RGBA{255, 255, 255, 255}, color.RGBA{A: 255}
	fillRect(src, src.Bounds(), bg)
	fillRect(src, image.Rect(200, 0, 201, 130), fg)
	var rows []Region
	for _, x := range []int{15, 220} {
		for _, y := range []int{22, 57} {
			rows = append(rows, Region{Box: image.Rect(x, y, x+160, y+26), LineHeight: 26, Text: "原文", Translation: "Change preferences", Bg: bg, Fg: fg})
		}
	}
	rows[3].Translation = ""
	l := Prepare(src, rows, nil)
	for i, p := range l.patches[:3] {
		if p.text == nil || p.box.Min.Y != rows[i].Box.Min.Y || p.box.Max.Y != rows[i].Box.Max.Y || (i < 2 && p.box.Max.X > 200) || (i == 2 && p.box.Min.X < 201) {
			t.Fatal("moved text outside its cell", i, p)
		}
	}
}

// A late result in a large settings panel shouldn't reshape every earlier pair.
func BenchmarkSettingsStream(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 480, 2400))
	bg := color.RGBA{255, 255, 255, 255}
	fillRect(src, src.Bounds(), bg)
	rows := make([]Region, 0, 160)
	for y := 5; y < 2400; y += 30 {
		rows = append(rows,
			Region{Box: image.Rect(24, y, 100, y+24), LineHeight: 24, Text: "桌面提醒", Translation: "Desktop alerts", Bg: bg},
			Region{Box: image.Rect(390, y, 450, y+24), LineHeight: 24, Text: "已开启", Translation: "Enabled", Bg: bg},
		)
	}
	rows[len(rows)-1].Translation = ""
	before := Prepare(src, rows, nil)
	next := slices.Clone(rows)
	next[len(rows)-1].Translation = "Enabled"
	b.ReportAllocs()
	for b.Loop() {
		Prepare(src, next, before)
	}
}
