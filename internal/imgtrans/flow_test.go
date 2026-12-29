package imgtrans

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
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
	out := Prepare(img, rows, nil).Render(img)
	for x := divider.Min.X; x < divider.Max.X; x++ {
		if out.RGBAAt(x, 80) != blue {
			t.Fatal("erased divider at", x)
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
