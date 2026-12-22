package selection

import (
	"context"

	"sotto/internal/macnative"
)

func (s Selection) ClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error) error {
	if err := loadMacPaste(); err != nil {
		return err
	}
	key := uint16(macCopyKey)
	if paste {
		key = macPasteKey
		// Translation replacement also takes AX before the clipboard. Taking
		// them in reverse order stalls both operations until a deadline expires.
		if err := axAdmission.acquire(ctx, 0); err != nil {
			return err
		}
		defer axAdmission.release()
	}
	pid := macnative.FrontmostPID()
	return s.runClipboardShortcut(ctx, paste, check, func() error {
		if pid <= 0 || pid != macnative.FrontmostPID() || secureInput() || copyControlsHeld(int(key)) {
			return ErrSourceChanged
		}
		return postMacCommandKeys(pid, key, 0)
	})
}

// The caller owns axAdmission until dispatch.
func (target *macReplacementTarget) validatePaste(ctx context.Context, source macSource, original string) (err error) {
	if err := loadAXReplacement(); err != nil {
		return err
	}
	macnative.Pool(func() {
		app := axApplication(source.pid)
		if app == 0 {
			err = ErrSourceChanged
			return
		}
		defer cfRelease(app)
		current, node, readErr := target.readSelection(ctx, source, app)
		if node != 0 {
			defer cfRelease(node)
		}
		if readErr != nil {
			err = readErr
			return
		}
		if node == 0 && target.window == 0 || node != 0 && !macToolbarEditable(node) {
			err = ErrSourceChanged
			return
		}
		// Paste must never issue another Copy over the user's clipboard.
		_, err = current.confirm(ctx, original, target.span, target.copied)
	})
	return err
}
