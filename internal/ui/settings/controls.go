package settings

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/ui/shared"
)

func settingsTextInput(c *ui.Context, value *string) ui.Element {
	return ui.TextInput(c, value).Height(settingsFieldHeight).Padding(6, 9).Radius(6).FontSize(13)
}

type selectOptions struct {
	label, popup, placeholder   string
	width, menuWidth, maxHeight float32
	disabled                    bool
}

func renderSelect[T comparable](c *ui.Context, p settingsPalette, current T, options []T, labelOf func(T) string, opts selectOptions, onChange func(T)) ui.Element {
	selected := current
	parts := ui.SelectBase(c, &selected)
	trigger := parts.Trigger
	styleSelectTrigger(c, p, trigger, labelOf(selected), opts)
	trigger.OnChange(func() { onChange(selected) })
	parts.Popup(func(panel ui.Element) {
		height := styleSelectPopup(c, p, trigger, panel, len(options), opts)
		ui.Scroll(c).Height(height).Children(func() {
			for _, opt := range options {
				item := parts.Item(opt).Height(settingsFieldHeight).Padding(0, 8).Radius(6).Cursor(ui.CursorPointer)
				if item.Highlighted() {
					item.Background(p.hover)
				} else if opt == selected {
					item.Background(p.control)
				}
				item.Children(func() { ui.Text(c, labelOf(opt)).FontSize(13).TextColor(p.fg).SingleLine() })
			}
		})
	})
	return trigger
}

func styleSelectTrigger(c *ui.Context, p settingsPalette, trigger ui.Element, text string, opts selectOptions) {
	trigger.Label(opts.label).Disabled(opts.disabled).MinWidth(opts.width)
	ink := p.fg
	if text == "" {
		text, ink = opts.placeholder, p.muted
	}
	trigger.Cursor(ui.CursorPointer).Height(settingsFieldHeight).Padding(0, 9).Justify(ui.Center).
		Radius(6).Background(p.inputBg).Border(1, p.inputBorder)
	if trigger.Hovered() {
		trigger.Background(p.btnHover)
	}
	trigger.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			value := ui.Text(c, text).Grow(1).MinWidth(0).Ellipsis("…").FontSize(13).TextColor(ink).SingleLine()
			tooltipIfTruncated(value, text)
			ui.Icon(c, shared.ChevronDown).Size(12, 12).TextColor(p.muted)
		})
	})
}

func styleSelectPopup(c *ui.Context, p settingsPalette, trigger, panel ui.Element, count int, opts selectOptions) float32 {
	// Match the popup width to the committed trigger width.
	bounds := trigger.Bounds()
	shared.StylePopup(panel.Label(opts.popup).Width(max(bounds.W, opts.menuWidth)), p.panel, p.border)
	_, windowH := c.Size()
	room := max(bounds.Y-8, windowH-bounds.Y-bounds.H-8)
	height := min(float32(count)*settingsFieldHeight, max(settingsFieldHeight, room-10))
	if opts.maxHeight > 0 {
		height = min(height, opts.maxHeight)
	}
	return height
}

func (p settingsPalette) buttonStyle() shared.ButtonStyle {
	return shared.ButtonStyle{Background: p.btnFace, Hover: p.btnHover, Pressed: p.pill, Border: p.btnBorder, Text: p.fg, Shadow: p.btnShadow}
}

func (p settingsPalette) button(c *ui.Context, caption string, disabled bool, onClick func()) ui.Element {
	return shared.TextButton(c, caption, p.buttonStyle(), disabled, 11, onClick)
}

func (p settingsPalette) saveButton(c *ui.Context, label string, saving, disabled bool, onClick func()) ui.Element {
	caption := label
	if saving {
		caption, disabled = "保存中…", true
	}
	style := p.buttonStyle()
	if disabled {
		style.Text = p.muted
	} else {
		style = shared.ButtonStyle{
			Background: p.primaryBg, Border: p.primaryBg, Text: p.onAccent, Shadow: p.btnShadow,
			Hover: p.primaryBg.Mix(p.onAccent, 0.08), Pressed: p.primaryBg.Mix(p.onAccent, 0.16),
		}
	}
	return shared.TextButton(c, caption, style, disabled, 10, onClick).Label(label)
}

type segmentOption struct {
	label, accessLabel string
	disabled           bool
}

// Return -1 until a choice is made, even for an unknown saved value.
func renderSegments(c *ui.Context, p settingsPalette, label string, current int, fill bool, options []segmentOption) int {
	selected := current
	parts := ui.SegmentedBase(c, &selected, len(options))
	track := parts.Track.Label(label).AlignItems(ui.Stretch).Height(settingsFieldHeight).Padding(2).Gap(2).Radius(6).Background(p.field).Border(1, p.inputBorder)
	changed := -1
	track.Children(func() {
		for i, opt := range options {
			access := opt.accessLabel
			if access == "" {
				access = opt.label
			}
			segment := parts.Segment(i).Label(access).Disabled(opt.disabled).MinHeight(24).Radius(5).Cursor(ui.CursorPointer).Center()
			if fill {
				// Let longer labels borrow space from shorter ones on narrow displays.
				width, _ := c.MeasureText(0, ui.Span{Text: opt.label, Size: 13, Weight: 500})
				segment.MinWidth(width + 6)
			} else {
				segment.MinWidth(50).Padding(0, 8)
			}
			ink := p.fg
			switch {
			case i == current:
				segment.Background(p.primaryBg)
				ink = p.onAccent
			case segment.Pressed():
				segment.Background(p.pill)
			case segment.Hovered():
				segment.Background(p.hover)
			}
			if opt.disabled {
				segment.Opacity(.5)
			}
			segment.Children(func() { ui.Text(c, opt.label).FontSize(13).FontWeight(500).TextColor(ink).SingleLine() })
			// MyGo clamps a missing selection to zero, so choosing the first item may not emit Changed.
			if current < 0 && segment.Clicked() && !opt.disabled {
				changed = i
			}
		}
	})
	if fill {
		track.FillEqually()
	}
	if track.Changed() && selected != current && !options[selected].disabled {
		return selected
	}
	return changed
}
