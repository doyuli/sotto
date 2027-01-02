package bubble

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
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
	var failure error
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		cfg := config.Default()
		cfg.Translation.Bubble.AutoHide = false
		source := platform.ForegroundSource()
		manager := NewManager(nil, Actions{})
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
		// A full OCR result should accept shortcuts while the original
		// application stays frontmost, including on a reused panel.
		focused := make(chan struct{}, 1)
		b.win.OnFocus(func() {
			if b.trigger == "ocr" && b.focusSource != 0 && b.win.IsFocused() {
				if platform.ForegroundSource() != source {
					failure = fmt.Errorf("OCR panel activated the application")
				}
				select {
				case focused <- struct{}{}:
				default:
				}
			}
		})
		go func() {
			defer mygo.App.Quit()
			waitForFrame := func(shown Shown) {
				for session := range done {
					if session == shown.ReqID {
						break
					}
				}
			}
			waitForFrame(manager.ShowTask(cfg, "ocr", strings.Repeat("Previous result ", 40), nil, TaskStatus{}, nil, nil))
			manager.HideTransient()
			waitForFrame(manager.ShowTask(cfg, "ocr", "", nil, TaskStatus{Phase: "recognizing", FocusSource: source}, nil, nil))
			<-focused
			manager.HideTransient()
			waitForFrame(manager.ShowTask(cfg, TriggerOCRText, "", nil, TaskStatus{Phase: "recognizing"}, nil, nil))
			manager.HideTransient()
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
