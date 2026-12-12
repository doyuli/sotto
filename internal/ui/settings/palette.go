package settings

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

type settingsPalette struct {
	dark           bool
	panel          ui.Color
	sidebar        ui.Color
	modal          ui.Color
	modalBorder    ui.Color
	card           ui.Color
	field          ui.Color
	inputBg        ui.Color
	inputBorder    ui.Color
	control        ui.Color
	selectedRow    ui.Color
	selectedBorder ui.Color
	rowHover       ui.Color
	badgeBg        ui.Color
	btnFace        ui.Color
	btnHover       ui.Color
	btnBorder      ui.Color
	pill           ui.Color
	hover          ui.Color
	border         ui.Color
	divider        ui.Color
	tileBorder     ui.Color
	cardShadow     ui.Color
	btnShadow      ui.Color
	fg             ui.Color
	muted          ui.Color
	placeholder    ui.Color
	badgeInk       ui.Color
	accent         ui.Color
	accentText     ui.Color
	accentSoft     ui.Color
	primaryBg      ui.Color
	onAccent       ui.Color
	success        ui.Color
	warning        ui.Color
	error          ui.Color
	selection      ui.Color
	theme          *ui.Theme
}

var lightSettingsPalette = func() settingsPalette {
	p := settingsPalette{
		dark:           false,
		panel:          ui.Hex(design.AppPanelLight),
		sidebar:        ui.Hex("#f4f5f7"),
		modal:          ui.Hex("#f5f6f9"),
		modalBorder:    ui.Hex("#d8dce4"),
		card:           ui.Hex("#f7f8fa"),
		field:          ui.Hex("#eef0f4"),
		inputBg:        ui.Hex("#ffffff"),
		inputBorder:    ui.Hex("#d3d7e0"),
		control:        ui.Hex("#eceef2"),
		selectedRow:    ui.Hex("#ffffff"),
		selectedBorder: ui.Hex("#e1e4ec"),
		rowHover:       ui.Hex("#eff1f5"),
		badgeBg:        ui.Hex("#e8ebf1"),
		btnFace:        ui.Hex("#ffffff"),
		btnHover:       ui.Hex("#f5f6f9"),
		btnBorder:      ui.Hex("#d3d7e0"),
		pill:           ui.Hex("#e5e7ec"),
		hover:          ui.Hex("#eaecef"),
		border:         ui.Hex("#e2e5ec"),
		divider:        ui.Hex("#e9ecf2"),
		tileBorder:     ui.Hex("#e2e5ec"),
		cardShadow:     ui.RGBA(0, 0, 0, 0.035),
		btnShadow:      ui.RGBA(0, 0, 0, 0.05),
		fg:             ui.Hex(design.AppTextLight),
		muted:          ui.Hex("#646971"),
		placeholder:    ui.Hex("#647081"),
		badgeInk:       ui.Hex("#555a64"),
		accent:         ui.Hex(design.AccentLight),
		accentText:     ui.Hex(design.AccentTextLight),
		accentSoft:     ui.Hex(design.AccentLight).Alpha(0.12),
		primaryBg:      ui.Hex(design.AccentTextLight),
		onAccent:       ui.Hex(design.OnAccentLight),
		success:        ui.Hex(design.SuccessLight),
		warning:        ui.Hex("#b45309"),
		error:          ui.Hex(design.ErrorLight),
		selection:      ui.Hex(design.SelectionLight).Alpha(design.SelectionOpacityLight),
	}
	t := ui.LightTheme()
	t.Background = p.panel
	t.Surface = p.inputBg
	t.SurfaceHover = p.btnHover
	t.SurfacePressed = p.pill
	t.Border = p.inputBorder
	t.Text = p.fg
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentText = p.onAccent
	t.Scrollbar = p.pill
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Radius = 6
	t.Danger = p.error
	p.theme = t
	return p
}()

var darkSettingsPalette = func() settingsPalette {
	p := settingsPalette{
		dark:           true,
		panel:          ui.Hex(design.AppPanelDark),
		sidebar:        ui.Hex("#1b1c1f"),
		modal:          ui.Hex("#242529"),
		modalBorder:    ui.Hex("#3b3d46"),
		card:           ui.Hex("#27292e"),
		field:          ui.Hex("#1e1f23"),
		inputBg:        ui.Hex("#1b1c20"),
		inputBorder:    ui.Hex("#393b44"),
		control:        ui.Hex(design.ControlDark),
		selectedRow:    ui.Hex("#34363e"),
		selectedBorder: ui.Hex("#414450"),
		rowHover:       ui.Hex("#2d2f36"),
		badgeBg:        ui.Hex("#34363e"),
		btnFace:        ui.Hex("#313339"),
		btnHover:       ui.Hex("#393b42"),
		btnBorder:      ui.Hex("#43454f"),
		pill:           ui.Hex(design.PillDark),
		hover:          ui.Hex("#35373e"),
		border:         ui.Hex("#33353d"),
		divider:        ui.Hex("#303239"),
		tileBorder:     ui.Hex("#3a3c45"),
		cardShadow:     ui.RGBA(0, 0, 0, 0.22),
		btnShadow:      ui.RGBA(0, 0, 0, 0.24),
		fg:             ui.Hex(design.AppTextDark),
		muted:          ui.Hex("#9da1a8"),
		placeholder:    ui.Hex("#969ca7"),
		badgeInk:       ui.Hex("#c0c4cc"),
		accent:         ui.Hex(design.AccentDark),
		accentText:     ui.Hex(design.AccentTextDark),
		accentSoft:     ui.Hex(design.AccentDark).Alpha(0.16),
		primaryBg:      ui.Hex(design.AccentDark),
		onAccent:       ui.Hex(design.OnAccentDark),
		success:        ui.Hex(design.SuccessDark),
		warning:        ui.Hex("#fbbf24"),
		error:          ui.Hex(design.ErrorDark),
		selection:      ui.Hex(design.SelectionDark).Alpha(design.SelectionOpacityDark),
	}
	t := ui.DarkTheme()
	t.Background = p.panel
	t.Surface = p.inputBg
	t.SurfaceHover = p.btnHover
	t.SurfacePressed = p.pill
	t.Border = p.inputBorder
	t.Text = p.fg
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentText = p.onAccent
	t.Scrollbar = ui.Hex(design.ScrollbarDark)
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Radius = 6
	t.Danger = p.error
	p.theme = t
	return p
}()

func settingsPaletteForTheme(t *ui.Theme) settingsPalette {
	if t != nil && t.Dark {
		return darkSettingsPalette
	}
	return lightSettingsPalette
}
