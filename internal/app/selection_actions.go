package app

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/langdetect"
	"sotto/internal/selection"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

func visibleSelectionActions(cfg config.SelectionSettings, sel selection.Selection) []string {
	var actions []string
	for _, a := range cfg.Actions {
		if _, ok := shared.SelectionToolFor(a.ID); !ok || !a.Enabled {
			continue
		}
		switch a.ID {
		case config.SelectCopy:
			if sel.CopyUnavailable {
				continue
			}
		case config.SelectReplace:
			if !sel.OffersEditing() {
				continue
			}
		case config.SelectPaste:
			if !sel.CanPaste() {
				continue
			}
		}
		actions = append(actions, a.ID)
	}
	return actions
}

// Keep the toolbar available to stop playback. Dismissing the selection
// leaves speech running, as in the other system speech entry points.
func (a *application) toggleSelectionSpeech(pending *confirmedButtonSelection) {
	b := &a.selectionButton
	if b.stopSpeech != nil {
		b.stopSpeech()
		return
	}
	if pending.selection.Deferred != nil {
		b.readForSpeech(pending, mygo.RunOnMain, func() { a.toggleSelectionSpeech(pending) })
		return
	}
	text := pending.selection.Text
	go func() {
		lang := langdetect.SpeechLanguage(text, "")
		mygo.RunOnMain(func() {
			if b.pending != pending || b.stopSpeech != nil || a.isQuitting() || pending.check(context.Background()) != nil {
				return
			}
			win := b.win
			b.stopSpeech = a.speak(text, lang, func(waiting bool) {
				win.Update(func() {
					if b.pending == pending && b.stopSpeech != nil {
						b.toolbar.SetSpeech(true, waiting)
					}
				})
			}, func(err error) {
				if err != nil {
					log.Printf("speak selection: %v", err)
				}
				// The speaker worker must be able to finish while the UI shuts down.
				win.Update(func() {
					if b.pending == pending {
						b.stopSpeech = nil
						b.toolbar.SetSpeech(false, false)
						if err != nil {
							a.notify("语音合成", usermessage.Explicit(err, "朗读不可用"))
						}
					}
				})
			})
			b.toolbar.SetSpeech(b.stopSpeech != nil, false)
		})
	}()
}

// Speech keeps the toolbar open. Cache the resolved text and its target
// so another action on this gesture doesn't issue a second Copy.
func (b *selectionButton) readForSpeech(pending *confirmedButtonSelection, runOnMain func(func()), speak func()) {
	ctx, cancel := context.WithTimeout(context.Background(), selectionReadTimeout)
	b.cancel = cancel
	pending.reading = true
	deferred := pending.selection.Deferred
	go func() {
		defer cancel()
		sel, err := pending.readDeferred(ctx, deferred)
		defer func() { sel.Replacement.Close() }()
		valid := err == nil && hasSelectionText(sel.Text)
		runOnMain(func() {
			if b.pending != pending {
				return
			}
			if !valid || pending.check(ctx) != nil {
				b.dismiss()
				return
			}
			pending.reading = false
			pending.release()
			pending.selection = sel
			sel.Replacement = nil
			speak()
		})
	}()
}

func (a *application) runSelectionAction(id string) {
	b := &a.selectionButton
	if b.pending.reading {
		return
	}
	if id == config.SelectSpeak {
		a.toggleSelectionSpeech(b.pending)
		return
	}
	pending := a.takeButtonSelection(id)
	switch id {
	case config.SelectTranslate:
		a.startEntryWithSelection("selection", pending.grab)
	case config.SelectReplace:
		a.startEntryWithSelection("translateReplace", pending.grab)
	case config.SelectCopy, config.SelectPaste:
		b.dismiss()
		go func() {
			defer pending.release()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := pending.selection.ClipboardShortcut(ctx, id == config.SelectPaste, pending.check); err != nil && !errors.Is(err, selection.ErrSourceChanged) {
				log.Printf("selection shortcut: %v", err)
			}
		}()
	default:
		pending.release()
		b.dismiss()
	}
}

// Capture input after the toolbar click. Once the toolbar is hidden, a new
// drag in the same editor can change the selection before a queued read runs.
func (a *application) takeButtonSelection(id string) *confirmedButtonSelection {
	b := &a.selectionButton
	pending := b.pending
	b.pending = nil
	// A cached translation already owns its text. Automatic writes have
	// their own longer-lived input watch.
	if pending.selection.Deferred == nil && (id == config.SelectTranslate || id == config.SelectReplace) {
		return pending
	}
	watch := b.watch
	version := watch.version.Load()
	check := pending.check
	pending.check = func(ctx context.Context) error {
		if watch.version.Load() != version || a.isQuitting() {
			return selection.ErrSourceChanged
		}
		return check(ctx)
	}
	return pending
}
