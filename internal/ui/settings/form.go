package settings

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func settingsTitle(c *ui.Context, p settingsPalette, title string, size float32) ui.Element {
	return ui.Text(c, title).FontSize(size).FontWeight(600).TextColor(p.fg)
}

func settingsDescription(c *ui.Context, message string, color ui.Color) ui.Element {
	return ui.Text(c, message).FillWidth().FontSize(12).LineHeight(1.5).TextColor(color)
}

func tooltipIfTruncated(text ui.Element, full string) {
	if text.Truncated() {
		text.Tooltip(full)
	}
}

func renderSettingsHeading(c *ui.Context, p settingsPalette, title, description string, size float32) {
	if description == "" {
		settingsTitle(c, p, title, size)
		return
	}
	ui.Column(c).FillWidth().Gap(settingsHeadingGap).Children(func() {
		settingsTitle(c, p, title, size)
		settingsDescription(c, description, p.muted)
	})
}

func renderSettingsSection(c *ui.Context, p settingsPalette, title, description string, rows func()) {
	ui.Column(c).FillWidth().Gap(settingsSectionGap).Children(func() {
		renderSettingsHeading(c, p, title, description, settingsSectionTitleSize)
		renderSettingsCard(c, p, rows)
	})
}

func renderSettingsCard(c *ui.Context, p settingsPalette, rows func()) {
	ui.Column(c).FillWidth().Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow).Clip().Children(rows)
}

func renderSettingRow(c *ui.Context, p settingsPalette, title, sub string, divider bool, control func()) ui.Element {
	var row ui.Element
	ui.Column(c).FillWidth().Children(func() {
		row = ui.Row(c).FillWidth().Padding(10, 16).AlignItems(ui.Center).Gap(16).Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.fg)
				if sub != "" {
					ui.Text(c, sub).FontSize(12).LineHeight(1.5).TextColor(p.muted)
				}
			})
			control()
		})
		if divider {
			ui.Box(c).FillWidth().Height(1).Background(p.border)
		}
	})
	return row
}

// The row extends the pointer target. The switch owns keyboard and accessibility input.
func renderSwitchRow(c *ui.Context, p settingsPalette, title, help, label string, on, divider, disabled bool, change func(bool)) {
	before := on
	row := renderSettingRow(c.Key(label), p, title, help, divider, func() {
		ui.Switch(c, &on).Label(label).Disabled(disabled).OnClick(func() { change(on) })
	})
	if !disabled {
		row.Cursor(ui.CursorPointer).OnClick(func() { change(!before) })
	}
}

// Keep secondary actions outside the hit target that enables an online service.
func renderEngineOption(c *ui.Context, p settingsPalette, selected, id, name, detail string, available bool, selectEngine, extra, edit func()) {
	active := selected == id
	choose := func() {
		if available && !active {
			selectEngine()
		}
	}
	row := ui.Row(c.Key(id)).FillWidth().AlignItems(ui.Center).Gap(12).Padding(0, 16, 0, 0)
	weight, titleColor := 500, p.fg
	if active {
		row.Background(p.selectedRow)
		weight, titleColor = 600, p.accentText
	} else if available && row.Hovered() {
		row.Background(p.rowHover)
	}
	row.Children(func() {
		// The edit action has a separate hit target so inspecting a service never enables it.
		target := ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Padding(10, 0, 10, 16).Gap(10)
		if available {
			target.Cursor(ui.CursorPointer).OnClick(choose)
		}
		target.Children(func() {
			if available {
				ui.Radio(c, &selected, id, "").Label("使用 " + name).Cursor(ui.CursorPointer).OnClick(choose)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				title := ui.Text(c, name).FontSize(13).FontWeight(weight).TextColor(titleColor).SingleLine().Ellipsis("…")
				tooltipIfTruncated(title, name)
				sub := ui.Text(c, detail).FontSize(12).LineHeight(1.5).TextColor(p.muted).SingleLine().Ellipsis("…")
				tooltipIfTruncated(sub, detail)
			})
		})
		if extra != nil {
			extra()
		}
		if edit != nil {
			p.button(c.Key("edit"), "编辑", false, edit).Label("编辑 " + name)
		} else if !available {
			ui.Text(c, "不可用").FontSize(12).TextColor(p.muted)
		}
	})
}
