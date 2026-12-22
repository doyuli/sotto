package platform

import "testing"

func TestSelectionToolbarPress(t *testing.T) {
	// A queued Windows click used to resolve its index against the next selection.
	got := ""
	toolbar := SelectionToolbar{Actions: []string{"translate", "copy", "paste"}, Click: func(i int) {
		if i == 1 {
			got = "copy"
		}
	}}
	click := toolbar.bind(toolbar.index(56, 113))
	if click == nil {
		t.Fatal("missed middle button at fractional scale")
	}
	for _, x := range []int{-1, 113} {
		if toolbar.bind(toolbar.index(x, 113)) != nil {
			t.Fatalf("accepted outside click at %d", x)
		}
	}
	toolbar.Click = func(int) { got = "new selection" }
	click()
	if got != "copy" {
		t.Fatalf("dispatched to %q", got)
	}
}
