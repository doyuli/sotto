package shared

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StylePopup applies the host palette to a floating menu.
func StylePopup(panel ui.Element, background, border s.Color) {
	panel.Style(s.Padding(4), s.Margin(4, 0, 0, 0), s.Radius(10), s.Background(background),
		s.BorderWidth(1), s.BorderColor(border), s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, .14)}))
}
