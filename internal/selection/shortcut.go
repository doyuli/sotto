package selection

import (
	"context"
	"errors"
)

// Replacement needs a captured target. The toolbar can offer an action
// before a deferred read has resolved that target.
func (s Selection) CanEdit() bool {
	return s.Replacement != nil && s.OffersEditing()
}

func (s Selection) OffersEditing() bool {
	if s.EditBlocked {
		return false
	}
	if s.Replacement != nil {
		return !s.Replacement.readOnly
	}
	return s.Text != "" || s.Deferred != nil
}

func (s Selection) CanPaste() bool {
	// Explicit Paste uses the current clipboard, including an intact ownerless copy.
	return s.OffersEditing() && s.ClipboardRestore != ClipboardRestoreFailed
}

// runClipboardShortcut leaves format negotiation and clipboard ownership to the
// source application. Never stage text or simulate another copy to verify paste.
func (s Selection) runClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error,
	sequence func() uint32, send func() (dispatched bool, err error),
) error {
	select {
	case <-clipboardMu:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { clipboardMu <- struct{}{} }()
	if err := check(ctx); err != nil {
		return err
	}
	if paste && !s.CanPaste() {
		return ErrPasteUnavailable
	}
	if !paste && s.CopyUnavailable {
		return ErrSourceChanged
	}
	if s.shortcut != nil {
		if err := s.shortcut.check(ctx, paste); err != nil {
			return err
		}
	}
	var before uint32
	if !paste {
		before = sequence()
	}
	// Reading an editor can block while the user switches windows or types.
	if err := check(ctx); err != nil {
		return err
	}
	dispatched, err := send()
	if !dispatched {
		return err
	}
	// Posting a key does not mean the editor has consumed it. Cancellation
	// cannot retract queued input, so keep the slot for a bounded interval.
	if paste {
		return awaitPastedText(ctx, err, nil)
	}
	_, settleErr := waitForStableCopy(context.WithoutCancel(ctx), before, func() (uint32, error) {
		return sequence(), nil
	})
	return errors.Join(err, settleErr)
}
