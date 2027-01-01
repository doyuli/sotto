package bubble

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
)

func TestBubbleOpeningPosition(t *testing.T) {
	work := mygo.Rectangle{X: -1600, Y: 30, Width: 1600, Height: 1000}
	displays := []mygo.Display{{ID: 1, Bounds: work, WorkArea: work}}
	anchor := Anchor{Source: mygo.Rectangle{X: -1250, Y: 130, Width: 50, Height: 20}, Cursor: mygo.Point{X: -700, Y: 250}}
	for _, tc := range []struct {
		mode, trigger string
		x, y          int
	}{
		{config.BubblePositionAuto, "input", -1040, 280},
		{config.BubblePositionAuto, "selection", -1184, 166},
		{config.BubblePositionAuto, "ocr", -1234, 166},
		{config.BubblePositionMouse, "input", -684, 266},
		{config.BubblePositionMouse, "selection", -684, 266},
		{config.BubblePositionMouse, TriggerOCRText, -684, 266},
		{config.BubblePositionLast, "input", -1040, 280},
		{config.BubblePositionLast, "selection", -1184, 166},
		{config.BubblePositionCenter, "input", -1040, 410},
		{config.BubblePositionCenter, "ocr", -1040, 410},
	} {
		p := anchor.placement(tc.mode, tc.trigger, displays, nil, 480)
		if x, y := p.position(480, 240); x != tc.x || y != tc.y {
			t.Errorf("%s/%s opened at %d,%d, want %d,%d", tc.mode, tc.trigger, x, y, tc.x, tc.y)
		}
	}
}

func TestBubbleAtSharedDisplayEdges(t *testing.T) {
	// The source ends exactly on two screen boundaries. Only mouse mode
	// should follow the pointer onto the right-hand display.
	left := mygo.Rectangle{X: -1200, Width: 1200, Height: 900}
	right := mygo.Rectangle{Width: 1200, Height: 900}
	below := mygo.Rectangle{X: -1200, Y: 900, Width: 1200, Height: 900}
	displays := []mygo.Display{
		{ID: 1, Bounds: left, WorkArea: left},
		{ID: 2, Bounds: right, WorkArea: right},
		{ID: 3, Bounds: below, WorkArea: below},
	}
	a := Anchor{Source: mygo.Rectangle{X: -200, Y: 850, Width: 200, Height: 50}, Cursor: mygo.Point{X: 0, Y: 880}}
	for _, tc := range []struct {
		mode, trigger string
		want          int64
	}{
		{config.BubblePositionAuto, "selection", 1},
		{config.BubblePositionAuto, "ocr", 1},
		{config.BubblePositionCenter, "selection", 1},
		{config.BubblePositionCenter, "input", 2},
		{config.BubblePositionMouse, "ocr", 2},
		{config.BubblePositionLast, "selection", 1},
	} {
		p := a.placement(tc.mode, tc.trigger, displays, nil, bubbleWidth)
		if p.displayID != tc.want {
			t.Errorf("%s/%s: display %d, want %d", tc.mode, tc.trigger, p.displayID, tc.want)
		}
	}
}

func TestCenteredBubbleKeepsReadingPosition(t *testing.T) {
	work := mygo.Rectangle{X: 100, Y: 40, Width: 1400, Height: 1000}
	p := newBubblePlacement(mygo.Display{WorkArea: work}, mygo.Point{}, screenCenter, 480)
	frame := fitBubbleFrame(mygo.Rectangle{Width: 480, Height: 320}, work, &p, false)
	if frame.X != 560 || frame.Y != 380 {
		t.Fatalf("first result not centered: %+v", frame)
	}
	frame.Height = 720
	if grown := fitBubbleFrame(frame, work, &p, true); grown.Y != frame.Y || grown.Y+grown.Height > work.Y+work.Height {
		t.Fatalf("stream moved reading position or overflowed: %+v", grown)
	}
}

func TestRememberedBubbleRestoresOnAvailableDisplay(t *testing.T) {
	primary := mygo.Display{ID: 1, WorkArea: mygo.Rectangle{Y: 40, Width: 1024, Height: 700}}
	secondary := mygo.Display{ID: 2, Label: "External", WorkArea: mygo.Rectangle{X: -1600, Y: -100, Width: 1600, Height: 1000}}
	var memory positionMemory
	memory.record(secondary, mygo.Rectangle{X: -600, Y: 100, Width: 480, Height: 200})
	last := memory.last.Load()
	// The original screen moved and the taskbar changed while Sotto was closed.
	secondary.ID = 3
	secondary.WorkArea.X, secondary.WorkArea.Y = 1024, 20
	p := last.placement([]mygo.Display{primary, secondary}, primary, 480)
	if x, y := p.position(480, 200); x != 2024 || y != 220 {
		t.Fatalf("restored position = %d,%d", x, y)
	}
	p = last.placement([]mygo.Display{primary}, primary, 480)
	if x, y := p.position(480, 600); x != 532 || y != 128 {
		t.Fatalf("unplugged display fallback = %d,%d", x, y)
	}
	other := mygo.Display{ID: 4, Label: secondary.Label, WorkArea: mygo.Rectangle{X: 3000, Width: 1400, Height: 900}}
	p = last.placement([]mygo.Display{primary, secondary, other}, primary, 480)
	if p.displayID != primary.ID {
		t.Fatalf("ambiguous monitor name restored on display %d", p.displayID)
	}
	// Clamping a tall result must not overwrite the original location.
	p = memory.last.Load().placement([]mygo.Display{primary, secondary}, primary, 480)
	if x, y := p.position(480, 200); x != 2024 || y != 220 {
		t.Fatalf("lost saved offset on reconnect: %d,%d", x, y)
	}
}

func TestBubblePositionWritesOnlyLatestDrag(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var saved []savedPosition
		memory := positionMemory{save: func(pos savedPosition) error {
			saved = append(saved, pos)
			return nil
		}}
		display := mygo.Display{ID: 2}
		for x := 100; x <= 150; x++ {
			memory.record(display, mygo.Rectangle{X: x, Y: 100})
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(saved) != 1 || saved[0].Offset.X != 150 {
			t.Fatalf("drag writes = %+v", saved)
		}
		// A drag back to the same location should not rewrite preferences.
		memory.record(display, mygo.Rectangle{X: 180, Y: 100})
		memory.record(display, mygo.Rectangle{X: 150, Y: 100})
		time.Sleep(time.Second)
		synctest.Wait()
		memory.record(display, mygo.Rectangle{X: 200, Y: 100})
		memory.flush() // quit before the timer fires
		time.Sleep(time.Second)
		synctest.Wait()
		if len(saved) != 2 || saved[1].Offset.X != 200 {
			t.Fatalf("quit writes = %+v", saved)
		}
	})
}
