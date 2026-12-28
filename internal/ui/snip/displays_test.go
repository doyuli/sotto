package snip

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func joinEditScreens(screens ...*snipScreen) *Manager {
	m := &Manager{task: screens[0].round.task, screens: make(map[int64]*snipScreen)}
	for i, screen := range screens {
		screen.manager = m
		screen.round.task = m.task
		m.screens[int64(i+1)] = screen
	}
	return m
}

// Independent panels used to allow two live crops. Even input delivered
// before the second panel repaints must respect the first selection.
func TestSingleDisplaySelection(t *testing.T) {
	a, first, out := editScreen(t)
	b, second, other := editScreen(t)
	m := joinEditScreens(a, b)
	b.round.frame.windows = []image.Rectangle{image.Rect(-750, 50, -200, 350)}
	second.MoveTo(ui.Point{X: 180, Y: 120})
	if b.round.editor.hover.Empty() {
		t.Fatal("other display was blocked before selection")
	}
	preview := second.Image().RGBAAt(230, 150)
	first.Press(ui.Point{X: 80, Y: 100}, 0)
	first.Release(ui.Point{X: 500, Y: 350})
	second.Press(ui.Point{X: 100, Y: 100}, 0)
	second.MoveTo(ui.Point{X: 300, Y: 300})
	second.Release(ui.Point{X: 300, Y: 300})
	second.ClickAt(ui.Point{X: 180, Y: 120})
	second.Command("selectAll")
	second.Key(0, ui.KeyC)
	second.Key(0, ui.KeyEnter)
	if !b.round.editor.box.Empty() || len(*other) != 0 || second.Cursor() != s.CursorDefault {
		t.Fatal("other display accepted input", b.round.editor.box, *other, second.Cursor())
	}
	if _, ok := second.Find("复制"); ok || second.Image().RGBAAt(230, 150) == preview {
		t.Fatal("the other display still shows selection controls or a window preview")
	}
	// Moving the original crop and pinning it must still use its own coordinates.
	first.Press(ui.Point{X: 220, Y: 200}, 0)
	first.Release(ui.Point{X: 240, Y: 210})
	m.PinSelection()
	if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{100, 110, 420, 250}) || a.round.editor.action != "pin" {
		t.Fatal("lost the first display's crop", *out, a.round.editor.box)
	}
}

// A click on empty space or a canceled initial drag must not reserve a display.
func TestReleaseUnfinishedDisplaySelection(t *testing.T) {
	a, first, out := editScreen(t)
	b, second, other := editScreen(t)
	joinEditScreens(a, b)
	first.ClickAt(ui.Point{X: 180, Y: 120})
	second.Press(ui.Point{X: 100, Y: 100}, 0)
	second.MoveTo(ui.Point{X: 250, Y: 250})
	second.Key(0, ui.KeyEscape)
	second.Release(ui.Point{X: 250, Y: 250})
	if len(*other) != 0 || !b.round.editor.box.Empty() {
		t.Fatal("canceled drag submitted a capture")
	}
	first.Command("selectAll")
	second.Press(ui.Point{X: 100, Y: 120}, 0)
	second.Release(ui.Point{X: 300, Y: 250})
	if a.round.editor.box != a.round.frame.image.Bounds() || !b.round.editor.box.Empty() {
		t.Fatal("full-display selection did not reserve the display")
	}
	second.Key(0, ui.KeyEscape)
	if len(*out) != 1 || (*out)[0] != nil {
		t.Fatal("Escape on another display did not cancel the capture")
	}
}

// The order in which snapshots arrive must not decide which gesture wins.
func TestPendingDisplaySelection(t *testing.T) {
	for _, full := range []bool{false, true} {
		a, first, frame, out := waitingScreen(t, true)
		b, second, otherFrame, other := waitingScreen(t, true)
		m := joinEditScreens(a, b)
		if full {
			first.Command("selectAll")
		} else {
			first.Press(ui.Point{X: 80, Y: 100}, 0)
			first.Release(ui.Point{X: 500, Y: 350})
		}
		second.Press(ui.Point{X: 100, Y: 100}, 0)
		second.Release(ui.Point{X: 300, Y: 300})
		second.Command("selectAll")
		second.Command("copy")
		m.PinSelection()
		b.attachFrame(otherFrame)
		a.attachFrame(frame)
		want := Rect{80, 100, 420, 250}
		if full {
			want = Rect{0, 0, 800, 600}
		}
		if len(*other) != 0 || !b.round.editor.box.Empty() || len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != want || a.round.editor.action != "pin" {
			t.Fatal("pending gesture crossed displays", *other, *out, a.round.editor.box, b.round.editor.box)
		}
	}
}

// A pending click may miss every window, or its display may have no snapshot.
// Neither case should leave the remaining panels blocked.
func TestPendingDisplayUnavailableOrEmpty(t *testing.T) {
	for _, missing := range []bool{false, true} {
		a, first, frame, _ := waitingScreen(t, true)
		b, second, otherFrame, out := waitingScreen(t, true)
		joinEditScreens(a, b)
		first.ClickAt(ui.Point{X: 220, Y: 170})
		b.attachFrame(otherFrame)
		second.Frame()
		if missing {
			a.clearRound()
		} else {
			a.attachFrame(frame)
		}
		second.Press(ui.Point{X: 100, Y: 120}, 0)
		second.Release(ui.Point{X: 300, Y: 250})
		if b.round.editor.box != image.Rect(150, 180, 450, 375) {
			t.Fatal("unavailable or empty display retained selection", missing)
		}
		if !missing {
			first.PressButton(ui.Point{X: 80, Y: 70}, 1, 1)
			if len(*out) != 1 || (*out)[0] != nil {
				t.Fatal("right-click on the first screen did not cancel the second")
			}
		}
	}
}
