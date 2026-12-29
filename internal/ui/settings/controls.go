package settings

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/ui/shared"
)

const settingsFieldHeight = 30

func settingsTextInput(value *ui.Signal[string]) *ui.TextInputElement {
	input := ui.TextInput(value)
	input.Style(s.Height(settingsFieldHeight), s.Padding(6, 9), s.Radius(6), s.FontSize(13))
	return input
}

type selectOptions struct {
	label, popup, placeholder   string
	width, menuWidth, maxHeight float32
	disabled                    bool
}

func renderSelect[T comparable](p settingsPalette, current T, options []T, labelOf func(T) string, opts selectOptions, onChange func(T)) ui.Element {
	return renderBoundSelect(p, ui.NewSignal(current), options, labelOf, opts, onChange)
}

func renderBoundSelect[T comparable](p settingsPalette, selected *ui.Signal[T], options []T, labelOf func(T) string, opts selectOptions, onChange func(T)) ui.Element {
	parts := ui.SelectBase(selected)
	trigger := parts.Trigger
	styleSelectTrigger(p, trigger, func() string { return labelOf(selected.Get()) }, opts)
	trigger.OnChange(func() { onChange(selected.Peek()) })
	parts.Popup(func(panel ui.Element) {
		height := styleSelectPopup(p, trigger, panel, len(options), opts)
		ui.ScrollView().Style(s.Height(height)).Children(func() {
			for _, opt := range options {
				label := labelOf(opt)
				parts.Item(opt).Label(label).Style(s.Height(settingsFieldHeight), s.Padding(0, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.Checked(s.Background(p.control)), s.Focused(s.Background(p.hover))).Children(func() {
					ui.Text(label).Style(s.FontSize(13), s.TextColor(p.fg), s.SingleLine(true)).TooltipTruncated()
				})
			}
		})
	})
	return trigger
}

func styleSelectTrigger(p settingsPalette, trigger ui.Element, text func() string, opts selectOptions) {
	trigger.Label(opts.label).Disabled(opts.disabled).Style(s.MinWidth(opts.width), s.Cursor(s.CursorPointer), s.Height(settingsFieldHeight), s.Padding(0, 9), s.Justify(s.Center), s.Radius(6), s.Background(p.inputBg), s.BorderWidth(1), s.BorderColor(p.inputBorder), s.Hover(s.Background(p.btnHover)))
	trigger.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(func() string {
				if label := text(); label != "" {
					return label
				}
				return opts.placeholder
			}).Style(s.Grow(1), s.MinWidth(0), s.Ellipsis("…"), s.FontSize(13), s.TextColor(func() s.Color {
				if text() == "" {
					return p.muted
				}
				return p.fg
			}), s.SingleLine(true)).TooltipTruncated()
			ui.Icon(shared.ChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(p.muted))
		})
	})
}

func styleSelectPopup(p settingsPalette, trigger, panel ui.Element, count int, opts selectOptions) float32 {
	// Match the popup width to the committed trigger width.
	c := ui.Current()
	bounds := trigger.Bounds()

	shared.StylePopup(panel.Label(opts.popup).Style(s.Width(max(bounds.W, opts.menuWidth))), p.panel, p.border)

	windowH := ui.Untrack(c.Size().Get).Height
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

func (p settingsPalette) button[C ui.StringValue](caption C, disabled bool, onClick func()) ui.Element {
	return shared.TextButton(caption, p.buttonStyle(), disabled, 11, onClick)
}

func (p settingsPalette) saveButton(label string, saving, disabled bool, onClick func()) ui.Element {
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
	return shared.TextButton(caption, style, disabled, 10, onClick).Label(label)
}

type segmentOption struct {
	label, accessLabel string
	disabled           bool
}

func renderSegments(p settingsPalette, label string, selected *ui.Signal[int], fill bool, options []segmentOption, change func(int)) {
	parts := ui.SegmentedBase(selected)
	track := parts.Group.Label(label).Style(s.Align(s.Stretch), s.Height(settingsFieldHeight), s.Padding(2), s.Gap(2), s.Radius(6), s.Background(p.field), s.BorderWidth(1), s.BorderColor(p.inputBorder)).OnChange(func() { change(selected.Peek()) })
	if fill {
		track.Style(s.Width(s.Fill))
	}
	track.Children(func() {
		for i, opt := range options {
			access := opt.accessLabel
			if access == "" {
				access = opt.label
			}
			segment := parts.Segment().Label(access).Disabled(opt.disabled).Style(s.MinHeight(24), s.Radius(5), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pill)), s.Checked(s.Background(p.primaryBg)))
			if fill {
				// Let longer labels borrow space from shorter ones on narrow displays.
				width := ui.Current().ShapeText(opt.label, s.Of(s.FontSize(13), s.FontWeight(500)), 0).Width
				segment.Style(s.Width(0), s.Grow(1), s.MinWidth(width+6))
			} else {
				segment.Style(s.MinWidth(50), s.Padding(0, 8))
			}
			if opt.disabled {
				segment.Style(ui.LiveOpacity(.5))
			}
			segment.Children(func() {
				ui.Text(opt.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(func() s.Color {
					if selected.Get() == i {
						return p.onAccent
					}
					return p.fg
				}), s.SingleLine(true))
			})
		}
	})
}
