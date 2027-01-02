package selection

import (
	"context"

	"sotto/internal/macnative"
)

// A deferred read transfers ownership of the captured AX references.
// Dismissal and clipboard shortcuts release them through the pending target.
func (target *macReplacementTarget) deferSelection(source macSource, deferred *DeferredSelection) *Replacement {
	pending := &Replacement{
		readOnly: target.readOnly,
		release:  target.release,
	}
	copyText := deferred.Read
	deferred.Read = func(ctx context.Context) (Selection, error) {
		_, release := pending.take()
		if release == nil {
			return Selection{}, ErrSourceChanged
		}
		sel, err := target.readDeferredSelection(ctx, source, copyText)
		if err != nil || sel.Text == "" {
			release()
			return sel, err
		}
		target.copied = sel.Via == "clipboard"
		sel.Replacement = target.replacement(source, sel.Text)
		sel.shortcut = &shortcutTarget{check: target.shortcutCheck(source)}
		if target.readOnly {
			sel.EditBlocked = true
		}
		return sel, nil
	}
	return pending
}

func (target *macReplacementTarget) readDeferredSelection(ctx context.Context, source macSource, copyText func(context.Context) (Selection, error)) (Selection, error) {
	if err := axAdmission.acquire(ctx, 0); err != nil {
		return Selection{}, err
	}
	current, err := target.currentSelection(ctx, source)
	axAdmission.release()
	if err != nil {
		return Selection{}, err
	}
	if current.hasSpan {
		target.span, target.valueRange = current.span, current.valueRead == valueSelected
	}
	if current.text != "" {
		return Selection{Text: current.text, Via: "ax"}, nil
	}
	return copyText(ctx)
}

// The caller owns axAdmission. No AX handles escape this read.
func (target *macReplacementTarget) currentSelection(ctx context.Context, source macSource) (current macAXSelection, err error) {
	if err := loadAX(); err != nil {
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
	if err == nil && !current.matchesRange(target.span) {
		err = ErrSourceChanged
	}
	return current, err
}
