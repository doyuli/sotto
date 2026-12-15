package bubble

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/platform"
)

const reuseHelper = "SOTTO_BUBBLE_REUSE_HELPER"

func TestReusedOCRBubbleFirstFrame(t *testing.T) {
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 for native bubble presentation")
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.Env = append(cmd.Environ(), reuseHelper+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reusing the OCR bubble: %v (deadline: %v)\n%s", err, ctx.Err(), out)
	}
}

// AppKit needs the process's initial thread. Keep the native loop in a child.
func TestMain(m *testing.M) {
	if os.Getenv("SOTTO_DESKTOP") != "1" || os.Getenv(reuseHelper) != "1" {
		os.Exit(m.Run())
	}
	platform.Init()
	var quitting atomic.Bool
	var failure error
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		cfg := config.Default()
		cfg.Translation.Bubble.AutoHide = false
		manager := NewManager(quitting.Load, Actions{})
		b := manager.createTransient(cfg)
		// AppKit used to expose the previous result scaled to the new opening
		// height before the recognition banner reached the window.
		b.win.OnShow(func() {
			if b.generation > 1 && b.win.Opacity() != 0 {
				failure = fmt.Errorf("previous frame visible on opening session %d", b.generation)
			}
		})
		measured := b.view.actions.onHeightMeasured
		done := make(chan string, 1)
		var reported string
		b.view.actions.onHeightMeasured = func(h bubbleHeightMeasurement) {
			session := b.view.sessionID
			measured(h)
			b.win.Update(func() {
				if session != reported && b.view.sessionID == session && b.win.IsVisible() && b.win.Opacity() == 1 {
					reported = session
					done <- session
				}
			})
		}
		go func() {
			defer func() { quitting.Store(true); mygo.App.Quit() }()
			waitForFrame := func(shown Shown) {
				for session := range done {
					if session == shown.ReqID {
						break
					}
				}
				manager.HideTransient()
			}
			waitForFrame(manager.ShowTask(cfg, "ocr", strings.Repeat("Previous result ", 40), nil, TaskStatus{}, nil, nil))
			waitForFrame(manager.ShowTask(cfg, "ocr", "", nil, TaskStatus{Phase: "recognizing"}, nil, nil))
			waitForFrame(manager.ShowTask(cfg, TriggerOCRText, "", nil, TaskStatus{Phase: "recognizing", Focus: true}, nil, nil))
		}()
	})
	if err := mygo.App.Run(); err != nil {
		failure = err
	}
	if failure != nil {
		fmt.Fprintln(os.Stderr, failure)
		os.Exit(1)
	}
	os.Exit(0)
}
