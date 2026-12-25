package snip

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestEditExistingMark(t *testing.T) {
	s, tt, _ := editScreen(t)
	e := s.round.editor
	tt.Press(100, 90)
	tt.Move(650, 380)
	tt.Release(650, 380)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("箭头")
	tt.HoldModifiers(ui.Shift)
	tt.Press(140, 130)
	tt.Move(245, 144)
	tt.Release(245, 144)
	tt.HoldModifiers(0)
	if len(e.marks) != 1 || e.marks[0].points[1].Y != 195 {
		t.Fatal(e.marks)
	}
	first := e.marks[0]
	click("选择")
	tt.ClickAt(190, 130)
	click("蓝色")
	click("粗")
	if e.marks[0].ink != ui.Hex(inks[3]) || e.marks[0].width != e.scale(7) {
		t.Fatal(e.marks)
	}
	tt.Command("undo")
	tt.Command("undo")
	if e.marks[0].ink != first.ink || e.marks[0].width != first.width {
		t.Fatal(e.marks)
	}
	click("椭圆")
	tt.HoldModifiers(ui.Shift)
	tt.Press(200, 200)
	tt.Move(380, 320)
	tt.Release(380, 320)
	tt.HoldModifiers(0)
	if len(e.marks) != 2 {
		t.Fatal(e.marks)
	}
	rect := e.marks[1].bounds()
	if rect.Dx() != rect.Dy() || e.marks[1].ink != first.ink {
		t.Fatal(rect, e.marks)
	}
}

func TestReopenText(t *testing.T) {
	// Double clicking a label used to submit the whole capture.
	s, tt, out := editScreen(t)
	tt.Press(100, 90)
	tt.Move(650, 380)
	tt.Release(650, 380)
	for _, label := range []string{"文字", "选择"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if label == "文字" {
			tt.ClickAt(140, 130)
			tt.Type("原文")
			tt.Key(0, ui.KeyEnter)
		}
	}
	e := s.round.editor
	for _, accept := range []bool{false, true} {
		tt.Advance(time.Second)
		tt.ClickAt(150, 137)
		tt.ClickAt(150, 137)
		if !e.typing || len(*out) > 0 {
			t.Fatal("did not edit in place", e.typing, *out)
		}
		tt.Command("selectAll")
		tt.Type("译文")
		if accept {
			tt.Key(0, ui.KeyEnter)
		} else {
			tt.Key(0, ui.KeyEscape)
		}
		if len(e.marks) != 1 || !accept && e.marks[0].text != "原文" {
			t.Fatal(e.marks)
		}
	}
	if e.marks[0].text != "译文" {
		t.Fatal(e.marks)
	}
	tt.Command("undo")
	if e.marks[0].text != "原文" {
		t.Fatal(e.marks)
	}
}
func TestSelectionFeedback(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Press(100, 90)
	tt.Move(650, 380)
	tt.Release(650, 380)
	for _, p := range []struct {
		x, y float32
		want ui.Cursor
	}{{100, 90, ui.CursorResizeNWSE}, {100, 200, ui.CursorResizeEW}, {370, 380, ui.CursorResizeNS}, {300, 300, ui.CursorGrab}, {55, 55, ui.CursorCrosshair}} {
		tt.Move(p.x, p.y)
		if tt.Cursor() != p.want {
			t.Fatalf("cursor at %v: %v", p, tt.Cursor())
		}
	}
	tt.Press(300, 300)
	tt.Move(340, 310)
	tt.Key(0, ui.KeyEscape)
	tt.Release(340, 310)
	if s.round.editor.box != image.Rect(150, 135, 975, 570) {
		t.Fatal(s.round.editor.box)
	}
	tt.Key(ui.Super, ui.KeyA)
	if s.round.editor.box != s.round.frame.image.Bounds() {
		t.Fatal(s.round.editor.box)
	}
	tt.KeyDown(ui.KeySpace)
	if _, ok := tt.Find("复制"); ok {
		t.Fatal("tools obscure preview")
	}
	tt.KeyUp(ui.KeySpace)
	if _, ok := tt.Find("复制"); !ok {
		t.Fatal("tools missing")
	}
}

func TestClippedMarkStaysPut(t *testing.T) {
	// Clicking a mark after recropping used to move it to fit the new crop.
	s, tt, _ := editScreen(t)
	tt.Press(100, 90)
	tt.Move(650, 380)
	tt.Release(650, 380)
	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	tt.Press(140, 130)
	tt.Move(350, 130)
	tt.Release(350, 130)
	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.Press(100, 170)
	tt.Move(220, 170)
	tt.Release(220, 170)
	tt.ClickAt(270, 130)
	e := s.round.editor
	if e.selected != 0 || e.marks[0].points[0] != image.Pt(210, 195) {
		t.Fatal(e.selected, e.marks)
	}
}

func TestToolbarAtDisplayEdge(t *testing.T) {
	// An object near the bottom of the screen must still be editable.
	_, tt, _ := editScreen(t)
	tt.Press(80, 270)
	tt.Move(730, 595)
	tt.Release(730, 595)
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	brush, ok := tt.Find("画笔")
	if !ok || brush.Y+brush.H > 270 {
		t.Fatal(brush)
	}
	if err := tt.Click("粗"); err != nil {
		t.Fatal(err)
	}
	tt.Press(150, 410)
	tt.Move(350, 380)
	tt.Release(350, 380)
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
}
