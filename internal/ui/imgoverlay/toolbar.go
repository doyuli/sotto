package imgoverlay

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
	"sotto/internal/languages"
	"sotto/internal/ui/shared"
)

func glyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="` + path + `" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" fill="none"/></svg>`))
}

var (
	swapIcon        = glyph("M7 16 3 12 7 8M3 12H21M17 8 21 12 17 16")
	saveIcon        = glyph("M12 3.5V14.5M7 9.5 12 14.5 17 9.5M3.5 15V18.5Q3.5 20.5 5.5 20.5H18.5Q20.5 20.5 20.5 18.5V15")
	retranslateIcon = glyph("M20 12a8 8 0 1 1-2.34-5.66L20 8.5M20 3.5v5h-5")
)

type barColors struct {
	panel, edge, fg, muted, hover, active, accent, accentText, switchTrack, switchThumb ui.Color
}

func toolbarColors(dark bool) barColors {
	if dark {
		return barColors{
			panel:       ui.Hex(design.AppPanelDark),
			edge:        ui.Hex("#484b51"),
			fg:          ui.Hex(design.AppTextDark),
			muted:       ui.Hex(design.MutedDark),
			hover:       ui.Hex(design.PillDark),
			active:      ui.Hex("#273e59"),
			accent:      ui.Hex(design.AccentDark),
			accentText:  ui.Hex(design.AccentTextDark),
			switchTrack: ui.Hex("#4a4d54"),
			switchThumb: ui.Hex("#ffffff"),
		}
	}
	return barColors{
		panel:       ui.Hex(design.AppPanelLight),
		edge:        ui.Hex(design.BorderLight),
		fg:          ui.Hex(design.AppTextLight),
		muted:       ui.Hex("#5d6675"),
		hover:       ui.Hex("#eef1f5"),
		active:      ui.Hex("#e2efff"),
		accent:      ui.Hex(design.AccentLight),
		accentText:  ui.Hex(design.AccentTextLight),
		switchTrack: ui.Hex("#cbd2dc"),
		switchThumb: ui.Hex("#ffffff"),
	}
}

func shortcutTip(label, key string) string {
	if runtime.GOOS == "darwin" {
		return label + " (⌘" + key + ")"
	}
	return label + " (Ctrl+" + key + ")"
}

func (p *panel) renderToolbar(c *ui.Context) {
	colors := toolbarColors(c.Theme().Dark)
	bar := p.layout.bar
	busy := p.phase == phaseRecognizing || p.phase == phaseTranslating
	hasResult := p.transBitmap != nil

	sep := func() {
		ui.Box(c).Size(1, 18).Margin(0, 4).Background(colors.edge)
	}

	ui.Row(c.Key("toolbar")).Absolute().
		Left(float32(bar.X)).Top(float32(bar.Y)).Size(float32(bar.Width), float32(bar.Height)).
		Padding(0, 8).AlignItems(ui.Center).Gap(2).
		Background(colors.panel).Border(1, colors.edge).Radius(10).
		Shadow(0, 3, 12, 0, ui.Hex("#0c172b33")).
		IgnoreInput(p.drag || p.resizing != cornerNone).
		Children(func() {
			p.renderLangMenu(c.Key("source-lang"), colors, true, busy)
			p.renderSwapButton(c.Key("swap-lang"), colors)
			p.renderLangMenu(c.Key("target-lang"), colors, false, busy)

			sep()
			p.renderCompareToggle(c.Key("compare-toggle"), colors, !hasResult)
			sep()

			ui.Spacer(c)

			now := c.Now()
			p.renderBarIcon(c.Key("copy"), colors, shared.CopyIcon, "复制译图", shortcutTip("复制译图", "C"), !hasResult, func() {
				p.exportImage(false, now)
			})
			p.renderBarIcon(c.Key("save"), colors, saveIcon, "保存图片", shortcutTip("保存图片", "S"), !hasResult, func() {
				p.exportImage(true, now)
			})
			p.renderBarIcon(c.Key("retranslate"), colors, retranslateIcon, "重新翻译", "重新翻译", busy || len(p.regions) == 0, p.retranslate)
			p.renderBarIcon(c.Key("close"), colors, shared.CloseIcon, "关闭", "关闭 (Esc)", false, func() {
				p.win.Update(p.win.Close)
			})
		})
}

func (p *panel) renderLangMenu(c *ui.Context, colors barColors, source, disabled bool) {
	selected, label, autoLabel := p.targetLang, "目标语言", "自动互译"
	selectLang := p.setTargetLang
	if source {
		selected, label, autoLabel = p.sourceLang, "源语言", "自动检测"
		selectLang = p.setSourceLang
	}
	langName := func(code string) string {
		if code == "auto" {
			return autoLabel
		}
		return shared.LanguageName(code)
	}

	resolved := ""
	if source && selected == "auto" && p.detectedLang != "" {
		resolved = shared.LanguageName(p.detectedLang)
	} else if !source && selected == "auto" && p.resolvedTarget != "" {
		resolved = shared.LanguageName(p.resolvedTarget)
	}

	value := langName(selected)
	if resolved != "" {
		value = "自动 · " + resolved
	}

	btn := ui.ButtonBase(c).Label(label).Value(value).Disabled(disabled).
		Cursor(ui.CursorPointer).Height(26).Shrink(0).Radius(6).Padding(0, 6).Center()
	if !disabled && btn.Hovered() {
		btn.Background(colors.hover)
	}
	if disabled {
		btn.Opacity(0.48)
	}
	btn.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
			switch {
			case source && resolved != "":
				ui.RichText(c,
					ui.Span{Text: "自动 · ", Color: colors.muted},
					ui.Span{Text: resolved, Color: colors.accentText, Weight: 500},
				).FontSize(12).SingleLine()
			case !source && resolved != "":
				ui.RichText(c,
					ui.Span{Text: "自动 · ", Color: colors.muted},
					ui.Span{Text: resolved, Color: colors.fg, Weight: 500},
				).FontSize(12).SingleLine()
			case selected != "auto":
				ui.Text(c, value).FontSize(12).FontWeight(500).TextColor(colors.fg).SingleLine()
			default:
				ui.Text(c, value).FontSize(12).TextColor(colors.muted).SingleLine()
			}
			ui.Icon(c, shared.ChevronDown).Size(11, 11).TextColor(colors.muted)
		})
	})
	btn.Menu(func(m *ui.Menu) {
		codes := append([]string{"auto"}, languages.List...)
		for _, code := range codes {
			if m.Item(langName(code)).ID(code).Radio(code == selected).Chosen() {
				selectLang(code)
			}
		}
	})
}

func (p *panel) renderSwapButton(c *ui.Context, colors barColors) {
	disabled := !p.canSwapLanguages()
	btn := ui.ButtonBase(c).Label("交换语言").Tooltip("交换源语言与目标语言").Disabled(disabled).
		Cursor(ui.CursorPointer).Size(24, 24).Radius(6).Center().OnClick(p.swapLanguages)
	ink := colors.muted
	if disabled {
		btn.Opacity(0.4)
	} else if btn.Hovered() {
		btn.Background(colors.hover)
		ink = colors.fg
	}
	btn.Children(func() {
		ui.Icon(c, swapIcon).Size(14, 14).TextColor(ink)
	})
}

func (p *panel) renderCompareToggle(c *ui.Context, colors barColors, disabled bool) {
	btn := ui.ButtonBase(c).Label("对照").Tooltip("左右对照查看原图与译文").
		Role(ui.RoleToggleButton).Checked(p.compare).Disabled(disabled).
		Cursor(ui.CursorPointer).Height(26).Padding(0, 7).Radius(6).Center().
		OnClick(p.toggleCompare)
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Hovered() {
		btn.Background(colors.hover)
	}
	btn.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			textColor := colors.muted
			if p.compare && !disabled {
				textColor = colors.fg
			}
			ui.Text(c, "对照").FontSize(12).FontWeight(500).TextColor(textColor).SingleLine()

			trackBg := colors.switchTrack
			if p.compare {
				trackBg = colors.accent
			}
			ui.Box(c).Size(26, 14).Radius(7).Background(trackBg).Children(func() {
				thumbX := float32(2)
				if p.compare {
					thumbX = 14
				}
				ui.Box(c).Absolute().Left(thumbX).Top(2).Size(10, 10).Radius(5).Background(colors.switchThumb)
			})
		})
	})
}

func (p *panel) renderBarIcon(c *ui.Context, colors barColors, icon *ui.SVG, label, tip string, disabled bool, onClick func()) {
	btn := ui.ButtonBase(c).Label(label).Tooltip(tip).Disabled(disabled).
		Cursor(ui.CursorPointer).Size(26, 26).Radius(6).Center().OnClick(onClick)
	ink := colors.fg
	if disabled {
		btn.Opacity(0.4)
	} else if btn.Hovered() {
		btn.Background(colors.hover)
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(ink)
	})
}
