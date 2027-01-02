//go:build e2e && windows

// The smoke test drives the built app the way a user does: hotkeys,
// focus, and blur, through real Win32 calls. It needs a desktop session
// and the production build:
//
//	bun run build:win:x64 -skip-installer
//	CGO_ENABLED=0 go test -tags e2e ./e2e/ -v
//
// What it covers:
//   - the app comes up with all three hotkeys registered
//   - the panel hotkey opens the input bubble, which takes focus and goes away
//     when something else takes it (the "click elsewhere" behavior)
//   - the OCR hotkey opens translucent native screenshot overlays;
//     Escape/right-click cancel and destroy the windows, including after a drag
package e2e

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const appPath = "../build/windows-amd64/Sotto.exe"

// start launches the app and waits for its ready log line, which also
// proves the hotkeys registered.
func start(t *testing.T, cmd *exec.Cmd) uint32 {
	t.Helper()
	out, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = cmd.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", appPath, err)
	}

	// Reap only the process we started, even if startup fails or times out.
	ready := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(ready)
		s := bufio.NewScanner(out)
		for s.Scan() {
			if line := s.Text(); strings.Contains(line, "hotkeys in force") {
				ready <- line
				_, _ = io.Copy(io.Discard, out)
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = out.Close()
		<-done
		_ = cmd.Wait()
	})
	select {
	case line, ok := <-ready:
		if !ok {
			t.Fatal("app exited before reporting ready")
		}
		hotkeys = hotkeysInForce(line)
		if hotkeys["panel"] == "" || hotkeys["ocr"] == "" || hotkeys["selection"] == "" {
			t.Fatalf("hotkeys missing or unparsable in ready line: %s", line)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("app never reported ready")
	}
	return uint32(cmd.Process.Pid)
}

// hotkeys are the accelerators the app under test registered, taken from
// its ready line: the defaults have moved before, and a configured
// combination moves them again, so the taps press what is in force.
var hotkeys map[string]string

// hotkeysInForce parses the ready line's
// "hotkeys in force: map[ocr:… panel:… selection:…]".
func hotkeysInForce(line string) map[string]string {
	out := map[string]string{}
	for _, action := range []string{"panel", "ocr", "selection"} {
		i := strings.Index(line, action+":")
		if i < 0 {
			continue
		}
		rest := line[i+len(action)+1:]
		if j := strings.IndexAny(rest, " ]"); j >= 0 {
			rest = rest[:j]
		}
		out[action] = rest
	}
	return out
}

func waitVisible(t *testing.T, pid uint32, want, requireFocus bool) []uintptr {
	t.Helper()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	for {
		current := visibleHandles(pid)
		if (len(current) != 0) == want && (!requireFocus || foregroundPID() == pid) {
			return current
		}
		select {
		case <-deadline.C:
			t.Fatalf("windows = %v, foreground pid = %d, want visible=%t focused=%t", current, foregroundPID(), want, requireFocus)
		case <-poll.C:
		}
	}
}

func TestReopenAfterSnipDo(t *testing.T) {
	// An ordinary launch after SnipDo used to exit without showing a panel.
	// Start from a foreground window so the second process can pass focus on.
	closeDummy, err := activateOwnWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer closeDummy()
	cmd := exec.Command(appPath, "--translate-stdin")
	// Exercise the passive result path without sending text to a provider.
	cmd.Stdin = strings.NewReader(strings.Repeat("x", 1<<20))
	pid := start(t, cmd)
	waitVisible(t, pid, true, false)
	if got := foregroundPID(); got != uint32(os.Getpid()) {
		t.Fatalf("toolbar result did not preserve source focus: foreground pid = %d", got)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, appPath).Run(); err != nil {
		t.Fatalf("second launch did not hand off and exit: %v (deadline: %v)", err, ctx.Err())
	}
	waitVisible(t, pid, true, true)
	tapAccel(hotkeys["panel"])
	waitVisible(t, pid, false, false)
}

// TestPanelAndSelectionShareBubble covers focus and blur, then checks that a
// different entry brings back the very same window.
func TestPanelAndSelectionShareBubble(t *testing.T) {
	pid := start(t, exec.Command(appPath))
	allowForeground(pid)

	tapAccel(hotkeys["panel"])
	handles := waitVisible(t, pid, true, true)
	// Check the composition path before any MDict preview can switch it.
	for _, hwnd := range handles {
		style, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
		if style&wsExNoRedirectionBitmap == 0 {
			t.Fatalf("input bubble %#x opened without a composition surface", hwnd)
		}
	}

	// The panel shortcut toggles a visible input session. Reopening an
	// empty session should still reuse the same native window.
	tapAccel(hotkeys["panel"])
	waitVisible(t, pid, false, false)
	allowForeground(pid)
	tapAccel(hotkeys["panel"])
	if current := waitVisible(t, pid, true, true); !slices.Equal(current, handles) {
		t.Fatalf("reopening input did not focus the original window: %v", current)
	}

	closeDummy, err := activateOwnWindow()
	if err != nil {
		t.Fatalf("dummy window: %v", err)
	}
	defer closeDummy()
	waitVisible(t, pid, false, false)

	// An empty selection opens the editable fallback in the hidden panel's HWND.
	allowForeground(pid)
	tapAccel(hotkeys["selection"])
	if current := waitVisible(t, pid, true, true); !slices.Equal(current, handles) {
		t.Fatalf("selection did not reuse the input bubble: got %v, want %v", current, handles)
	}
	tapAccel("Escape")
	waitVisible(t, pid, false, false)
	if got := foregroundPID(); got != uint32(os.Getpid()) {
		t.Fatalf("closing the selection bubble did not return focus: foreground pid = %d", got)
	}
}

// TestSnipOverlay verifies the transparent composition window, native content,
// keyboard/mouse cancellation and window cleanup over the live desktop.
func TestSnipOverlay(t *testing.T) {
	pid := start(t, exec.Command(appPath))
	allowForeground(pid)
	open := func() []uintptr {
		t.Helper()
		start := time.Now()
		tapAccel(hotkeys["ocr"])
		for time.Since(start) < 5*time.Second {
			if handles, ready := nativeSnipReady(pid); ready {
				t.Logf("native overlays ready in %s", time.Since(start).Round(time.Millisecond))
				return handles
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("native screenshot overlay never presented after the OCR hotkey")
		return nil
	}
	waitClosed := func(handles []uintptr) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for slices.ContainsFunc(handles, func(hwnd uintptr) bool {
			alive, _, _ := procIsWindow.Call(hwnd)
			return alive != 0
		}) {
			if time.Now().After(deadline) {
				t.Fatal("canceled overlays did not release their windows")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if len(visibleHandles(pid)) != 0 {
			t.Fatal("canceling a screenshot left a visible window")
		}
	}
	first := open()
	for _, hwnd := range first {
		ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
		if ex&wsExNoRedirectionBitmap == 0 {
			t.Fatal("transparent native overlay did not use a composition surface")
		}
		if ex&wsExLayered != 0 {
			var key uint32
			var alpha byte
			var flags uint32
			if ok, _, _ := procGetLayeredWindowAttributes.Call(hwnd, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags))); ok != 0 && flags&lwaAlpha != 0 && alpha != 255 {
				t.Fatalf("overlay applied whole-window dimming: alpha=%d", alpha)
			}
		}
	}
	time.Sleep(700 * time.Millisecond)
	if _, ready := nativeSnipReady(pid); !ready {
		t.Fatal("native overlay hid itself after presentation")
	}
	handles := first
	for cycle := range 20 {
		if cycle != 0 {
			handles = open()
			if len(handles) != len(first) {
				t.Fatalf("reopen showed %d overlays, want %d", len(handles), len(first))
			}
		}
		if cycle%2 == 0 {
			tapAccel("Escape")
		} else {
			rightClick()
		}
		waitClosed(handles)
	}
	before := open()
	active, _, _ := procGetForegroundWindow.Call()
	if !slices.Contains(before, active) {
		t.Fatal("screenshot did not focus one of its overlays")
	}
	release, err := beginSnipDrag(active)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	time.Sleep(150 * time.Millisecond)
	tapAccel("Escape")
	waitClosed(before)
	release()
	after := open()
	if len(before) != len(after) {
		t.Fatalf("reopen after canceled drag showed %d overlays, want %d", len(after), len(before))
	}
	tapAccel("Escape")
	waitClosed(after)
}

// Use the app's DPI context so window rectangles and synthesized drags share
// physical screen coordinates, including on a differently scaled side monitor.
func TestMain(m *testing.M) {
	if err := setTestDPIAwareness(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
