package shared

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

var (
	IconButtonStyle = s.Of(
		s.Width(design.IconButtonSize), s.Height(design.IconButtonSize),
		s.Radius(design.IconButtonRadius), s.Cursor(s.CursorPointer),
	)
	ActionButtonStyle = s.Of(IconButtonStyle, s.Hover(s.Background(s.Palette.SurfaceHover)), s.Disabled(s.Background(s.Transparent)))
	ActionIconStyle   = s.Of(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize))
)

type ButtonStyle struct {
	Background, Hover, Pressed, Border, Text, Shadow s.Color
}

// TextButton keeps the pointer target and keyboard focus treatment consistent
// and lets callers override the accessible name with Label.
func TextButton[V ui.BoolValue, C ui.StringValue](caption C, style ButtonStyle, disabled V, pad float32, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(caption).Disabled(disabled).FocusRing(true).
		Style(s.MinHeight(30), s.Padding(0, pad), s.Radius(6), s.BorderWidth(1), s.BorderColor(style.Border), s.Align(s.Center), s.Justify(s.Center)).OnClick(onClick)
	btn.Style(s.Cursor(s.CursorPointer), s.Background(style.Background),
		s.Hover(s.Background(style.Hover)), s.Pressed(s.Background(style.Pressed)),
		s.Disabled(s.Opacity(.56), s.Cursor(s.CursorDefault), s.Background(style.Background)))
	if style.Shadow.A != 0 {
		btn.Style(s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: style.Shadow}))
	}
	btn.Children(func() {
		// Extra bottom padding balances DirectWrite YaHei upper headroom on Windows.
		ui.Text(caption).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(style.Text), s.SingleLine(true), s.Padding(0, 0, 1, 0))
	})
	return btn
}
