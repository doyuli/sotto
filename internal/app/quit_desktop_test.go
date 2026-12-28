//go:build windows || darwin

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/platform"
	"sotto/internal/ui/bubble"
)

const (
	selectionButtonDesktopHelper = "SOTTO_SELECTION_BUTTON_DESKTOP_HELPER"
	quitDesktopHelper            = "SOTTO_QUIT_DESKTOP_HELPER"
)

func runDesktopProbe() {
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		return
	}
	switch {
	case os.Getenv(selectionButtonDesktopHelper) == "1":
		runSelectionButtonProbe()
	case os.Getenv(quitDesktopHelper) == "1":
		if err := runQuitProbe(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func desktopProbe(t *testing.T, helper string) {
	t.Helper()
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive desktop session")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable)
	cmd.Env = append(cmd.Environ(), helper+"=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", helper, err, output)
	}
}

func TestQuitWithPendingSettings(t *testing.T) {
	// A transient bubble hiding itself on the retry could abort the entire quit.
	desktopProbe(t, quitDesktopHelper)
}

func runQuitProbe() error {
	dir, err := os.MkdirTemp("", "sotto-quit-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	platform.Init()
	a := newApplication()
	a.cfg = config.Default()
	a.cfg.Services = nil
	a.cfg.Translation.Bubble.AutoHide = false
	a.cfgPath = filepath.Join(dir, "settings.json")
	a.bubbles = bubble.NewManager(nil, bubble.Actions{})
	wantSize := a.cfg.Appearance.BodyFontSize + 1

	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { a.prepareQuit(e, mygo.App.Quit) })
	canceled, closed := 0, 0
	release := make(chan struct{})
	mygo.App.OnQuitCanceled(func() {
		canceled++
		if canceled == 1 {
			close(release)
		}
	})
	mygo.App.WhenReady(func() {
		work := mygo.Screen.PrimaryDisplay().WorkArea
		a.showSelectionButton(mygo.Point{X: work.X + 40, Y: work.Y + 40}, nil, []string{"translate"})
		a.selectionButton.win.OnClosed(func() { closed++ })
		mygo.App.OnWindowCreated(func(w *mygo.Window) {
			w.OnClosed(func() { closed++ })
			w.OnShow(func() {
				// Let the first quit reach MyGo with a write still pending.
				// Applying that write in turn requires a live UI thread.
				w.Update(func() {
					a.adjustBodyFontSize(1)
					mygo.App.Quit()
				})
			})
		})
		go func() {
			a.configWriteMu.Lock()
			defer a.configWriteMu.Unlock()
			a.bubbles.ShowTask(a.settings(), "selection", "Sotto", nil,
				bubble.TaskStatus{KeepSourceFocus: true}, nil, nil)
			<-release
		}()
	})
	if err := mygo.App.Run(); err != nil {
		return fmt.Errorf("run quit probe: %w", err)
	}
	if canceled != 1 || closed != 2 {
		return fmt.Errorf("quit canceled %d times, closed %d windows", canceled, closed)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil {
		return fmt.Errorf("reload settings: %w", err)
	}
	if saved.Appearance.BodyFontSize != wantSize {
		return fmt.Errorf("saved size %d, want %d", saved.Appearance.BodyFontSize, wantSize)
	}
	return nil
}
