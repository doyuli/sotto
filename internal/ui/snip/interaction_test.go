package snip

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Drawing the next shape used to move the crop because release reset the tool.
func TestToggleDrawingTool(t *testing.T) {
	for _, name := range []string{"矩形", "椭圆", "直线", "箭头", "画笔"} {
		t.Run(name, func(t *testing.T) {
			s, tt, _ := editScreen(t)
			e := s.round.editor
			tt.Press(ui.Point{X: 100, Y: 90}, 0)
			tt.Release(ui.Point{X: 650, Y: 380})
			crop := e.box
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			for _, x := range []float32{140, 300} {
				tt.Press(ui.Point{X: x, Y: 120}, 0)
				tt.Release(ui.Point{X: x + 100, Y: 200})
			}
			if len(e.marks) != 2 || e.marks[0].kind != e.marks[1].kind || e.box != crop {
				t.Fatal("second gesture did not draw another mark", e.marks, e.box)
			}
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Press(ui.Point{X: 500, Y: 250}, 0)
			tt.Release(ui.Point{X: 520, Y: 260})
			if len(e.marks) != 2 || e.box != crop.Add(image.Pt(30, 15)) {
				t.Fatal("toggling off did not restore crop movement", e.marks, e.box)
			}
		})
	}
}

// Canceling a partial drawing or a move must preserve both the last mark
// and any redo entry. The same tool should still draw after the cancellation.
func TestCancelAnnotationKeepsRedo(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Command("selectAll")
	if err := tt.Click("矩形"); err != nil {
		t.Fatal(err)
	}
	for _, x := range []float32{100, 300} {
		tt.Press(ui.Point{X: x, Y: 100}, 0)
		tt.Release(ui.Point{X: x + 100, Y: 200})
	}
	e := s.round.editor
	first, second := e.marks[0].bounds(), e.marks[1].bounds()
	tt.Command("undo")
	for _, x := range []float32{150, 350} {
		tt.Press(ui.Point{X: x, Y: 100}, 0)
		end := ui.Point{X: x + 40, Y: 180}
		tt.MoveTo(end)
		tt.Key(0, ui.KeyEscape)
		tt.Release(end)
		if len(e.marks) != 1 || e.marks[0].bounds() != first {
			t.Fatal("canceled gesture changed the first shape", e.marks)
		}
	}
	tt.Command("redo")
	if len(e.marks) != 2 || e.marks[1].bounds() != second {
		t.Fatal("canceled gesture lost redo", e.marks)
	}
	tt.Press(ui.Point{X: 500, Y: 100}, 0)
	tt.Release(ui.Point{X: 600, Y: 200})
	if len(e.marks) != 3 || e.marks[2].kind != rectangle {
		t.Fatal("canceling a gesture disabled the tool", e.marks)
	}
	if issues := slices.Concat(tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites()); len(issues) > 0 {
		t.Fatal(issues)
	}
}

// A slight slip during a click or double click used to offset the entire crop.
func TestCropDragThreshold(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.Release(ui.Point{X: 650, Y: 380})
	e := s.round.editor
	crop := e.box
	at := ui.Point{X: 300, Y: 200}
	tt.Press(at, 0)
	tt.Release(ui.Point{X: 303, Y: 201})
	if e.box != crop {
		t.Fatal("click jitter moved the crop", e.box)
	}
	// At 150% scale, rounding the two endpoints first turns 3.8 DIPs into 4.
	tt.Press(ui.Point{X: 301.3, Y: 200}, 0)
	tt.Release(ui.Point{X: 305.1, Y: 200})
	if e.box != crop {
		t.Fatal("fractional pointer positions moved the crop", e.box)
	}
	tt.Press(at, 0)
	tt.MoveTo(ui.Point{X: 304, Y: 200})
	if e.box != crop.Add(image.Pt(6, 0)) {
		t.Fatal("drag did not start at four logical pixels", e.box)
	}
	tt.Release(ui.Point{X: 302, Y: 200})
	if e.box != crop.Add(image.Pt(3, 0)) {
		t.Fatal("could not fine-tune a drag near its origin", e.box)
	}
}

// A second click on a resize handle must not submit or edit the mark underneath.
func TestDoubleClickCropAndAnnotation(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.Release(ui.Point{X: 650, Y: 380})
	e := s.round.editor
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 102, Y: 180})
	tt.Type("边缘")
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	if e.draft != nil || len(e.marks) != 1 || e.marks[0].text != "边缘" {
		t.Fatal("turning off the text tool lost the draft")
	}
	at := ui.Point{X: 104, Y: 186}
	tt.ClickAt(at)
	tt.PressButton(at, 0, 2)
	tt.Release(at)
	if len(*out) != 0 || e.draft != nil {
		t.Fatal("double click ignored the resize handle")
	}
	at = ui.Point{X: 400, Y: 280}
	tt.ClickAt(at)
	tt.PressButton(at, 0, 2)
	tt.Release(at)
	if len(*out) != 1 || e.action != "copy" {
		t.Fatal("double click on empty space did not copy")
	}
}

func TestEditExistingMark(t *testing.T) {
	s, tt, _ := editScreen(t)
	e := s.round.editor
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 650, Y: 380})
	tt.Release(ui.Point{X: 650, Y: 380})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("箭头")
	tt.HoldModifiers(ui.Shift)
	tt.Press(ui.Point{X: 140, Y: 130}, ui.Shift)
	tt.MoveTo(ui.Point{X: 245, Y: 144})
	tt.Release(ui.Point{X: 245, Y: 144})
	tt.HoldModifiers(0)
	if len(e.marks) != 1 || e.marks[0].points[1].Y != 195 {
		t.Fatal(e.marks)
	}
	first := e.marks[0]
	tt.ClickAt(ui.Point{X: 190, Y: 130})
	click("蓝色")
	click("粗")
	if e.marks[0].ink != style.Hex(inks[3]) || e.marks[0].width != e.scale(7) {
		t.Fatal(e.marks)
	}
	tt.Command("undo")
	tt.Command("undo")
	if e.marks[0].ink != first.ink || e.marks[0].width != first.width {
		t.Fatal(e.marks)
	}
	click("椭圆")
	tt.HoldModifiers(ui.Shift)
	tt.Press(ui.Point{X: 200, Y: 200}, ui.Shift)
	tt.MoveTo(ui.Point{X: 380, Y: 320})
	tt.Release(ui.Point{X: 380, Y: 320})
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
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 650, Y: 380})
	tt.Release(ui.Point{X: 650, Y: 380})
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 140, Y: 130})
	tt.Type("原文")
	tt.Key(0, ui.KeyEnter)
	e := s.round.editor
	for _, accept := range []bool{false, true} {
		tt.Advance(time.Second)
		tt.ClickAt(ui.Point{X: 150, Y: 137})
		tt.PressButton(ui.Point{X: 150, Y: 137}, 0, 2)
		tt.Release(ui.Point{X: 150, Y: 137})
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
		if e.tool != textTool || len(e.marks) != 1 || !accept && e.marks[0].text != "原文" {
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
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 650, Y: 380})
	tt.Release(ui.Point{X: 650, Y: 380})
	for _, p := range []struct {
		x, y float32
		want style.CursorShape
	}{{100, 90, style.CursorResizeNWSE}, {100, 200, style.CursorResizeEW}, {370, 380, style.CursorResizeNS}, {300, 300, style.CursorDefault}, {55, 55, style.CursorCrosshair}} {
		tt.MoveTo(ui.Point{X: p.x, Y: p.y})
		if tt.Cursor() != p.want {
			t.Fatalf("cursor at %v: %v", p, tt.Cursor())
		}
	}
	tt.Press(ui.Point{X: 300, Y: 300}, 0)
	tt.MoveTo(ui.Point{X: 340, Y: 310})
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: 340, Y: 310})
	if s.round.editor.box != image.Rect(150, 135, 975, 570) {
		t.Fatal(s.round.editor.box)
	}
	tt.Key(ui.Super, ui.KeyA)
	if s.round.editor.box != s.round.frame.image.Bounds() {
		t.Fatal(s.round.editor.box)
	}
	tt.KeyPress(0, ui.KeySpace)
	if _, ok := tt.Find("复制"); ok {
		t.Fatal("tools obscure preview")
	}
	tt.KeyRelease(0, ui.KeySpace)
	if _, ok := tt.Find("复制"); !ok {
		t.Fatal("tools missing")
	}
}

func TestClippedMarkStaysPut(t *testing.T) {
	// Clicking a mark after recropping used to move it to fit the new crop.
	s, tt, _ := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 650, Y: 380})
	tt.Release(ui.Point{X: 650, Y: 380})
	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 140, Y: 130}, 0)
	tt.MoveTo(ui.Point{X: 350, Y: 130})
	tt.Release(ui.Point{X: 350, Y: 130})
	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 100, Y: 170}, 0)
	tt.MoveTo(ui.Point{X: 220, Y: 170})
	tt.Release(ui.Point{X: 220, Y: 170})
	tt.ClickAt(ui.Point{X: 270, Y: 130})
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
	tt.Press(ui.Point{X: 80, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 770, Y: 500})
	tt.Release(ui.Point{X: 770, Y: 500})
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
	tt.Press(ui.Point{X: 80, Y: 270}, 0)
	tt.MoveTo(ui.Point{X: 730, Y: 595})
	tt.Release(ui.Point{X: 730, Y: 595})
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
	tt.Press(ui.Point{X: 150, Y: 410}, 0)
	tt.MoveTo(ui.Point{X: 350, Y: 380})
	tt.Release(ui.Point{X: 350, Y: 380})
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
}

// Drawing and dragging used to dismiss and rebuild the toolbar on every stroke.
func TestToolbarStaysVisibleDuringGestures(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 650, Y: 380})
	if _, ok := tt.Find("复制"); ok {
		t.Fatal("tools appeared before the first crop was complete")
	}
	tt.Release(ui.Point{X: 650, Y: 380})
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
	tt.Press(ui.Point{X: 200, Y: 200}, 0)
	check()
	x, y := copyButton.X+copyButton.W/2, copyButton.Y+copyButton.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	check()
	if _, ok := tt.Find("粗"); !ok {
		t.Fatal("brush palette disappeared")
	}
	tt.Release(ui.Point{X: x, Y: y})
	if len(*out) != 0 || len(s.round.editor.marks) != 1 {
		t.Fatal("release over the toolbar triggered a command or lost the stroke")
	}
	// With undo already enabled, a second stroke can reuse the same controls.
	// They must ignore the release and accept the next click.
	tt.Press(ui.Point{X: 220, Y: 260}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Release(ui.Point{X: x, Y: y})
	if len(*out) != 0 || len(s.round.editor.marks) != 2 {
		t.Fatal("second stroke triggered copy or was lost")
	}
	if err := tt.Click("撤销"); err != nil || len(s.round.editor.marks) != 1 {
		t.Fatalf("could not undo the second stroke: %v", err)
	}
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 200, Y: 200}, 0)
	tt.MoveTo(ui.Point{X: 190, Y: 200})
	check()
	tt.Release(ui.Point{X: 190, Y: 200})
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.MoveTo(ui.Point{X: 60, Y: 50})
	check()
	tt.Release(ui.Point{X: 60, Y: 50})
	tt.Press(ui.Point{X: 150, Y: 300}, 0)
	tt.MoveTo(ui.Point{X: 180, Y: 400})
	check()
	tt.Release(ui.Point{X: 180, Y: 400})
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
	tt.ClickAt(ui.Point{X: 140, Y: 160})
	tt.Type("第一")
	click("蓝色")
	tt.Type("行")
	click("画笔")
	e := s.round.editor
	if len(e.marks) != 1 || e.marks[0].text != "第一行" || e.marks[0].ink != style.Hex(inks[3]) || e.draft != nil || e.tool != pen {
		t.Fatal("lost draft or focus on tool change", e.marks)
	}
	click("文字")
	tt.ClickAt(ui.Point{X: 620, Y: 530})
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
	tt.ClickAt(ui.Point{X: 120, Y: 100})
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

// A hollow outline drawn last could intercept attempts to edit the text inside it.
func TestSelectAcrossAnnotations(t *testing.T) {
	for _, name := range []string{"矩形", "椭圆"} {
		t.Run(name, func(t *testing.T) {
			s, tt, out := editScreen(t)
			tt.Press(ui.Point{X: 100, Y: 90}, 0)
			tt.Release(ui.Point{X: 650, Y: 380})
			e := s.round.editor
			crop := e.box
			if err := tt.Click("文字"); err != nil {
				t.Fatal(err)
			}
			tt.ClickAt(ui.Point{X: 240, Y: 190})
			tt.Type("原文")
			tt.Key(0, ui.KeyEnter)
			tt.MoveTo(ui.Point{X: 520, Y: 300})
			if tt.Cursor() != style.CursorText || e.selected != 0 {
				t.Fatal("text tool did not stay active")
			}
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Press(ui.Point{X: 160, Y: 120}, 0)
			tt.Release(ui.Point{X: 360, Y: 280})
			frame := e.marks[1].bounds()
			tt.ClickAt(ui.Point{X: 248, Y: 198})
			tt.PressButton(ui.Point{X: 248, Y: 198}, 0, 2)
			tt.Release(ui.Point{X: 248, Y: 198})
			if e.draft == nil || e.selected != 0 {
				t.Fatal("could not edit the enclosed text directly")
			}
			tt.Command("selectAll")
			tt.Type("新文字")
			// One gesture should finish typing and move the surrounding shape.
			tt.Press(ui.Point{X: 260, Y: 120}, 0)
			tt.MoveTo(ui.Point{X: 320, Y: 140})
			tt.Release(ui.Point{X: 320, Y: 140})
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
			tt.Press(ui.Point{X: 248, Y: 198}, 0)
			tt.Release(ui.Point{X: 490, Y: 200})
			if e.marks[0].bounds() != text.Add(image.Pt(363, 3)) || e.marks[1].bounds() != frame {
				t.Fatal("dragging enclosed text moved the surrounding shape", e.marks)
			}
		})
	}
}

// Selecting an existing mark should change the palette without silently
// switching the tool that will handle the next press on empty space.
func TestToolbarSeparatesToolAndSelection(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 90}, 0)
	tt.Release(ui.Point{X: 650, Y: 380})
	if err := tt.Click("矩形"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 140, Y: 120}, 0)
	tt.Release(ui.Point{X: 280, Y: 200})
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 350, Y: 170})
	tt.Type("标注")
	tt.Key(0, ui.KeyEnter)
	check := func(want string) {
		t.Helper()
		for _, label := range []string{"矩形", "文字"} {
			button, ok := tt.AccessNamed(label)
			if !ok || button.Checked != (label == want) {
				t.Fatalf("expected %s active, got %s checked=%v, found=%v", want, label, button.Checked, ok)
			}
		}
	}
	check("文字")
	tt.ClickAt(ui.Point{X: 180, Y: 120})
	check("文字")
	if err := tt.Click("蓝色"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 356, Y: 176})
	check("文字")
	if err := tt.Click("20"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 180, Y: 120})
	check("")
	tt.ClickAt(ui.Point{X: 540, Y: 310})
	check("")
	e := s.round.editor
	if len(e.marks) != 2 || e.marks[0].ink != style.Hex(inks[3]) || e.marks[1].width != e.scale(20) || e.draft != nil {
		t.Fatal("selection switched drawing mode or restyled the wrong mark", e.marks)
	}
}
