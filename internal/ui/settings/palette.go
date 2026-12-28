package settings

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

type settingsPalette struct {
	panel          s.Color
	sidebar        s.Color
	modal          s.Color
	modalBorder    s.Color
	card           s.Color
	field          s.Color
	inputBg        s.Color
	inputBorder    s.Color
	control        s.Color
	selectedRow    s.Color
	selectedBorder s.Color
	rowHover       s.Color
	badgeBg        s.Color
	btnFace        s.Color
	btnHover       s.Color
	btnBorder      s.Color
	pill           s.Color
	hover          s.Color
	border         s.Color
	divider        s.Color
	tileBorder     s.Color
	cardShadow     s.Color
	btnShadow      s.Color
	fg             s.Color
	muted          s.Color
	placeholder    s.Color
	badgeInk       s.Color
	accent         s.Color
	accentText     s.Color
	accentSoft     s.Color
	primaryBg      s.Color
	onAccent       s.Color
	success        s.Color
	warning        s.Color
	error          s.Color
	selection      s.Color
}

// Resolve colors at paint time. A system appearance change must preserve
// the mounted editors, including their selection and IME composition.
var settingsColors = settingsPalette{
	panel:          s.LightDark(s.Hex(design.AppPanelLight), s.Hex(design.AppPanelDark)),
	sidebar:        s.LightDark(s.Hex("#f4f5f7"), s.Hex("#1b1c1f")),
	modal:          s.LightDark(s.Hex("#f5f6f9"), s.Hex("#242529")),
	modalBorder:    s.LightDark(s.Hex("#d8dce4"), s.Hex("#3b3d46")),
	card:           s.LightDark(s.Hex("#f7f8fa"), s.Hex("#27292e")),
	field:          s.LightDark(s.Hex("#eef0f4"), s.Hex("#1e1f23")),
	inputBg:        s.LightDark(s.Hex("#ffffff"), s.Hex("#1b1c20")),
	inputBorder:    s.LightDark(s.Hex("#d3d7e0"), s.Hex("#393b44")),
	control:        s.LightDark(s.Hex("#eceef2"), s.Hex(design.ControlDark)),
	selectedRow:    s.LightDark(s.Hex("#ffffff"), s.Hex("#34363e")),
	selectedBorder: s.LightDark(s.Hex("#e1e4ec"), s.Hex("#414450")),
	rowHover:       s.LightDark(s.Hex("#eff1f5"), s.Hex("#2d2f36")),
	badgeBg:        s.LightDark(s.Hex("#e8ebf1"), s.Hex("#34363e")),
	btnFace:        s.LightDark(s.Hex("#ffffff"), s.Hex("#313339")),
	btnHover:       s.LightDark(s.Hex("#f5f6f9"), s.Hex("#393b42")),
	btnBorder:      s.LightDark(s.Hex("#d3d7e0"), s.Hex("#43454f")),
	pill:           s.LightDark(s.Hex("#e5e7ec"), s.Hex(design.PillDark)),
	hover:          s.LightDark(s.Hex("#eaecef"), s.Hex("#35373e")),
	border:         s.LightDark(s.Hex("#e2e5ec"), s.Hex("#33353d")),
	divider:        s.LightDark(s.Hex("#e9ecf2"), s.Hex("#303239")),
	tileBorder:     s.LightDark(s.Hex("#e2e5ec"), s.Hex("#3a3c45")),
	cardShadow:     s.LightDark(s.RGBA(0, 0, 0, 0.035), s.RGBA(0, 0, 0, 0.22)),
	btnShadow:      s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(0, 0, 0, 0.24)),
	fg:             s.LightDark(s.Hex(design.AppTextLight), s.Hex(design.AppTextDark)),
	muted:          s.LightDark(s.Hex("#646971"), s.Hex("#9da1a8")),
	placeholder:    s.LightDark(s.Hex("#647081"), s.Hex("#969ca7")),
	badgeInk:       s.LightDark(s.Hex("#555a64"), s.Hex("#c0c4cc")),
	accent:         s.LightDark(s.Hex(design.AccentLight), s.Hex(design.AccentDark)),
	accentText:     s.LightDark(s.Hex(design.AccentTextLight), s.Hex(design.AccentTextDark)),
	accentSoft:     s.LightDark(s.Hex(design.AccentLight).Alpha(0.12), s.Hex(design.AccentDark).Alpha(0.16)),
	primaryBg:      s.LightDark(s.Hex(design.AccentTextLight), s.Hex(design.AccentDark)),
	onAccent:       s.LightDark(s.Hex(design.OnAccentLight), s.Hex(design.OnAccentDark)),
	success:        s.LightDark(s.Hex(design.SuccessLight), s.Hex(design.SuccessDark)),
	warning:        s.LightDark(s.Hex("#b45309"), s.Hex("#fbbf24")),
	error:          s.LightDark(s.Hex(design.ErrorLight), s.Hex(design.ErrorDark)),
	selection:      s.LightDark(s.Hex(design.SelectionLight).Alpha(design.SelectionOpacityLight), s.Hex(design.SelectionDark).Alpha(design.SelectionOpacityDark)),
}

var (
	lightSettingsTheme = settingsTheme(ui.LightTheme())
	darkSettingsTheme  = settingsTheme(ui.DarkTheme())
)

func settingsTheme(t *ui.Theme) *ui.Theme {
	p := settingsColors
	t.Background = t.Resolve(p.panel)
	t.Surface = t.Resolve(p.inputBg)
	t.SurfaceHover = t.Resolve(p.btnHover)
	t.SurfacePressed = t.Resolve(p.pill)
	t.Border = t.Resolve(p.inputBorder)
	t.Text = t.Resolve(p.fg)
	t.TextMuted = t.Resolve(p.muted)
	t.Accent = t.Resolve(p.accent)
	t.AccentText = t.Resolve(p.onAccent)
	t.Scrollbar = t.SurfacePressed
	if t.Dark {
		t.Scrollbar = s.Hex(design.ScrollbarDark)
	}
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Radius = 6
	t.Danger = t.Resolve(p.error)
	return t
}

func currentSettingsTheme() *ui.Theme {
	if ui.Current().Theme().Dark {
		return darkSettingsTheme
	}
	return lightSettingsTheme
}
