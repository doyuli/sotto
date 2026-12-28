package shared

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func BodyFontScale(size int) float32 {
	return float32(config.NormalizeBodyFontSize(size)) / config.DefaultBodyFontSize
}

func BodyFontShortcuts(adjust func(int)) {
	c := ui.Current()
	if adjust == nil {
		return
	}
	// Accept both ways of using the main keyboard's shared plus/equal key.
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { adjust(1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { adjust(1) })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { adjust(-1) })
	// The keypad operators are identified by their raw codes.
	c.Root().ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Mods != ui.Cmd {
			return
		}
		switch ev.Code {
		case ui.CodeNumpadAdd:
			adjust(1)
		case ui.CodeNumpadSubtract:
			if ev.Key != ui.KeyMinus {
				adjust(-1)
			}
		}
	})
}

// ScrollProgress keeps roughly the same reading position when text rewraps.
type ScrollProgress float32

func (p *ScrollProgress) Capture(scroll *ui.ScrollState) {
	if *p == 0 && scroll.MaxY() > 0 {
		*p = ScrollProgress(min(1, scroll.Y()/scroll.MaxY()))
	}
}

func (p *ScrollProgress) Restore(scroll *ui.ScrollState) bool {
	if *p == 0 {
		return false
	}
	y := float32(*p) * scroll.MaxY()
	*p = 0
	if y == scroll.Y() {
		return false
	}
	scroll.ScrollTo(scroll.X(), y)
	return true
}
