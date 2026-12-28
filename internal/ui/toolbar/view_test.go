package toolbar

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSelectionButtonClick(t *testing.T) {
	clicks := 0
	v := New()
	v.Show([]string{"translate"}, func(string) { clicks++ })
	tester := ui.NewTester(v.Render, ButtonSize, ButtonSize)
	defer tester.Close()
	tester.Frame()
	// A native theme background would bring back the square around the mark.
	frame := tester.Image()
	if frame.RGBAAt(1, 1).A != 0 || frame.RGBAAt(ButtonSize/2, ButtonSize/2).A == 0 {
		t.Fatal("the mark should be visible on a transparent background")
	}
	if clicks != 0 {
		t.Fatal("showing the button started translation")
	}
	if err := tester.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("click triggered translation %d times", clicks)
	}
}

func TestSelectionToolbarPlayback(t *testing.T) {
	// Stopping speech should remain possible after other actions change its position.
	actions := []string{"translate", "translateReplace", "speak", "copy", "paste"}
	var speaking, waiting bool
	v := New()
	v.Show(actions, func(id string) {
		if id == "speak" {
			speaking = !speaking
			v.SetSpeech(speaking, waiting)
		}
	})
	tt := ui.NewTester(v.Render, float32(ButtonSize*len(actions)), ButtonSize)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("朗读"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("停止朗读"); err != nil {
		t.Fatal(err)
	}
	if speaking {
		t.Fatal("playback did not stop")
	}
	waiting = true
	if err := tt.Click("朗读"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消合成"); err != nil || speaking {
		t.Fatalf("cancel while waiting: %v", err)
	}
}

// A stop press used to restart speech if playback finished before release.
func TestSelectionToolbarSpeechPress(t *testing.T) {
	v := New()
	clicks := 0
	v.Show([]string{"speak"}, func(string) { clicks++ })
	v.SetSpeech(true, false)
	tt := ui.NewTester(v.Render, ButtonSize, ButtonSize)
	defer tt.Close()
	center := ui.Point{X: ButtonSize / 2, Y: ButtonSize / 2}
	tt.Press(center, 0)
	v.SetSpeech(false, false)
	tt.Frame()
	tt.Release(center)
	if clicks != 0 {
		t.Fatal("releasing stop restarted speech")
	}

	// The same request can still be stopped as synthesis turns into playback.
	v.SetSpeech(true, true)
	tt.Frame()
	tt.Press(center, 0)
	v.SetSpeech(true, false)
	tt.Frame()
	tt.Release(center)
	if clicks != 1 {
		t.Fatal("lost the stop press when playback began")
	}
}

// An old press must not activate a different selection under the pointer.
func TestSelectionToolbarPress(t *testing.T) {
	v := New()
	got := ""
	v.Show([]string{"translate", "copy", "paste"}, func(id string) { got = "old " + id })
	tt := ui.NewTester(v.Render, 90, 30)
	defer tt.Close()
	tt.SetScale(1.25)
	center := ui.Point{X: 45, Y: 15}
	tt.PressButton(center, 0, 1)
	v.Clear()
	v.Show([]string{"copy", "translate", "paste"}, func(id string) { got = id })
	tt.Frame()
	tt.ReleaseButton(center, 0)
	if got != "" {
		t.Fatalf("stale press dispatched %q", got)
	}
	tt.ClickAt(center)
	if got != "translate" {
		t.Fatalf("new click dispatched %q", got)
	}
}

// Dragging across actions and releasing must not trigger either command.
func TestSelectionToolbarCrossButtonRelease(t *testing.T) {
	v := New()
	var got []string
	v.Show([]string{"translate", "copy"}, func(id string) { got = append(got, id) })
	tt := ui.NewTester(v.Render, 60, 30)
	defer tt.Close()
	tt.SetScale(1.25)
	start, end := ui.Point{X: 15, Y: 15}, ui.Point{X: 45, Y: 15}
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Release(end)
	if len(got) != 0 {
		t.Fatalf("drag triggered %v", got)
	}
	tt.ClickAt(end)
	if len(got) != 1 || got[0] != "copy" {
		t.Fatalf("next click triggered %v", got)
	}
}

func TestSelectionToolbarSecondaryClick(t *testing.T) {
	// Only a primary click may commit an action against the source selection.
	v := New()
	var actions []string
	v.Show([]string{"translate", "paste"}, func(action string) { actions = append(actions, action) })
	tt := ui.NewTester(v.Render, 60, 30)
	defer tt.Close()
	tt.SetScale(1.5)
	p := ui.Point{X: 45, Y: 15}
	tt.PressButton(p, 1, 1)
	tt.ReleaseButton(p, 1)
	if len(actions) != 0 {
		t.Fatalf("secondary click dispatched %v", actions)
	}
	tt.ClickAt(p)
	if len(actions) != 1 || actions[0] != "paste" {
		t.Fatalf("primary click dispatched %v", actions)
	}
}
