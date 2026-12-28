package settings

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func settingsTitle(p settingsPalette, title string, size float32) ui.Element {
	return ui.Text(title).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(p.fg))
}

func settingsDescription(message string, color s.Color) ui.Element {
	return ui.Text(message).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.5), s.TextColor(color))
}

func renderSettingsHeading(p settingsPalette, title, description string, size float32) {
	if description == "" {
		settingsTitle(p, title, size)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsHeadingGap)).Children(func() {
		settingsTitle(p, title, size)
		settingsDescription(description, p.muted)
	})
}

func renderSettingsSection(p settingsPalette, title, description string, rows func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		renderSettingsHeading(p, title, description, settingsSectionTitleSize)
		renderSettingsCard(p, rows)
	})
}

func renderSettingsCard(p settingsPalette, rows func()) {
	ui.Column().Style(s.Width(s.Fill), s.Radius(design.CardRadius), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: p.cardShadow}), s.Overflow(s.Clip)).Children(rows)
}

func renderSettingRow(p settingsPalette, title, sub string, divider bool, control func()) ui.Element {
	var row ui.Element
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		row = ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg))
				if sub != "" {
					ui.Text(sub).Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(p.muted))
				}
			})
			control()
		})
		if divider {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border))
		}
	})
	return row
}

// The row extends the pointer target. The switch owns keyboard and accessibility input.
func renderSwitchRow(p settingsPalette, title, help, label string, value *ui.Signal[bool], divider, disabled bool, change func(bool)) {
	row := renderSettingRow(p, title, help, divider, func() {
		ui.Switch(value, "").Label(label).Disabled(disabled).OnChange(func() { change(value.Peek()) })
	})
	if !disabled {
		row.Style(s.Cursor(s.CursorPointer)).OnClick(func() { value.Set(!value.Peek()); change(value.Peek()) })
	}
}

// Keep secondary actions outside the hit target that enables an online service.
func renderEngineOption(p settingsPalette, selected *ui.Signal[string], id, name, detail string, available bool, selectEngine, extra, edit func()) {
	active := func() bool { return selected.Get() == id }
	row := ui.Row().Key(id).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(0, 16, 0, 0))
	row.Style(s.Dynamic(func() s.Attr {
		if active() {
			return s.Background(p.selectedRow)
		}
		if available {
			return s.Hover(s.Background(p.rowHover))
		}
		return s.Attr{}
	}))
	weight := func() s.Weight {
		if active() {
			return 600
		}
		return 500
	}
	titleColor := func() s.Color {
		if active() {
			return p.accentText
		}
		return p.fg
	}
	row.Children(func() {
		// The edit action has a separate hit target so inspecting a service never enables it.
		target := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Padding(10, 0, 10, 16), s.Gap(10))
		if available {
			target.Style(s.Cursor(s.CursorPointer)).OnClick(func() {
				if selected.Peek() != id {
					selectEngine()
				}
			})
		}
		target.Children(func() {
			if available {
				ui.Radio(selected, id, "").Label("使用 " + name).Style(s.Cursor(s.CursorPointer)).OnChange(selectEngine)
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				title := ui.Text(name).Style(s.FontSize(13), s.FontWeight(weight), s.TextColor(titleColor), s.SingleLine(true), s.Ellipsis("…"))
				title.TooltipTruncated()

				sub := ui.Text(detail).Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
				sub.TooltipTruncated()
			})
		})
		if extra != nil {
			extra()
		}

		if edit != nil {
			p.button("编辑", false, edit).Label("编辑 " + name)
		} else if !available {
			ui.Text("不可用").Style(s.FontSize(12), s.TextColor(p.muted))
		}
	})
}
