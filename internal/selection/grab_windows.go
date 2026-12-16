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
		var standardEdit bool
		switch class {
		case "ConsoleWindowClass", "mintty", "CASCADIA_HOSTING_WINDOW_CLASS":
			// Terminal selections are for copying, not editing.
		default:
			thread, _ := windowThread(hwnd)
			source = winEdit{window: hwnd, control: threadFocus(thread), pid: pid, thread: thread}
			if wantsReplacement(ctx) {
				capture = make(chan Selection, 1)
			}
			if style, enabled, known := source.editStyle(); known {
				if style&editStylePassword != 0 {
					return Selection{}, ErrProtectedSelection
				}
				standardEdit = enabled
			}
		}
		sel, err := grabUIAFrom(ctx, pid, capture)
		if sourceErr := check(ctx); sourceErr != nil {
			return Selection{}, fmt.Errorf("foreground after UIA: %w", sourceErr)
		}
		var native editSelection
		if standardEdit && sel.Text == "" && !errors.Is(err, ErrProtectedSelection) {
			native, err = source.readEditFallback(ctx)
			if err != nil {
				return Selection{}, err
			}
			if native.text != "" {
				if sourceErr := check(ctx); sourceErr != nil {
					return Selection{}, sourceErr
				}
				sel.Text, sel.Via = native.text, "edit"
				logSelection(ctx, "edit hit=range")
			}
		}
		if err == nil && sel.Text != "" {
			if capture != nil {
				sel.Replacement = source.replacement(ctx, sel, native)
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
			copied.Replacement = source.replacement(ctx, copied, editSelection{})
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
