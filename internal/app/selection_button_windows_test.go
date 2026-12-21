package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/platform"
)

const selectionButtonDesktopHelper = "SOTTO_SELECTION_BUTTON_DESKTOP_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv("SOTTO_DESKTOP") != "1" || os.Getenv(selectionButtonDesktopHelper) != "1" {
		os.Exit(m.Run())
	}

	// Run the real panel on the helper process's initial thread.
	platform.Init()
	status := 1
	mygo.App.WhenReady(func() {
		defer mygo.App.Quit()
		var a application
		work := mygo.Screen.PrimaryDisplay().WorkArea
		for i, point := range []mygo.Point{
			{X: work.X + work.Width/3, Y: work.Y + work.Height/3},
			{X: work.X + 2*work.Width/3, Y: work.Y + 2*work.Height/3},
			{X: work.X + work.Width/2, Y: work.Y + work.Height/2},
		} {
			touch := i == 1
			a.showSelectionButton(point, touch, nil)
			w := a.selectionButton.win
			if w == nil || !w.IsVisible() {
				fmt.Fprintln(os.Stderr, "selection button did not appear")
				return
			}
			want := selectionButtonBounds(point, work, touch)
			if got := w.Bounds(); got != want {
				fmt.Fprintf(os.Stderr, "selection button bounds %+v, want %+v\n", got, want)
				return
			}
			a.selectionButton.hide()
		}
		status = 0
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(status)
}

func TestSelectionButtonAppearsAtThePointer(t *testing.T) {
	// DisableMove used to pin the native panel to the desktop origin on every show.
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive Windows desktop session")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable)
	cmd.Env = append(cmd.Environ(), selectionButtonDesktopHelper+"=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("selection button placement: %v\n%s", err, output)
	}
}
