package shared

import "github.com/egoist/mygo/ui"

// StylePopup applies the shared frame of floating menus, using the host view's palette.
func StylePopup(panel ui.Element, background, border ui.Color) {
	panel.Padding(4).Margin(4, 0, 0, 0).Radius(10).
		Background(background).Border(1, border).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, 0.14))
}
