package selection

import "context"

func (s Selection) ClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error) error {
	hwnd, pid, class := foregroundWindow()
	key := windowsCopyKey(class)
	if key == 0 {
		return ErrSourceChanged
	}
	if paste {
		key = vkV
	}
	return s.runClipboardShortcut(ctx, paste, check, clipboardSeq, func() (bool, error) {
		if copyControlsDown(keyDown) || !sameForeground(hwnd, pid) {
			return false, ErrSourceChanged
		}
		return sendClipboardKey(key, 0)
	})
}

func (e winEdit) checkShortcut(ctx context.Context, paste bool) error {
	if !e.current() || (e.control != 0 && !e.focusedControl()) {
		return ErrSourceChanged
	}
	if style, enabled, known := e.editStyle(); known {
		if style&editStylePassword != 0 {
			return ErrProtectedSelection
		}
		if !enabled || paste && style&editStyleReadOnly != 0 {
			return ErrPasteUnavailable
		}
	}
	return ctx.Err()
}
