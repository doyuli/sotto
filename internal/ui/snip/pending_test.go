package snip

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func waitingScreen(t *testing.T, edit bool) (*snipScreen, *ui.Tester, *snapshotFrame, *[]*Rect) {
	t.Helper()
	s, _, out := editScreen(t)
	frame := s.round.frame
	s.round.frame = nil
	if !edit {
		s.round.editor = nil
	}
	s.round.pending = &pendingGesture{}
	return s, ui.NewTester(s.view, 800, 600), frame, out
}

func TestPendingDragBeforeSnapshot(t *testing.T) {
	// A fast drag must survive both a blocked snapshot and the change of view.
	for _, tc := range []struct {
		name          string
		release, edit bool
	}{
		{"editor", true, true}, {"in flight", false, true}, {"OCR", true, false}, {"OCR in flight", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tt, frame, out := waitingScreen(t, tc.edit)
			if tt.Image().RGBAAt(15, 30).A == 0 {
				t.Fatal("no mask while capture is blocked")
			}
			tt.Press(ui.Point{X: 50, Y: 80}, 0)
			tt.MoveTo(ui.Point{X: 150, Y: 200})
			if tc.release {
				tt.Release(ui.Point{X: 190, Y: 240})
			}
			if len(*out) != 0 {
				t.Fatal("submitted before pixels arrived")
			}
			s.attachFrame(frame)
			tt.Frame()
			if !tc.release {
				tt.Release(ui.Point{X: 190, Y: 240})
			}
			if tc.edit {
				if s.round.editor.box != image.Rect(75, 120, 285, 360) {
					t.Fatal(s.round.editor.box)
				}
				tt.Key(0, ui.KeyEnter)
			}
			if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{50, 80, 140, 160}) {
				t.Fatalf("lost selection: %v", *out)
			}
		})
	}
}

// Moving back to the origin before capture completed turned a drag into
// a click, allowing Enter to copy the whole window under the pointer.
func TestPendingDragBackToOrigin(t *testing.T) {
	s, tt, frame, out := waitingScreen(t, true)
	frame.windows = []image.Rectangle{image.Rect(-800, 0, 0, 600)}
	start := ui.Point{X: 100, Y: 100}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: 360, Y: 200})
	tt.MoveTo(start)
	tt.Release(start)
	tt.Key(0, ui.KeyEnter)
	s.attachFrame(frame)
	if len(*out) != 0 || !s.round.editor.box.Empty() {
		t.Fatalf("drag snapped to %v, submissions %d", s.round.editor.box, len(*out))
	}
}

// Equal excursions in DIPs can cross the click threshold in only one
// direction after pixel rounding or snapping to the last display edge.
func TestPendingWindowSnapThreshold(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		scale                float32
		vertical             bool
		start, first, second float32
		snap                 bool
	}{
		{"right edge", 1, false, 796, 793, 799, false},
		{"bottom edge", 2, true, 596.5, 593.5, 599.5, false},
		{"fractional left", 1.5, false, 100, 103.5, 96.5, false},
		{"fractional up", 1.5, true, 100, 103.5, 96.5, false},
		{"click with jitter", 1, false, 795, 792, 798, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tt, frame, out := waitingScreen(t, true)
			defer tt.Close()
			img := image.NewRGBA(image.Rect(0, 0, int(800*tc.scale), int(600*tc.scale)))
			frame.image, frame.bitmap = img, ui.NewBitmap(img)
			frame.windows = []image.Rectangle{image.Rect(-800, 0, 0, 600)}
			point := func(pos float32) ui.Point {
				if tc.vertical {
					return ui.Point{X: 100, Y: pos}
				}
				return ui.Point{X: pos, Y: 100}
			}
			tt.Press(point(tc.start), 0)
			tt.MoveTo(point(tc.first))
			tt.MoveTo(point(tc.second))
			tt.MoveTo(point(tc.start))
			tt.Release(point(tc.start))
			tt.Key(0, ui.KeyEnter)
			s.attachFrame(frame)
			box := s.round.editor.box
			if tc.snap {
				if len(*out) != 1 || box != img.Bounds() {
					t.Fatalf("click lost window selection: %v, submissions %d", box, len(*out))
				}
			} else if len(*out) != 0 || !box.Empty() {
				t.Fatalf("drag snapped to %v, submissions %d", box, len(*out))
			}
		})
	}
}

// After a fast crop, C used the release point instead of the pixel under
// the pointer when the shortcut was pressed.
func TestPendingColorAfterCrop(t *testing.T) {
	s, tt, frame, out := waitingScreen(t, true)
	frame.image.(*image.RGBA).SetRGBA(301, 226, color.RGBA{R: 255, A: 255})
	tt.Press(ui.Point{X: 80, Y: 60}, 0)
	tt.Release(ui.Point{X: 300, Y: 200})
	tt.MoveTo(ui.Point{X: 201, Y: 151})
	tt.Key(0, ui.KeyC)
	tt.MoveTo(ui.Point{X: 240, Y: 180})
	s.attachFrame(frame)
	e := s.round.editor
	if len(*out) != 1 || e.action != "color" || e.colorAt(frame) != "#FF0000" {
		t.Fatalf("action %q sampled %s at %v", e.action, e.colorAt(frame), e.cursor)
	}
}

func TestPendingCancel(t *testing.T) {
	s, tt, _, out := waitingScreen(t, true)
	tt.Press(ui.Point{X: 50, Y: 80}, 0)
	tt.MoveTo(ui.Point{X: 150, Y: 200})
	tt.Key(0, ui.KeyEscape)
	if len(*out) != 1 || (*out)[0] != nil {
		t.Fatal("pending Escape did not cancel")
	}
	s.clearRound()
	tt.Release(ui.Point{X: 190, Y: 240})
	if len(*out) != 1 {
		t.Fatal("stale release submitted a second time")
	}
}

func TestToolbarStyleSelection(t *testing.T) {
	// Choosing an explicit swatch and weight must affect the next annotation.
	s, tt, _ := editScreen(t)
	tt.Press(ui.Point{X: 60, Y: 50}, 0)
	tt.MoveTo(ui.Point{X: 700, Y: 360})
	tt.Release(ui.Point{X: 700, Y: 360})
	for _, label := range []string{"矩形", "绿色", "粗"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Press(ui.Point{X: 120, Y: 120}, 0)
	tt.MoveTo(ui.Point{X: 230, Y: 230})
	tt.Release(ui.Point{X: 230, Y: 230})
	e := s.round.editor
	if len(e.marks) != 1 || e.marks[0].ink != style.Hex(inks[2]) || e.marks[0].width != e.scale(widths[2]) {
		t.Fatal(e.marks)
	}
}

// A single pending key slot lost Select All as soon as the user chose an output.
func TestPendingFullDisplayOutput(t *testing.T) {
	for _, action := range []string{"copy", "save", "pin"} {
		t.Run(action, func(t *testing.T) {
			s, tt, frame, out := waitingScreen(t, true)
			m := joinEditScreens(s)
			switch action {
			case "copy":
				tt.Command("selectAll")
				tt.Command("copy")
			case "save":
				tt.Key(ui.Ctrl, ui.KeyA)
				tt.Key(ui.Ctrl, ui.KeyS)
			case "pin":
				tt.Key(ui.Super, ui.KeyA)
				m.PinSelection()
			}
			s.attachFrame(frame)
			if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{0, 0, 800, 600}) || s.round.editor.action != action {
				t.Fatalf("pending %s: %v, action %q", action, *out, s.round.editor.action)
			}
		})
	}
}

// Editor shortcuts on a pending direct OCR capture must never block the drag.
func TestPendingOCRIgnoresEditorCommands(t *testing.T) {
	s, tt, frame, out := waitingScreen(t, false)
	tt.Command("selectAll")
	tt.Command("copy")
	tt.Press(ui.Point{X: 70, Y: 80}, 0)
	tt.Release(ui.Point{X: 270, Y: 200})
	s.attachFrame(frame)
	if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{70, 80, 200, 120}) {
		t.Fatalf("lost direct OCR crop: %v", *out)
	}
}
