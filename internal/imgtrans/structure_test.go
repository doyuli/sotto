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

// A nearly full table cell looked like a centered button. Inline tags
// inflated its OCR height, but pixels outside the fragment may be highlights.
func TestStripedTableColumn(t *testing.T) {
	src := image.NewRGBA(image.Rect(12, 9, 592, 157))
	bg := []color.RGBA{{15, 17, 23, 255}, {22, 27, 34, 255}}
	rule := color.RGBA{63, 68, 76, 255}
	tag := color.RGBA{32, 35, 41, 255}
	ink := color.RGBA{240, 244, 250, 255}
	fill := func(b image.Rectangle, c color.RGBA) { fillRect(src, b.Add(src.Bounds().Min), c) }
	fill(image.Rect(0, 0, 580, 74), bg[0])
	fill(image.Rect(0, 74, 580, 148), bg[1])
	fill(image.Rect(0, 73, 580, 75), rule)
	fill(image.Rect(172, 0, 174, 148), rule)
	fill(image.Rect(570, 0, 572, 148), rule)
	fill(image.Rect(325, 18, 389, 21), tag) // A thin rule touching the OCR box.
	fill(image.Rect(420, 16, 500, 58), tag)
	fill(image.Rect(434, 25, 486, 49), ink)
	fill(image.Rect(194, 23, 388, 49), ink)
	fill(image.Rect(194, 101, 320, 121), ink)
	// OCR may report a column at a time. The first column is untranslated.
	rows := ExtractRegions(src, ocr.Text{Lines: []pipeline.Line{
		{Text: "app://open", Quad: quad(18, 26, 111, 49)},
		{Text: "app://close", Quad: quad(18, 99, 136, 124)},
		{Text: "Open with an optional argument", Quad: quad(194, 20, 550, 54)},
		{Text: "Close window", Quad: quad(194, 99, 328, 123)},
	}})
	rows[2].Translation = "打开窗口（可以传入参数）"
	partial := Prepare(src, slices.Clone(rows), nil)
	rows[3].Translation = "关闭窗口"
	l := Prepare(src, rows, partial)
	// Windows font metrics can exceed the shorter OCR box. Share the
	// preferred size, but allow a cell to shrink only when it needs to.
	preferred := l.doc.styles[2].size
	if other := l.doc.styles[3].size; other != preferred {
		t.Fatalf("column preferred sizes differ: %v and %v", preferred, other)
	}
	for i, r := range rows[2:] {
		p := l.patches[i+2]
		if p.text == nil || lineText(p.text) != r.Translation {
			t.Fatalf("row %d lost its translation", i)
		}
		if x := float32(p.box.Min.X) + p.x; x != 194 || !p.box.In(r.Box) {
			t.Fatalf("row %d misplaced: x=%v box=%v source=%v", i, x, p.box, r.Box)
		}
		size := p.text.Params.Style.Size
		if size > preferred {
			t.Fatalf("row %d exceeded the column size: %v > %v", i, size, preferred)
		}
		if larger := min(size+1, preferred); larger > size && fits(r.Box, ui.ShapeText(r.Translation, s.FontSize(larger), 0)) {
			t.Fatalf("row %d shrank to %v even though %v fits in %v", i, size, larger, r.Box)
		}
	}
	out := l.Render(src)
	if out.RGBAAt(450, 17) != tag || out.RGBAAt(450, 57) != tag || out.RGBAAt(450, 110) != bg[1] ||
		out.RGBAAt(172, 37) != rule || out.RGBAAt(450, 74) != rule || out.RGBAAt(340, 19) != tag {
		t.Fatal("damaged the table outside the translated fragments")
	}
	// The provider may retract a translated cell in the final response.
	final := slices.Clone(rows)
	final[2].Translation = final[2].Text
	if restored := Prepare(src, final, l).Render(src); restored.RGBAAt(450, 30) != ink {
		t.Fatal("erased an untranslated cell")
	}
}

// A divider alone made button labels snap to the left, and an unmarked
// header lost its larger font when every row shared the same type size.
func TestDividedRowsPreserveControlsAndHeaders(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 540, 210))
	bg, ink := color.RGBA{248, 249, 252, 255}, color.RGBA{22, 30, 44, 255}
	fillRect(src, src.Bounds(), bg)
	fillRect(src, image.Rect(230, 0, 232, 210), ink)
	var rows []Region
	for j, width := range []int{180, 140, 72} {
		y, h := 35+j*70, 24
		if j == 0 {
			h = 34
		}
		left := image.Rect(16, y-h/2, 150, y+h/2)
		right := image.Rect(280, y-h/2, 280+width, y+h/2)
		fillRect(src, right.Inset(-16), ink)
		rows = append(rows,
			Region{Box: left, Text: "Files", Translation: "文件", LineHeight: float64(h), Bg: bg, Fg: ink},
			Region{Box: right, Text: "Open", Translation: "打开", LineHeight: float64(h), Bg: ink, Fg: bg})
	}
	l := Prepare(src, rows, nil)
	for i, p := range l.patches {
		if p.text == nil {
			t.Fatalf("missing translation %d", i)
		}
		if i%2 == 1 && math.Abs(float64(float32(p.box.Min.X)+p.x+p.text.Width/2)-float64(centerX(rows[i].Box))) > 1 {
			t.Errorf("button %d lost its center", i)
		}
	}
	if l.patches[0].text.Params.Style.Size <= l.patches[2].text.Params.Style.Size {
		t.Error("header shrank to body size")
	}
}

// A taller neighbor raised the minimum font size and hid a word that
// previously fit in the column. Size the gap for the platform's font.
func TestNarrowColumnKeepsTranslation(t *testing.T) {
	const word = "Notifications"
	width := int(math.Ceil(float64(ui.ShapeText(word, s.FontSize(11), 0).Width)))
	src := image.NewRGBA(image.Rect(0, 0, 182+width, 140))
	bg, ink := color.RGBA{248, 249, 252, 255}, color.RGBA{22, 30, 44, 255}
	fillRect(src, src.Bounds(), bg)
	fillRect(src, image.Rect(160, 0, 162, 140), ink)
	fillRect(src, image.Rect(162+width, 0, 164+width, 140), ink)
	rows := []Region{
		{Box: image.Rect(15, 23, 110, 47), Text: "Today", LineHeight: 24, Bg: bg, Fg: ink},
		{Box: image.Rect(164, 25, 196, 45), Text: "通知", Translation: word, LineHeight: 20, Bg: bg, Fg: ink},
		{Box: image.Rect(15, 93, 110, 117), Text: "Yesterday", LineHeight: 24, Bg: bg, Fg: ink},
		{Box: image.Rect(164, 89, 214, 121), Text: "完成", Translation: "Done", LineHeight: 32, Bg: bg, Fg: ink},
	}
	p := Prepare(src, rows, nil).patches[1]
	if p.text == nil || lineText(p.text) != word || p.box.Min.X < 162 || p.box.Max.X > 162+width {
		t.Fatal("word disappeared or crossed a divider", p)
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
