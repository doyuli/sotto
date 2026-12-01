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
func prepare(_ string, _ bool, protectClipboard bool) (func(context.Context) (Selection, error), func(context.Context) error, func(context.Context) (Selection, error)) {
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
		if wantsReplacement(ctx) {
			switch class {
			case "ConsoleWindowClass", "mintty", "CASCADIA_HOSTING_WINDOW_CLASS":
				// Terminal selections are for copying, not editing.
			default:
				thread, _ := windowThread(hwnd)
				source = winEdit{window: hwnd, control: threadFocus(thread), pid: pid, thread: thread}
				if source.control != 0 {
					capture = make(chan Selection, 1)
				}
			}
		}
		sel, err := grabUIAFrom(ctx, pid, capture)
		if sourceErr := check(ctx); sourceErr != nil {
			return Selection{}, fmt.Errorf("foreground after UIA: %w", sourceErr)
		}
		if err == nil && sel.Text != "" {
			sel.Replacement = source.replacement(sel)
			return sel, nil
		}
		if errors.Is(err, ErrProtectedSelection) {
			return Selection{}, err
		}
		logSelection(ctx, "fallback=clipboard")
		copied, err := grabClipboardFrom(ctx, hwnd, pid, class, protectClipboard)
		if err == nil && clipboardMatchesWindowsRange(sel.uiaLocation, copied.Text) {
			copied.uiaLocation = sel.uiaLocation
			copied.Replacement = source.replacement(copied)
		}
		if err == nil && capture != nil {
			logSelection(ctx, "clipboard replacement range=%t target=%t", sel.uiaLocation.editor != "", copied.Replacement != nil)
		}
		return copied, err
	}
	return read, check, nil
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }

func sameForeground(hwnd uintptr, pid uint32) bool {
	current, process, _ := foregroundWindow()
	return hwnd != 0 && current == hwnd && process == pid
}
