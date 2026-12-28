package bubble

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

const (
	bubbleScrollbarDelay = design.ScrollbarDelay
	bubbleScrollbarFade  = design.StateTransition
)

// Keep the native thumb and drag capture alive. Only the ink follows the
// product's 900 ms delay and 150 ms fade, independently for each viewport.
type bubbleScrollbar struct {
	alpha   *ui.Animated
	cancel  func()
	initial bool
}

func (b *bubbleScrollbar) reset() {
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	if b.alpha != nil {
		b.alpha.Jump(0)
	}
	b.initial = true
}

func (b *bubbleScrollbar) themed(palette *ui.Memo[*bubblePalette]) *ui.Memo[*ui.Theme] {
	b.alpha = ui.NewAnimated(0, ui.Animation{Duration: bubbleScrollbarFade, Ease: ui.Linear, NonMotion: true})
	ui.OnCleanup(func() {
		if b.cancel != nil {
			b.cancel()
			b.cancel = nil
		}
		b.alpha = nil
	})
	return ui.NewMemo(func() *ui.Theme {
		base := palette.Get().theme
		theme := *base
		theme.Scrollbar = base.Scrollbar.Alpha(b.alpha.Get())
		return &theme
	})
}

func (b *bubbleScrollbar) track(offset func() float32) {
	c := ui.Current()
	ui.Watch(offset, func(at, prev float32) {
		if b.initial || at == prev {
			return
		}
		if b.cancel != nil {
			b.cancel()
		}
		b.alpha.Jump(1)
		b.cancel = c.After(bubbleScrollbarDelay, func() { b.cancel = nil; b.alpha.Set(0) })
	})
	ui.AfterFrame(func() {
		if b.initial {
			c.Post(func() { b.initial = false })
		}
	})
}
