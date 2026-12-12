package shared

import "github.com/egoist/mygo/ui"

type ButtonStyle struct {
	Background, Hover, Pressed, Border, Text, Shadow ui.Color
}

// TextButton keeps the pointer target and keyboard focus treatment consistent
// and lets callers override the accessible name with Label.
func TextButton(c *ui.Context, caption string, style ButtonStyle, disabled bool, pad float32, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).Label(caption).Disabled(disabled).FocusRing(true).
		MinHeight(30).Padding(0, pad).Radius(6).Border(1, style.Border).Center().OnClick(onClick)
	bg := style.Background
	if disabled {
		btn.Opacity(.56)
	} else {
		btn.Cursor(ui.CursorPointer)
		if style.Shadow.A != 0 {
			btn.Shadow(0, 1, 2, 0, style.Shadow)
		}
		switch {
		case btn.Pressed():
			bg = style.Pressed
		case btn.Hovered():
			bg = style.Hover
		}
	}
	btn.Background(bg).Children(func() {
		// Extra bottom padding balances DirectWrite YaHei upper headroom on Windows.
		ui.Text(c, caption).FontSize(12.5).FontWeight(500).TextColor(style.Text).SingleLine().Padding(0, 0, 1, 0)
	})
	return btn
}
