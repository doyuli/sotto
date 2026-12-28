package snip

import (
	"image"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The opaque, fixed-width input used to extend well outside small crops.
func TestInlineText(t *testing.T) {
	for _, dark := range []bool{false, true} {
		s, tt, out := editScreen(t)
		tt.SetDark(dark)
		tt.Press(ui.Point{X: 368, Y: 78}, 0)
		tt.Release(ui.Point{X: 632, Y: 218})
		if err := tt.Click("文字"); err != nil {
			t.Fatal(err)
		}
		tt.ClickAt(ui.Point{X: 450, Y: 165})
		field := func() ui.Rect {
			t.Helper()
			r, ok := tt.Find("标注文字")
			if !ok || r.X < 368 || r.Y < 78 || r.X+r.W > 632 || r.Y+r.H > 218 {
				t.Fatal("input outside crop", r)
			}
			return r
		}
		empty := field()
		if tt.Image().At(465, 173) != s.round.frame.image.At(0, 0) {
			t.Fatal("empty field obscures the screenshot")
		}
		tt.Compose("biaozhu", 7)
		if composing := field(); composing.W <= empty.W {
			t.Fatal("no room for uncommitted Pinyin", composing)
		}
		tt.Key(0, ui.KeyEnter)
		if _, active := tt.TextCaret(); !active || len(*out) != 0 {
			t.Fatal("IME candidate confirmation closed the editor")
		}
		tt.Type("这里是标注")
		one := field()
		if one.W <= empty.W || one.X != empty.X || one.Y != empty.Y {
			t.Fatal("field did not grow from the click", empty, one)
		}
		tt.Type("，再多输入一些文字就会换行")
		wrapped := field()
		if wrapped.H <= one.H {
			t.Fatal("text did not wrap", one, wrapped)
		}
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("下一段")
		multi := field()
		if multi.H <= wrapped.H {
			t.Fatal("missing manual line break", multi)
		}
		editing := tt.Image()
		tt.Key(0, ui.KeyEnter)
		e := s.round.editor
		if len(*out) != 0 || len(e.marks) != 1 || e.marks[0].text != "这里是标注，再多输入一些文字就会换行\n下一段" {
			t.Fatal("incorrect text submission", e.marks)
		}
		shot := Capture{Action: "save", pixels: e.box, image: s.round.frame.image, marks: e.marks}
		got, err := shot.Crop(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// The last line must be visible at the same spot during editing,
		// after confirmation, and in the full-resolution crop.
		last := image.Rect(int(multi.X), int(multi.Y+multi.H-one.H), int(multi.X+multi.W), int(multi.Y+multi.H))
		if !hasRedText(editing, last) || !hasRedText(tt.Image(), last) || !hasRedText(got, image.Rectangle{
			Min: e.pixel(float32(last.Min.X), float32(last.Min.Y)).Sub(e.box.Min),
			Max: e.pixel(float32(last.Max.X), float32(last.Max.Y)).Sub(e.box.Min),
		}) {
			t.Fatal("last line missing from preview or export", last)
		}
		tt.ClickAt(ui.Point{X: multi.X + 6, Y: multi.Y + multi.H - 6})
		tt.PressButton(ui.Point{X: multi.X + 6, Y: multi.Y + multi.H - 6}, 0, 2)
		tt.Release(ui.Point{X: multi.X + 6, Y: multi.Y + multi.H - 6})
		if e.draft == nil || e.selected != 0 {
			t.Fatal("could not edit the final line")
		}
	}
}

func hasRedText(img image.Image, area image.Rectangle) bool {
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			r, g, _, _ := img.At(x, y).RGBA()
			if r > g+0x4000 {
				return true
			}
		}
	}
	return false
}

// A style change while editing must not leak into the old mark or undo history.
func TestTextDraftStyle(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(ui.Point{X: 368, Y: 78}, 0)
	tt.Release(ui.Point{X: 632, Y: 218})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("文字")
	tt.ClickAt(ui.Point{X: 630, Y: 216})
	tt.Type("原文")
	field, ok := tt.Find("标注文字")
	if !ok || field.X+field.W > 632 || field.Y+field.H > 218 {
		t.Fatal("edge input outside crop", field)
	}
	tt.Key(0, ui.KeyEnter)
	e := s.round.editor
	first := e.marks[0]
	if x, y := e.view.point(first.points[0]); x != field.X || y != field.Y {
		t.Fatal("text jumped on confirmation", x, y, field)
	}
	for _, key := range []ui.Key{ui.KeyEscape, ui.KeyEnter} {
		tt.ClickAt(ui.Point{X: field.X + 6, Y: field.Y + 6})
		tt.PressButton(ui.Point{X: field.X + 6, Y: field.Y + 6}, 0, 2)
		tt.Release(ui.Point{X: field.X + 6, Y: field.Y + 6})
		click("蓝色")
		click("26")
		tt.Command("selectAll")
		tt.Type("修改")
		tt.Key(0, key)
		if key == ui.KeyEnter {
			if m := e.marks[0]; m.ink != style.Hex(inks[3]) || m.text != "修改" || m.width <= first.width || !m.bounds().In(e.box) {
				t.Fatal("style or focus lost", m)
			}
			tt.Command("undo")
		}
		if len(*out) > 0 || len(e.marks) != 1 || e.marks[0].text != first.text || e.marks[0].ink != first.ink || e.marks[0].bounds() != first.bounds() {
			t.Fatal("did not restore original text", e.marks)
		}
	}
	tt.Command("undo")
	if len(e.marks) != 0 {
		t.Fatal("canceled edit left an undo step")
	}
}

// Pressing a finished annotation used to reopen the input before it could move.
func TestDragFinishedText(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.Release(ui.Point{X: 650, Y: 380})
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 140, Y: 130})
	tt.Type("拖动文字")
	tt.Key(0, ui.KeyEnter)
	e := s.round.editor
	first := e.marks[0].bounds()
	tt.MoveTo(ui.Point{X: 150, Y: 138})
	if tt.Cursor() != style.CursorGrab {
		t.Fatal("finished text does not indicate it can be dragged")
	}
	tt.Press(ui.Point{X: 150, Y: 138}, 0)
	tt.MoveTo(ui.Point{X: 230, Y: 198})
	moved := first.Add(image.Pt(120, 90))
	if tt.Cursor() != style.CursorGrabbing || e.marks[0].bounds() != moved {
		t.Fatal("text did not follow the pointer", e.marks[0].bounds())
	}
	tt.Release(ui.Point{X: 230, Y: 198})
	if len(e.marks) != 1 || e.marks[0].bounds() != moved || e.draft != nil || e.tool != selectTool {
		t.Fatal("drag did not stay in selection mode", e.marks)
	}
	tt.Command("undo")
	if len(e.marks) != 1 || e.marks[0].bounds() != first {
		t.Fatal("undo did not restore the original position")
	}
	tt.Command("redo")
	tt.ClickAt(ui.Point{X: 230, Y: 198})
	if e.selected != 0 || e.draft != nil || e.marks[0].bounds() != moved {
		t.Fatal("single click should only select the moved text")
	}
	tt.PressButton(ui.Point{X: 230, Y: 198}, 0, 2)
	tt.Release(ui.Point{X: 230, Y: 198})
	tt.Command("selectAll")
	tt.Type("已修改")
	tt.Key(0, ui.KeyEnter)
	if len(*out) != 0 || len(e.marks) != 1 || e.marks[0].text != "已修改" || e.marks[0].bounds().Min != moved.Min {
		t.Fatal("double click did not edit the moved annotation in place", e.marks)
	}
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 320, Y: 200})
	tt.Type("新增")
	tt.Key(0, ui.KeyEnter)
	if len(e.marks) != 2 || e.marks[1].text != "新增" {
		t.Fatal("could not add another label after dragging", e.marks)
	}
}
