package snip

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Finished shapes used to require the selection tool, which could only
// translate them. An edit must preserve the crop and the original mark.
func TestReshapeBox(t *testing.T) {
	for _, name := range []string{"矩形", "椭圆"} {
		t.Run(name, func(t *testing.T) {
			s, tt, out := editScreen(t)
			tt.Press(100, 90)
			tt.Release(650, 380)
			e := s.round.editor
			crop := e.box
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			// Draw backwards, then adjust the corner off the original diagonal.
			tt.Press(340, 280)
			tt.Release(180, 140)
			check := func(want image.Rectangle) {
				t.Helper()
				if e.box != crop || len(*out) != 0 || len(e.marks) != 1 || e.marks[0].bounds() != want {
					t.Fatal("unexpected crop or shape", e.box, e.marks, want)
				}
			}
			first := image.Rect(270, 210, 510, 420)
			tt.Move(340, 140)
			if tt.Cursor() != ui.CursorResizeNESW {
				t.Fatal("missing corner grip", tt.Cursor())
			}
			tt.Press(338, 142)
			tt.Move(398, 122)
			changed := image.Rect(270, 180, 600, 420)
			check(changed)
			if _, ok := tt.Find("复制"); !ok {
				t.Fatal("toolbar disappeared while resizing")
			}
			tt.Release(398, 122)
			tt.Press(400, 200)
			tt.Release(700, 230)
			atEdge := image.Rect(270, 180, 975, 420)
			check(atEdge)
			// The rightmost handle shares a coordinate with the crop border.
			tt.Press(650, 200)
			tt.Release(490, 200)
			check(image.Rect(270, 180, 735, 420))
			tt.Command("undo")
			check(atEdge)
			tt.Command("undo")
			check(changed)
			tt.Command("undo")
			check(first)
			tt.Command("redo")
			check(changed)

			// The outline is draggable even after undo cleared the selection.
			tt.Move(290, 120)
			if tt.Cursor() != ui.CursorGrab {
				t.Fatal("outline should be draggable")
			}
			tt.Press(290, 120)
			tt.Release(310, 130)
			moved := changed.Add(image.Pt(30, 15))
			check(moved)
			tt.HoldModifiers(ui.Shift)
			tt.Press(420, 290)
			tt.Release(470, 330)
			tt.HoldModifiers(0)
			check(image.Rect(300, 195, 600, 495))
			if err := tt.Click("蓝色"); err != nil {
				t.Fatal(err)
			}
			if e.marks[0].ink != ui.Hex(inks[3]) {
				t.Fatal("style did not apply to the resized shape")
			}
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Press(260, 185)
			tt.Release(340, 240)
			if len(e.marks) != 2 {
				t.Fatal("empty interior blocked drawing a nested shape")
			}
		})
	}
}

// Editing an arrow's tail must not reverse its head. Changing only the
// second point must also create exactly one undo step.
func TestReshapeSegment(t *testing.T) {
	for _, name := range []string{"箭头", "直线"} {
		t.Run(name, func(t *testing.T) {
			s, tt, _ := editScreen(t)
			tt.Press(100, 90)
			tt.Release(650, 380)
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Press(180, 140)
			tt.Release(340, 140)
			tt.Move(480, 300)
			if tt.Cursor() != ui.CursorDefault {
				t.Fatal("drawing did not return to selection")
			}
			e := s.round.editor
			check := func(a, b image.Point) {
				t.Helper()
				if len(e.marks) != 1 || e.marks[0].points[0] != a || e.marks[0].points[1] != b {
					t.Fatal("wrong endpoints", e.marks, a, b)
				}
			}
			a, b := image.Pt(270, 210), image.Pt(510, 210)
			tt.Press(340, 140)
			tt.Move(360, 210)
			tt.Release(380, 250)
			check(a, image.Pt(570, 375))
			tt.Command("undo")
			check(a, b)

			tt.Press(250, 140)
			tt.Release(250, 180)
			a.Y, b.Y = 270, 270
			check(a, b)
			tt.HoldModifiers(ui.Shift)
			tt.Press(180, 180)
			tt.Release(260, 280)
			tt.HoldModifiers(0)
			a = image.Pt(390, 390)
			check(a, b)
			tt.Press(340, 180)
			tt.Move(500, 260)
			tt.Key(0, ui.KeyEscape)
			tt.Release(500, 260)
			check(a, b)
			if err := tt.Click("选择"); err != nil {
				t.Fatal(err)
			}
			tt.ClickAt(300, 220)
			tt.Press(340, 180)
			tt.Release(440, 160)
			check(a, image.Pt(660, 240))
			tt.ClickAt(440, 160)
			tt.Command("undo")
			check(a, b)
		})
	}
}
