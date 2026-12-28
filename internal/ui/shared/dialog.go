package shared

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

type ConfirmDialogColors struct {
	Panel  s.Color
	Border s.Color
	Text   s.Color
	Muted  s.Color
}

type ConfirmDialogOptions struct {
	Title        string
	Message      string
	CancelLabel  string
	ConfirmLabel string
	Colors       ConfirmDialogColors
	Content      func()
	Disabled     bool
	OnConfirm    func()
	OnCancel     func()
}

// ConfirmDialog renders a centered confirmation modal with tuned backdrop
// contrast, card framing, and content hierarchy using native theme buttons.
func ConfirmDialog(open *ui.Signal[bool], opts ConfirmDialogOptions) {
	size := ui.Current().Size()
	colors := opts.Colors
	// Native backdrop and Escape dismissal both close the same signal.
	confirmed := false
	ui.Watch(open.Get, func(show, wasOpen bool) {
		if show {
			confirmed = false
		} else if wasOpen && !confirmed && opts.OnCancel != nil {
			opts.OnCancel()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.LightDark(s.RGBA(0, 0, 0, .28), s.RGBA(0, 0, 0, .56))))
		panel.Label(opts.Title).Style(
			s.Width(func() float32 { return min(336, max(240, size.Get().Width-40)) }),
			s.MaxHeight(func() float32 { return max(160, size.Get().Height-40) }),
			s.Padding(20, 22), s.Radius(10), s.Background(colors.Panel), s.BorderWidth(1), s.BorderColor(colors.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.LightDark(s.RGBA(0, 0, 0, .16), s.RGBA(0, 0, 0, .38))}))
		ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(opts.Title).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(colors.Text))
				if opts.Message != "" {
					ui.Text(opts.Message).Style(s.Width(s.Fill), s.FontSize(13), s.LineHeight(1.55), s.TextColor(colors.Muted))
				}
			})
			if opts.Content != nil {
				opts.Content()
			}

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
				style := dialogButtonStyle(colors)
				dialogButton(opts.CancelLabel, true, false, style, func() {
					open.Set(false)
				})
				dialogButton(opts.ConfirmLabel, false, opts.Disabled, style, func() {
					confirmed = true
					open.Set(false)
					if opts.OnConfirm != nil {
						opts.OnConfirm()
					}
				})
			})
		})
	})
}

// GrayscaleSurface nudges fully opaque colors 1/255 below full alpha so MyGo
// uses grayscale text antialiasing instead of ClearType RGB subpixel fringes
// on 100%-DPI Windows CJK text when ancestor surfaces are also below 255.
func GrayscaleSurface(c s.Color) s.Color {
	if c.A == 255 {
		c.A = 254
	}
	return c
}

func dialogButtonStyle(colors ConfirmDialogColors) ButtonStyle {
	return ButtonStyle{
		Background: GrayscaleSurface(s.LightDark(s.Hex("#f3f4f6"), s.Hex("#2c2d30"))),
		Hover:      GrayscaleSurface(s.LightDark(s.Hex("#ebedf0"), s.Hex("#35373b"))),
		Pressed:    GrayscaleSurface(s.LightDark(s.Hex("#e2e5ea"), s.Hex("#3e4046"))),
		Border:     s.LightDark(s.Hex(design.BorderLight), s.Hex("#3a3c42")),
		Text:       colors.Text,
	}
}

func dialogButton(label string, autoFocus, disabled bool, style ButtonStyle, onClick func()) {
	btn := TextButton(label, style, disabled, 14, onClick)
	if autoFocus {
		btn.AutoFocus()
	}
}
