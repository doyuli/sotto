//go:build windows || darwin

package app

import (
	"fmt"
	"os"
	"testing"

	"github.com/egoist/mygo"

	"sotto/internal/platform"
)

func runSelectionButtonProbe() {
	// Run the real panel on the helper process's initial thread.
	platform.Init()
	status := 1
	mygo.App.WhenReady(func() {
		defer mygo.App.Quit()
		var a application
		work := mygo.Screen.PrimaryDisplay().WorkArea
		for _, point := range []mygo.Point{
			{X: work.X + work.Width/3, Y: work.Y + work.Height/3},
			{X: work.X + 2*work.Width/3, Y: work.Y + 2*work.Height/3},
		} {
			a.showSelectionButton(point, nil, []string{"translate", "copy"})
			w := a.selectionButton.win
			if w == nil || !w.IsVisible() {
				fmt.Fprintln(os.Stderr, "selection button did not appear")
				return
			}
			// A nonactivating toolbar must reject even explicit focus on reuse.
			w.Focus()
			if w.IsFocused() {
				fmt.Fprintln(os.Stderr, "selection toolbar took keyboard focus")
				return
			}
			want := selectionButtonPosition(point, work, 2*selectionButtonSize)
			if x, y := w.Position(); x != want.X || y != want.Y {
				fmt.Fprintf(os.Stderr, "selection button appeared at (%d, %d), want %+v\n", x, y, want)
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
	desktopProbe(t, selectionButtonDesktopHelper)
}
