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
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(140, 130)
	tt.Type("原文")
	tt.Key(0, ui.KeyEnter)
	e := s.round.editor
	for _, accept := range []bool{false, true} {
		tt.Advance(time.Second)
		tt.ClickAt(150, 137)
		tt.ClickAt(150, 137)
		if e.draft == nil || len(*out) > 0 {
			t.Fatal("did not edit in place", e.draft, *out)
		}
		tt.Command("selectAll")
		tt.Type("译文")
		if accept {
			tt.Key(0, ui.KeyEnter)
		} else {
			tt.Key(0, ui.KeyEscape)
		}
		if e.tool != selectTool || len(e.marks) != 1 || !accept && e.marks[0].text != "原文" {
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
	}{{100, 90, ui.CursorResizeNWSE}, {100, 200, ui.CursorResizeEW}, {370, 380, ui.CursorResizeNS}, {300, 300, ui.CursorDefault}, {55, 55, ui.CursorCrosshair}} {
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

// The old toolbar pushed the palette over the crop on high-DPI displays
// even with 100 DIPs of space below the selection.
func TestToolbarFitsBelowSelection(t *testing.T) {
	_, tt, _ := editScreen(t)
	tt.SetScale(1.75)
	tt.Press(80, 90)
	tt.Move(770, 500)
	tt.Release(770, 500)
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"画笔", "粗"} {
		b, ok := tt.Find(label)
		if !ok || b.Y < 500 || b.Y+b.H > 600 {
			t.Fatalf("%s outside the free margin: %v", label, b)
		}
	}
	if err := tt.Click("粗"); err != nil {
		t.Fatal(err)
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

// Drawing and dragging used to dismiss and rebuild the toolbar on every stroke.
func TestToolbarStaysVisibleDuringGestures(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(100, 90)
	tt.Move(650, 380)
	if _, ok := tt.Find("复制"); ok {
		t.Fatal("tools appeared before the first crop was complete")
	}
	tt.Release(650, 380)
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	copyButton, ok := tt.Find("复制")
	if !ok {
		t.Fatal("missing copy action")
	}
	check := func() {
		t.Helper()
		if b, ok := tt.Find("复制"); !ok || b != copyButton {
			t.Fatal("toolbar disappeared or moved during drag", b)
		}
	}
	tt.Press(200, 200)
	check()
	x, y := copyButton.X+copyButton.W/2, copyButton.Y+copyButton.H/2
	tt.Move(x, y)
	check()
	if _, ok := tt.Find("粗"); !ok {
		t.Fatal("brush palette disappeared")
	}
	tt.Release(x, y)
	if len(*out) != 0 || len(s.round.editor.marks) != 1 {
		t.Fatal("release over the toolbar triggered a command or lost the stroke")
	}
	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.Press(200, 200)
	tt.Move(190, 200)
	check()
	tt.Release(190, 200)
	tt.Press(100, 90)
	tt.Move(60, 50)
	check()
	tt.Release(60, 50)
	tt.Press(150, 300)
	tt.Move(180, 400)
	check()
	tt.Release(180, 400)
	if b, ok := tt.Find("复制"); !ok || b == copyButton {
		t.Fatal("toolbar did not follow the finished crop")
	}
}

// A toolbar action must not discard the text being edited or steal focus
// when only the text style changes.
func TestToolbarWhileEditingText(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Command("selectAll")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("文字")
	tt.ClickAt(140, 160)
	tt.Type("第一")
	click("蓝色")
	tt.Type("行")
	click("画笔")
	e := s.round.editor
	if len(e.marks) != 1 || e.marks[0].text != "第一行" || e.marks[0].ink != ui.Hex(inks[3]) || e.draft != nil || e.tool != pen {
		t.Fatal("lost draft or focus on tool change", e.marks)
	}
	click("文字")
	tt.ClickAt(620, 530)
	tt.Type("第二行")
	field, found := tt.Find("标注文字")
	copyButton, visible := tt.Find("复制")
	if !found || !visible || field.Y+field.H > copyButton.Y {
		t.Fatal("text field covers the toolbar", field, copyButton)
	}
	click("复制")
	if len(*out) != 1 || e.action != "copy" || len(e.marks) != 2 || e.marks[1].text != "第二行" {
		t.Fatal("copy did not include the pending text", e.marks)
	}
}

// Undo from the visible toolbar must act on the draft before earlier marks.
func TestToolbarUndoPendingText(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Command("selectAll")
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(120, 100)
	tt.Type("待确认")
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	e := s.round.editor
	if e.draft != nil || len(e.marks) != 0 {
		t.Fatal("undo left the text draft in the editor")
	}
	if err := tt.Click("重做"); err != nil {
		t.Fatal(err)
	}
	if len(e.marks) != 1 || e.marks[0].text != "待确认" {
		t.Fatal("redo lost the draft", e.marks)
	}
}

// A new shape used to leave its drawing tool active, and a hollow outline
// drawn last could intercept every attempt to edit the text inside it.
func TestSelectAcrossAnnotations(t *testing.T) {
	for _, name := range []string{"矩形", "椭圆"} {
		t.Run(name, func(t *testing.T) {
			s, tt, out := editScreen(t)
			tt.Press(100, 90)
			tt.Release(650, 380)
			e := s.round.editor
			crop := e.box
			if err := tt.Click("文字"); err != nil {
				t.Fatal(err)
			}
			tt.ClickAt(240, 190)
			tt.Type("原文")
			tt.Key(0, ui.KeyEnter)
			tt.Move(520, 300)
			if tt.Cursor() != ui.CursorDefault || e.selected != 0 {
				t.Fatal("text did not finish in selection mode")
			}
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Press(160, 120)
			tt.Release(360, 280)
			frame := e.marks[1].bounds()
			tt.ClickAt(248, 198)
			tt.ClickAt(248, 198)
			if e.draft == nil || e.selected != 0 {
				t.Fatal("could not edit the enclosed text directly")
			}
			tt.Command("selectAll")
			tt.Type("新文字")
			// One gesture should finish typing and move the surrounding shape.
			tt.Press(260, 120)
			tt.Move(320, 140)
			tt.Release(320, 140)
			moved := frame.Add(image.Pt(90, 30))
			if len(*out) != 0 || e.box != crop || len(e.marks) != 2 || e.marks[0].text != "新文字" ||
				e.marks[1].bounds() != moved || e.selected != 1 {
				t.Fatal("could not switch from editing text to dragging a shape", e.marks, e.box)
			}
			tt.Command("undo")
			if e.marks[1].bounds() != frame || e.marks[0].text != "新文字" {
				t.Fatal("moving the shape and editing text were not separate edits")
			}
			text := e.marks[0].bounds()
			tt.Press(248, 198)
			tt.Release(490, 200)
			if e.marks[0].bounds() != text.Add(image.Pt(363, 3)) || e.marks[1].bounds() != frame {
				t.Fatal("dragging enclosed text moved the surrounding shape", e.marks)
			}
		})
	}
}

// The palette followed a selected mark but the main toolbar kept highlighting
// Select. Changing the highlight must not arm a drawing tool on the canvas.
func TestToolbarFollowsSelectedMark(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Press(100, 90)
	tt.Release(650, 380)
	if err := tt.Click("矩形"); err != nil {
		t.Fatal(err)
	}
	tt.Press(140, 120)
	tt.Release(280, 200)
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(350, 170)
	tt.Type("标注")
	tt.Key(0, ui.KeyEnter)
	check := func(want string) {
		t.Helper()
		for _, label := range []string{"选择", "矩形", "文字"} {
			button, ok := tt.Access(label)
			if !ok || button.Checked != (label == want) {
				t.Fatalf("expected %s active, got %s checked=%v, found=%v", want, label, button.Checked, ok)
			}
		}
	}
	check("文字")
	tt.ClickAt(180, 120)
	check("矩形")
	if err := tt.Click("蓝色"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(356, 176)
	check("文字")
	if err := tt.Click("20"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(540, 310)
	check("选择")
	e := s.round.editor
	if len(e.marks) != 2 || e.marks[0].ink != ui.Hex(inks[3]) || e.marks[1].width != e.scale(20) || e.draft != nil {
		t.Fatal("selection switched drawing mode or restyled the wrong mark", e.marks)
	}
}
