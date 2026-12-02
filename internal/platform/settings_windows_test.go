package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const settingsDesktopHelper = "SOTTO_SETTINGS_DESKTOP_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv("SOTTO_DESKTOP") != "1" || os.Getenv(settingsDesktopHelper) != "1" {
		os.Exit(m.Run())
	}
	// MyGo runs the real windows on the helper process's initial thread.
	checkErr := errors.New("settings desktop check did not run")
	mygo.App.WhenReady(func() {
		defer mygo.App.Quit()
		checkErr = checkSettingsZOrder()
	})
	runErr := mygo.App.Run()
	if err := errors.Join(runErr, checkErr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestSettingsTopmostTracksFocus(t *testing.T) {
	// A persistent bubble used to cover the settings window even while settings had focus.
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive Windows desktop session")
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.Env = append(cmd.Environ(), settingsDesktopHelper+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("settings window layering: %v\n%s", err, out)
	}
}

func checkSettingsZOrder() error {
	content := ui.View(func(c *ui.Context) { ui.Text(c, "Window layering test") })
	panel := mygo.NewWindow(mygo.WindowOptions{Title: "Bubble", Content: content, Hidden: true, Panel: true})
	settings := mygo.NewWindow(SettingsWindow(mygo.WindowOptions{Title: "Settings", Content: content, Hidden: true}))
	ConfigureSettingsWindowZOrder(settings)
	panel.Show()
	settings.Show()
	if !settings.IsFocused() || !settings.IsAlwaysOnTop() {
		return errors.New("settings must acquire focus and enter the topmost group on first show")
	}
	panel.Focus()
	if !panel.IsFocused() || !panel.IsAlwaysOnTop() || !settings.IsVisible() || settings.IsAlwaysOnTop() {
		return errors.New("settings must stay open at normal window level when focus returns to the bubble")
	}
	settings.Focus()
	if !settings.IsFocused() || !settings.IsAlwaysOnTop() || !panel.IsVisible() {
		return errors.New("refocusing settings must raise it without hiding the bubble")
	}
	return nil
}
