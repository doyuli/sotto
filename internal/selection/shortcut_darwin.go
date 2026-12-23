package selection

import (
	"context"
	"sync"

	"sotto/internal/macnative"
)

func (s Selection) ClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error) error {
	if err := loadMacPaste(); err != nil {
		return err
	}
	key := uint16(macCopyKey)
	var releaseAX func()
	if paste {
		key = macPasteKey
	}
	if s.shortcut != nil {
		// Translation replacement also takes AX before the clipboard. Taking
		// them in reverse order stalls both operations until a deadline expires.
		if err := axAdmission.acquire(ctx, 0); err != nil {
			return err
		}
		releaseAX = sync.OnceFunc(axAdmission.release)
		defer releaseAX()
	}
	pid := macnative.FrontmostPID()
	// Only changes matter during the short wait, including a counter wrap.
	sequence := func() uint32 { return uint32(pasteboardChange()) }
	return s.runClipboardShortcut(ctx, paste, check, sequence, func() (bool, error) {
		if releaseAX != nil {
			// The clipboard grace period must not stall unrelated AX reads.
			defer releaseAX()
		}
		if pid <= 0 || pid != macnative.FrontmostPID() || secureInput() || copyControlsHeld(int(key)) {
			return false, ErrSourceChanged
		}
		err := postMacCommandKeys(pid, key, 0)
		return err == nil, err
	})
}

func (target *macReplacementTarget) shortcutCheck(source macSource) func(context.Context, bool) error {
	return func(ctx context.Context, paste bool) (err error) {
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
			var node uintptr
			node, err = target.readFocus(WithAutomaticReplacement(ctx), source, app)
			if node != 0 {
				defer cfRelease(node)
			}
			if err == nil && paste && !target.toolbarEditable(node) {
				err = ErrPasteUnavailable
			}
		})
		return err
	}
}

// The caller owns axAdmission. No AX handles escape this read.
func (target *macReplacementTarget) currentSelection(ctx context.Context, source macSource) (current macAXSelection, err error) {
	if err := loadAXReplacement(); err != nil {
		return current, err
	}
	macnative.Pool(func() {
		app := axApplication(source.pid)
		if app == 0 {
			err = ErrSourceChanged
			return
		}
		defer cfRelease(app)
		var node uintptr
		current, node, err = target.readSelection(ctx, source, app)
		if node != 0 {
			cfRelease(node)
		}
	})
	if err == nil && !current.matchesRange(target.span, true) {
		err = ErrSourceChanged
	}
	return current, err
}
