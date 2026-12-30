package imgtrans

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

func listFixture() (*image.RGBA, []Region) {
	img := image.NewRGBA(image.Rect(0, 0, 510, 190))
	bg := color.RGBA{25, 25, 25, 255}
	fillRect(img, img.Bounds(), bg)
	rows := []Region{
		{Box: image.Rect(15, 6, 410, 34), LineHeight: 28, Text: "功能介绍", Translation: "What's new", IsHeading: true},
		{Box: image.Rect(15, 48, 330, 74), LineHeight: 26, Text: "• 调整选区", Translation: "• Adjust the selection"},
		{Box: image.Rect(18, 89, 495, 117), LineHeight: 28, Text: "• 可以选择翻译语言和查看方式", Translation: "• Change the translation language and switch between the original image and the translation."},
		{Box: image.Rect(14, 133, 285, 160), LineHeight: 27, Text: "• 保存图片", Translation: "• Save the image"},
	}
	for i := range rows {
		r := &rows[i]
		r.LineCount = 1
		r.Bg, r.Fg = bg, color.RGBA{235, 235, 235, 255}
		r.IsList = !r.IsHeading
		fillRect(img, r.Box.Inset(4), color.RGBA{200, 0, 0, 255})
	}
	return img, rows
}

func TestListTypography(t *testing.T) {
	// An expanding middle item used to get much smaller than its neighbors.
	img, rows := listFixture()
	l := Prepare(img, rows, nil)
	if len(l.Unplaced) > 0 {
		t.Fatal(l.Unplaced)
	}
	first := l.patches[1]
	if len(l.patches[2].text.Lines) < 2 || l.patches[0].text.Params.Style.Size <= first.text.Params.Style.Size {
		t.Fatal("lost wrapping or heading hierarchy")
	}
	for i := 1; i < len(rows); i++ {
		p := l.patches[i]
		if p.text.Params.Style.Size != first.text.Params.Style.Size || float32(p.box.Min.X)+p.x != float32(first.box.Min.X)+first.x {
			t.Fatalf("item %d does not align with its siblings", i)
		}
		if p.box.Overlaps(l.patches[i-1].box) || p.y < 0 || p.y+p.text.Height > float32(p.box.Dy()) {
			t.Fatal("clipped or overlapping list item", i)
		}
	}
	rendered := l.Render(img)
	// ClearType can give the new glyphs red fringes. Check for unchanged
	// source ink instead of inferring it from the output's color channels.
	for _, r := range rows {
		for y := r.Box.Min.Y; y < r.Box.Max.Y; y++ {
			for x := r.Box.Min.X; x < r.Box.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if c != r.Bg && rendered.RGBAAt(x, y) == c {
					t.Fatal("old source text survived reflow", x, y)
				}
			}
		}
	}
}

// The top inset left too little room to reflow a list. Fitting each item
// separately then lost the first translation, which needs a second line.
func TestListReclaimsCropMargin(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 360, 180))
	bg := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), bg)
	rows := []Region{
		{Text: "• 切换显示方式", Translation: "• Change the translation language and switch between the original image and the translation."},
		{Text: "• 设置翻译语言", Translation: "• Set your preferred language"},
		{Text: "• 保存图片", Translation: "• Save this image"},
	}
	for i := range rows {
		r := &rows[i]
		r.Box = image.Rect(0, 24*i, 320, 24*i+20)
		r.Bg, r.Fg = bg, color.RGBA{A: 255}
		r.IsList, r.LineCount, r.LineHeight = true, 1, 20
	}
	l := Prepare(img, rows, nil)
	if len(l.Unplaced) != 0 {
		t.Fatal(l.Unplaced)
	}
	first := l.patches[0].text
	if len(first.Lines) < 2 || first.Params.Style.Size != l.patches[1].text.Params.Style.Size {
		t.Fatal("lost list wrapping or shared font size")
	}
}

func TestListPreservesSeparators(t *testing.T) {
	// Even a one-pixel divider missed by OCR must survive in the exported image.
	img, rows := listFixture()
	divider := image.Rect(16, 80, 490, 81)
	blue := color.RGBA{40, 100, 250, 255}
	fillRect(img, divider, blue)
	// A crop may retain its display's origin and full row stride.
	display := image.NewRGBA(image.Rect(0, 0, 640, 240))
	crop := display.SubImage(img.Bounds().Add(image.Pt(31, 17))).(*image.RGBA)
	draw.Draw(crop, crop.Bounds(), img, image.Point{}, draw.Src)
	for _, src := range []image.Image{crop, struct{ image.Image }{crop}} {
		out := Prepare(src, rows, nil).Render(src)
		for x := divider.Min.X; x < divider.Max.X; x++ {
			if out.RGBAAt(x, 80) != blue {
				t.Fatal("erased divider at", x)
			}
		}
	}
}

func TestListStreaming(t *testing.T) {
	// A late or retracted translation must reflow the entire group without
	// retaining a previously shared row over untranslated source pixels.
	img, rows := listFixture()
	var previous *Layout
	for _, middle := range []string{"", rows[2].Translation, "• Choose a language", rows[2].Text, "• Done"} {
		next := slices.Clone(rows)
		next[2].Translation = middle
		got := Prepare(img, next, previous)
		want := Prepare(img, next, nil)
		if !bytes.Equal(got.Render(img).Pix, want.Render(img).Pix) {
			t.Fatal("stale list after", middle)
		}
		previous = got
	}
}

// A product name returned unchanged by the provider must not force every
// following list item back to individual sizing.
func TestListUnchangedLabel(t *testing.T) {
	img, rows := listFixture()
	rows[0].IsHeading = false
	rows[0].Text, rows[0].Translation = "Sotto", "Sotto"
	l := Prepare(img, rows, nil)
	if len(l.Unplaced) > 0 || l.patches[1].text.Params.Style.Size != l.patches[2].text.Params.Style.Size {
		t.Fatal("unchanged name broke list alignment")
	}
	if got := l.Render(img).RGBAAt(25, 15); got != img.RGBAAt(25, 15) {
		t.Fatal("changed untranslated artwork")
	}
}
func BenchmarkListLayout(b *testing.B) {
	img, rows := listFixture()
	b.ReportAllocs()
	for b.Loop() {
		Prepare(img, rows, nil)
	}
}

func BenchmarkListStream(b *testing.B) {
	img, rows := listFixture()
	first := slices.Clone(rows)
	first[3].Translation = ""
	before := Prepare(img, first, nil)
	b.ReportAllocs()
	for b.Loop() {
		Prepare(img, rows, before)
	}
}

// The extra space available for wrapping may contain a subtle background
// tint. A short translation should not paint all the way to that limit.
func TestListKeepsUnusedMargin(t *testing.T) {
	img, rows := listFixture()
	rows = rows[1:]
	for i := range rows {
		rows[i].Box.Max.X = 300
		rows[i].Translation = "• Item"
	}
	tint := color.RGBA{30, 30, 30, 255}
	fillRect(img, image.Rect(300, 0, 510, 190), tint)
	out := Prepare(img, rows, nil).Render(img)
	if got := out.RGBAAt(400, 70); got != tint {
		t.Fatalf("unused margin repainted with %v", got)
	}
}

// A six-line list item used to shrink into a few tightly packed lines in
// the middle of the crop, with continuation lines under the bullet.
func TestStandaloneParagraph(t *testing.T) {
	const sentence = "请在选区内查看完整的翻译结果。"
	const text = sentence + sentence + sentence
	// Leave room for a partial second sentence, but not two full ones.
	width := int(ui.ShapeText(sentence, s.FontSize(26), 0).Width*1.75) + 26
	for _, n := range []int{6, 3} {
		src := image.NewRGBA(image.Rect(0, 0, width+40, n*36+30))
		fillRect(src, src.Bounds(), color.RGBA{38, 40, 48, 255})
		block := pipeline.Block{Kind: "list", Text: "- View the full translation in the selection."}
		var lines []pipeline.Line
		for i := range n {
			y := float64(16 + i*36)
			lines = append(lines, pipeline.Line{Text: "source", Quad: quad(20, y, float64(width+20), y+26)})
			block.Rows = append(block.Rows, []int{i})
		}
		rs := ExtractRegions(src, ocr.Text{Lines: lines, Blocks: []pipeline.Block{block}})
		rs[0].Translation = "- " + text
		p := Prepare(src, rs, nil).patches[0]
		if p.text == nil || p.marker == nil || p.markerX+p.marker.Width >= p.x {
			t.Fatalf("%d source lines: lost hanging indent", n)
		}
		if p.y > 5 || p.text.Params.Style.Size < 24 || p.text.Lines[0].Height < 32 {
			t.Fatalf("%d source lines: small or vertically displaced paragraph: y=%v size=%v line height=%v", n, p.y, p.text.Params.Style.Size, p.text.Lines[0].Height)
		}
		if p.x+p.text.Width > float32(width) || p.y+p.text.Height > float32(rs[0].Box.Dy()) ||
			strings.ReplaceAll(lineText(p.text), "\n", "") != text {
			t.Fatalf("%d source lines: text overflowed or disappeared", n)
		}
		// At the original pitch three lines occupied barely half of the block.
		if n == 6 && p.text.Height < float32(rs[0].Box.Dy())*.65 {
			t.Fatal("excessive whitespace below the translated text", p.text.Height)
		}
		if n == 6 && p.text.Lines[len(p.text.Lines)-1].Width < p.text.Width*.5 {
			t.Fatal("left a few characters on an extra line", lineText(p.text))
		}
		// Three complete sentences would exceed the shorter block. Rewrap
		// before shrinking an otherwise readable translation.
		if n == 3 && len(p.text.Lines) != 2 {
			t.Fatal("failed to compact a short paragraph", lineText(p.text))
		}
	}
}

// A fixed maximum gap pulled the outer items toward the middle of the
// crop even though all three translations fit at their original centers.
func TestListKeepsRowCenters(t *testing.T) {
	img, rows := listFixture()
	rows = rows[1:]
	for i, y := range []int{18, 61, 114} {
		rows[i].Box = image.Rect(15, y, 345, y+28)
		rows[i].Translation = "• Item"
	}
	fillRect(img, img.Bounds(), rows[0].Bg)
	layout := Prepare(img, rows, nil)
	for i, p := range layout.patches {
		if p.text == nil || p.marker == nil {
			t.Fatal("lost list item", i)
		}
		y := float32(p.box.Min.Y) + p.y + p.text.Height/2
		if delta := y - float32(centerY(rows[i].Box)); delta < -1 || delta > 1 {
			t.Fatalf("item %d moved by %.1f px", i, delta)
		}
	}
}

// A short caption must not grow to fill an entire paragraph. Longer
// translations can use more space without forcing each sentence onto a row.
func TestParagraphWhitespace(t *testing.T) {
	const sentence = "请保留这条消息。"
	const pitch = 30
	font := s.FontSize(pitch / 1.36)
	w := int(ui.ShapeText(sentence+sentence, font, 0).Width * 1.04)
	img := image.NewRGBA(image.Rect(0, 0, w+40, 200))
	bg := color.RGBA{247, 247, 247, 255}
	fillRect(img, img.Bounds(), bg)
	g := &sourceGeometry{}
	for y := 15; y < 180; y += pitch {
		g.rows = append(g.rows, image.Rect(20, y, w+20, y+24))
	}
	r := Region{Box: image.Rect(20, 15, w+20, 189), Text: "original", LineCount: 6, LineHeight: 24, Bg: bg, geometry: g}
	r.Translation = "明白"
	short := Prepare(img, []Region{r}, nil).patches[0]
	if short.text == nil || short.text.Params.Style.Size > 24 || short.y > 5 {
		t.Fatal("oversized or displaced caption", short)
	}
	for _, n := range []int{4, 6} {
		r.Translation = strings.Repeat(sentence, n)
		p := Prepare(img, []Region{r}, nil).patches[0]
		if p.text == nil || p.text.Height+p.y > float32(r.Box.Dy()) || p.text.Width+p.x > float32(w) {
			t.Fatal("paragraph did not fit", p)
		}
		if n == 4 && len(p.text.Lines) > 3 || n == 6 && p.text.Height < float32(r.Box.Dy())*.8 {
			t.Fatal("paragraph did not use the available space", lineText(p.text))
		}
		if strings.ReplaceAll(lineText(p.text), "\n", "") != r.Translation {
			t.Fatal("lost text while fitting the paragraph", lineText(p.text))
		}
	}
}

// An early full stop used to leave a large gap in the middle of a paragraph.
// A comma close to the margin is a better place to wrap the same text.
func TestParagraphContinuity(t *testing.T) {
	const first = "已完成。请检查翻译结果，"
	const rest = "确认后保存。"
	font := s.Of(s.FontSize(24), s.LineHeight(1.36))
	width := int(ui.ShapeText(first, font, 0).Width * 1.18)
	var p patch
	if !p.shapeBody(first+rest, font, 24, image.Rect(0, 0, width, 130), true) ||
		lineText(p.text) != first+"\n"+rest {
		t.Fatalf("unexpected paragraph breaks: %q", lineText(p.text))
	}
	// Respect an explicit line break even when the next words fit.
	const explicit = "已完成。\n请检查翻译结果，" + rest
	if !p.shapeBody(explicit, font, 24, image.Rect(0, 0, width, 130), true) ||
		!strings.HasPrefix(lineText(p.text), "已完成。\n") {
		t.Fatalf("lost explicit line break: %q", lineText(p.text))
	}
}

// A wrap at "drag-to-" split one bullet into two translation units.
// The detached tail lost its indent and grew larger than the preceding text.
func TestWrappedListParagraphs(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 680, 292))
	fillRect(img, img.Bounds(), color.RGBA{16, 18, 23, 255})
	var lines []pipeline.Line
	for i, text := range []string{
		"• Compare results from several services",
		"side by side and listen to a translation",
		"or replace the selected text.",
		"• Display compact overlays next to the",
		"selection with scrolling and drag-to-",
		"reposition, keeping the original text",
		"visible while you read.",
	} {
		x, y := 36., float64(14+i*38)
		if i == 0 || i == 3 {
			x = 14
		}
		right := [...]float64{645, 660, 440, 630, 609, 650, 390}
		lines = append(lines, pipeline.Line{Text: text, Quad: quad(x, y, right[i], y+28)})
	}
	doc, err := pipeline.Layout(lines, pipeline.LayoutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rows := ExtractRegions(img, ocr.Text{Lines: lines, Blocks: doc.Blocks})
	if len(rows) != 2 || rows[1].LineCount != 4 || !strings.Contains(rows[1].Text, "drag-to-reposition") {
		t.Fatalf("split a list item: %+v", doc.Blocks)
	}
	rows[0].Translation = "• 并排查看多个服务的翻译结果，收听译文或替换选中的文本。"
	rows[1].Translation = "• 在选区旁显示紧凑的浮层，支持滚动和拖动调整位置，阅读时仍可查看原文。"
	layout := Prepare(img, rows, nil)
	a, b := layout.patches[0], layout.patches[1]
	if a.text == nil || b.text == nil || len(b.text.Lines) < 2 || a.marker == nil || b.marker == nil ||
		a.text.Params.Style.Size != b.text.Params.Style.Size || a.text.Params.Style.Size < 25 ||
		float32(a.box.Min.X)+a.x != float32(b.box.Min.X)+b.x || b.y+b.text.Height > float32(b.box.Dy()) {
		t.Fatal("list lost its shared type size, hanging indent or line fit")
	}
}

// Adding the next paragraph to a crop used to switch both paragraphs to
// compact list typography, even when each translation fit its own box.
func TestAdjacentParagraphs(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 520, 260))
	fillRect(img, img.Bounds(), color.RGBA{244, 244, 244, 255})
	var rec ocr.Text
	for _, y := range []float64{15, 133} {
		b := pipeline.Block{Kind: "paragraph", Text: "Source paragraph."}
		for range 3 {
			b.Rows = append(b.Rows, []int{len(rec.Lines)})
			rec.Lines = append(rec.Lines, pipeline.Line{Text: "source", Quad: quad(20, y, 490, y+26)})
			y += 36
		}
		rec.Blocks = append(rec.Blocks, b)
	}
	rows := ExtractRegions(img, rec)
	rows[0].Translation = "请在选区内查看完整的翻译结果。按住空格键，可以随时查看原文。"
	rows[1].Translation = "选择保存后，可以在本地查看译文。"
	together := Prepare(img, rows, nil)
	for i, r := range rows {
		alone := Prepare(img, rows[i:i+1], nil).patches[0]
		got := together.patches[i]
		if got.text == nil || alone.text == nil || got.text.Params.Style.Size != alone.text.Params.Style.Size ||
			got.text.Height != alone.text.Height || got.box.Min.Y+int(got.y) != r.Box.Min.Y {
			t.Fatalf("paragraph %d lost its size or top anchor", i)
		}
	}
}

// OCR recognized numbers and checkboxes, but wrapped translations still
// started under the marker instead of under the first word.
func TestListMarkerIndent(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 190))
	bg := color.RGBA{255, 255, 255, 255}
	fillRect(img, img.Bounds(), bg)
	for _, marker := range []string{"12.", "２）", "3、", "☑", "*"} {
		rows := []Region{
			{Box: image.Rect(15, 16, 285, 40), Text: "item", Translation: marker + " 请检查翻译结果，确认后再保存到本地。", IsList: true, LineCount: 1, LineHeight: 24, Bg: bg},
			{Box: image.Rect(15, 60, 285, 84), Text: "next", Translation: "• 保存", IsList: true, LineCount: 1, LineHeight: 24, Bg: bg},
		}
		for _, n := range []int{1, 2} {
			p := Prepare(img, rows[:n], nil).patches[0]
			if p.text == nil || len(p.text.Lines) < 2 || p.marker == nil || lineText(p.marker) != marker ||
				p.x <= p.markerX+p.marker.Width || p.x+p.text.Width > float32(p.box.Dx()) {
				t.Errorf("%q lost hanging indent with %d items", marker, n)
			}
		}
	}
}
