//go:build darwin || windows

package snip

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

const snipQuitHelper = "SOTTO_SNIP_QUIT_HELPER"

func TestSnipCloseAndQuit(t *testing.T) {
	// Treating an app quit as a user cancellation would veto the whole quit.
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive desktop session")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(cmd.Environ(), snipQuitHelper+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("closing screenshot panels: %v (deadline: %v)\n%s", err, ctx.Err(), out)
	}
}

// Run the native loop on the child process's initial thread. Construct
// pending panels directly so the test never starts a desktop capture.
func TestMain(m *testing.M) {
	if os.Getenv("SOTTO_DESKTOP") != "1" || os.Getenv(snipQuitHelper) != "1" {
		os.Exit(m.Run())
	}
	platform.Init()
	var failure error
	closed := 0
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnQuitCanceled(func() {
		fmt.Fprintln(os.Stderr, "pending screenshot panel canceled app quit")
		mygo.App.Exit(1)
	})
	mygo.App.WhenReady(func() {
		d := mygo.Screen.PrimaryDisplay()
		for i := range 2 {
			task := new(testGate).Begin()
			manager := &Manager{task: task}
			r := &snipRound{task: task, content: d.Bounds, pending: &pendingGesture{}}
			screen, err := manager.newScreen(d, r)
			if err != nil {
				failure = err
				break
			}
			manager.screens = map[int64]*snipScreen{d.ID: screen}
			screen.win.OnClosed(func() { closed++ })
			if i == 0 {
				screen.win.Close()
				if task.Valid() {
					failure = fmt.Errorf("closing the panel left the selection active")
				}
			}
		}
		mygo.App.Quit()
	})
	if err := mygo.App.Run(); err != nil {
		failure = err
	}
	if failure != nil || closed != 2 {
		fmt.Fprintf(os.Stderr, "closed=%d error=%v\n", closed, failure)
		os.Exit(1)
	}
	os.Exit(0)
}
