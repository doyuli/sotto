//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// grab reads the foreground app's selection: UI Automation where the app
// answers with text — browsers, Office, Windows Terminal — and a
// simulated copy for the rest: Excel's grid, PDF readers, and the
// Chromium-based apps whose UIA answers empty even with a selection
// made. An empty UIA answer is not trusted: several of those apps expose
// a TextPattern that reports no selection while one exists. The copy is a
// no-op when there really is nothing selected; Windows Terminal is the
// exception, where even its copy chord interrupts an empty selection, so
// the copy is skipped there (see copyChordFor).
func prepare(_ string, _ bool, protectClipboard bool) (func(context.Context) (Selection, error), func(context.Context) error) {
	hwnd, pid, class := foregroundWindow()
	self := pid != 0 && pid == windows.GetCurrentProcessId()
	check := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if self {
			return ErrSelfWindow
		}
		if !sameForeground(hwnd, pid) {
			return ErrSourceChanged
		}
		return nil
	}
	read := func(ctx context.Context) (Selection, error) {
		logSelection(ctx, "event=source pid=%d self=%t hwnd=%x class=%q", pid, self, hwnd, class)
		if err := check(ctx); err != nil {
			return Selection{}, fmt.Errorf("foreground before UIA: %w", err)
		}
		var source winEdit
		var capture chan Selection
		switch class {
		case "ConsoleWindowClass", "mintty", "CASCADIA_HOSTING_WINDOW_CLASS":
			// Terminal selections are for copying, not editing.
		default:
			thread, _ := windowThread(hwnd)
			source = winEdit{window: hwnd, control: threadFocus(thread), pid: pid, thread: thread}
			if wantsReplacement(ctx) {
				capture = make(chan Selection, 1)
			}
			if style, _, known := source.editStyle(); known && style&editStylePassword != 0 {
				return Selection{}, ErrProtectedSelection
			}
		}
		sel, err := grabUIAFrom(ctx, pid, capture)
		if sourceErr := check(ctx); sourceErr != nil {
			return Selection{}, fmt.Errorf("foreground after UIA: %w", sourceErr)
		}
		var native editSelection
		if sel.Text == "" && !errors.Is(err, ErrProtectedSelection) {
			var editErr error
			native, editErr = source.selectedEditText()
			if editErr != nil {
				return Selection{}, editErr
			}
			if native.text != "" {
				if sourceErr := check(ctx); sourceErr != nil {
					return Selection{}, sourceErr
				}
				sel.Text, sel.Via, err = native.text, "edit", nil
				logSelection(ctx, "edit hit=range")
			}
		}
		if err == nil && sel.Text != "" {
			if capture != nil {
				sel.Replacement = source.replacement(sel, native)
			}
			return sel, nil
		}
		if errors.Is(err, ErrProtectedSelection) {
			return Selection{}, err
		}
		logSelection(ctx, "fallback=clipboard")
		copied, err := grabClipboardFrom(ctx, hwnd, pid, class, protectClipboard)
		if err == nil && capture != nil {
			copied.uiaLocation, copied.uiaOrigin = sel.uiaLocation, sel.uiaOrigin
			copied.uiaReplacementBlocked = sel.uiaReplacementBlocked
			copied.Replacement = source.replacement(copied, editSelection{})
			logSelection(ctx, "clipboard replacement pending=%t", copied.Replacement != nil)
		}
		return copied, err
	}
	return read, check
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }

func sameForeground(hwnd uintptr, pid uint32) bool {
	current, process, _ := foregroundWindow()
	return hwnd != 0 && current == hwnd && process == pid
}
