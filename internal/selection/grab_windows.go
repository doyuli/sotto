//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Capture the foreground identity on the UI thread. All process lookups,
// native reads and guarded copy operations run on the read worker.
func prepare(_ string, protectClipboard bool, gesture *pointerGesture) (func(context.Context) (Selection, error), func(context.Context) error) {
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
		policy, appID, err := gesture.sourcePolicy(ctx, func() string { return processExecutable(pid) })
		if err != nil {
			return Selection{}, err
		}
		if gesture != nil {
			point := gesture.release
			_, hitPID := windowThread(windowAtPhysicalPoint(int32(point.X), int32(point.Y)))
			if hitPID != 0 && hitPID != pid && policyForApp(processExecutable(hitPID)) == skipScreenshots {
				logSelection(ctx, "passive=skipped reason=screenshot_app")
				return Selection{}, ErrNoSelection
			}
			if err := check(ctx); err != nil {
				return Selection{}, err
			}
		}
		source := winEdit{window: hwnd, pid: pid}
		var capture chan Selection
		var edit func(context.Context) (editSelection, error)
		switch class {
		case "ConsoleWindowClass", "mintty", "CASCADIA_HOSTING_WINDOW_CLASS":
			// Terminal selections are for copying, not editing.
		default:
			thread, _ := windowThread(hwnd)
			source.thread, source.control = thread, threadFocus(thread)
			if wantsReplacement(ctx) {
				capture = make(chan Selection, 1)
			}
			if style, enabled, known := source.editStyle(); known {
				if style&editStylePassword != 0 {
					return Selection{}, ErrProtectedSelection
				}
				if automatic(ctx) && (!enabled || style&editStyleReadOnly != 0) {
					return Selection{}, ErrNoSelection
				}
				if enabled {
					edit = source.readEditFallback
				}
			}
		}
		sel, err := grabUIAFrom(ctx, pid, capture, policy)
		if sourceErr := check(ctx); sourceErr != nil {
			return Selection{}, fmt.Errorf("foreground after UIA: %w", sourceErr)
		}
		sel, native, err := finishWindowsNative(ctx, sel, err, edit, source.readMSAA)
		if err != nil {
			return Selection{}, err
		}
		if sel.Text == "" && policy == documentViewer {
			policy = policy.forDocumentControl(appID, windowClass(source.control))
			if policy == nativeReaderOnly {
				source.readRange = source.documentReader()
				if err := sel.readDocumentRange(ctx, source.readRange); err != nil {
					return Selection{}, err
				}
			}
		}
		if !source.current() {
			return Selection{}, ErrSourceChanged
		}
		if sel.Text != "" {
			sel.SourceAppID = appID
			if gesture != nil {
				sel.CopyUnavailable = windowsCopyKey(class) == 0
			}
			if capture != nil {
				sel.Replacement = source.replacement(ctx, sel, native)
			}
			return sel, nil
		}
		if automatic(ctx) && (capture == nil || sel.uiaReplacementBlocked) {
			return Selection{}, ErrNoSelection
		}
		var down, up cursorShape
		if gesture != nil && policy == normalSelection && sel.surface != surfaceObject {
			down, up = windowsCursors(gesture.downCursor, gesture.upCursor)
		}
		if err := policy.checkCopy(ctx, sel.surface, down, up); err != nil {
			return Selection{}, err
		}
		copied, err := source.grabClipboard(ctx, class, protectClipboard)
		if err == nil && capture != nil {
			copied.uiaLocation, copied.uiaOrigin = sel.uiaLocation, sel.uiaOrigin
			copied.uiaReplacementBlocked = sel.uiaReplacementBlocked
			copied.Replacement = source.replacement(ctx, copied, editSelection{})
			logSelection(ctx, "clipboard replacement pending=%t", copied.Replacement != nil)
		}
		copied.SourceAppID = appID
		return copied, err
	}
	return read, check
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }

func sameForeground(hwnd uintptr, pid uint32) bool {
	current, process, _ := foregroundWindow()
	return hwnd != 0 && current == hwnd && process == pid
}

// Query the captured PID on the read worker, never in the input hook.
func processExecutable(pid uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	for n := uint32(512); n <= 32768; n *= 2 {
		path := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(process, 0, &path[0], &size)
		if err == nil {
			return filepath.Base(windows.UTF16ToString(path[:size]))
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			break
		}
	}
	return ""
}
