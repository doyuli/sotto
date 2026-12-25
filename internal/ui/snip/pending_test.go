package snip

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func waitingScreen(t *testing.T) (*snipScreen, *ui.Tester, *snapshotFrame, *[]*Rect) {
	t.Helper()
	s, _, out := editScreen(t)
	frame := s.round.frame
	s.round.frame = nil
	s.round.editor = nil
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
			s, tt, frame, out := waitingScreen(t)
			if tt.Image().RGBAAt(15, 30).A == 0 {
				t.Fatal("no mask while capture is blocked")
			}
			tt.Press(50, 80)
			tt.Move(150, 200)
			if tc.release {
				tt.Release(190, 240)
			}
			if len(*out) != 0 {
				t.Fatal("submitted before pixels arrived")
			}
			s.attachFrame(frame, tc.edit, style{})
			tt.Frame()
			if !tc.release {
				tt.Release(190, 240)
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

func TestPendingCancel(t *testing.T) {
	s, tt, _, out := waitingScreen(t)
	tt.Press(50, 80)
	tt.Move(150, 200)
	tt.Key(0, ui.KeyEscape)
	if len(*out) != 1 || (*out)[0] != nil {
		t.Fatal("pending Escape did not cancel")
	}
	s.clearRound()
	tt.Release(190, 240)
	if len(*out) != 1 {
		t.Fatal("stale release submitted a second time")
	}
}

func TestToolbarStyleSelection(t *testing.T) {
	// Choosing an explicit swatch and weight must affect the next annotation.
	s, tt, _ := editScreen(t)
	tt.Press(60, 50)
	tt.Move(700, 360)
	tt.Release(700, 360)
	for _, label := range []string{"矩形", "绿色", "粗"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Press(120, 120)
	tt.Move(230, 230)
	tt.Release(230, 230)
	e := s.round.editor
	if len(e.marks) != 1 || e.marks[0].ink != ui.Hex(inks[2]) || e.marks[0].width != e.scale(widths[2]) {
		t.Fatal(e.marks)
	}
}
