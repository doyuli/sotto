package settings

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/keys"
	"sotto/internal/languages"
	"sotto/internal/mdict"
	"sotto/internal/naming"
	"sotto/internal/platform"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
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
		muted:          ui.Hex("#6b7079"),
		placeholder:    ui.Hex("#99a0ab"),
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
		placeholder:    ui.Hex("#686c75"),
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

type Tab string

const (
	TabGeneral  Tab = "general"
	TabServices Tab = "services"
	TabHotkeys  Tab = "hotkeys"
	TabNaming   Tab = "naming"
)

type settingsNavItem struct {
	id    Tab
	label string
}

var settingsNavItems = []settingsNavItem{
	{id: TabGeneral, label: "通用"},
	{id: TabServices, label: "翻译服务"},
	{id: TabHotkeys, label: "快捷键"},
	{id: TabNaming, label: "命名转换"},
}

type serviceCredentialField struct {
	name        string
	label       string
	placeholder string
}

var serviceCredentialFields = map[string][]serviceCredentialField{
	"deepl":       {{name: keys.DeeplKey, label: "API Key", placeholder: "免费版以 :fx 结尾"}},
	"openai":      {{name: keys.OpenAIKey, label: "API Key", placeholder: "sk-…"}},
	"siliconflow": {{name: keys.SiliconFlowKey, label: "API Key", placeholder: "硅基流动控制台 API Key"}},
	"zhipu":       {{name: keys.ZhipuKey, label: "API Key", placeholder: "智谱开放平台 API Key"}},
	"baidu": {
		{name: keys.BaiduAppID, label: "APP ID", placeholder: "控制台 APP ID"},
		{name: keys.BaiduKey, label: "密钥", placeholder: "控制台密钥"},
	},
	"volcengine": {
		{name: keys.VolcAccessKey, label: "Access Key ID", placeholder: "AKLT…"},
		{name: keys.VolcSecretKey, label: "Secret Access Key", placeholder: "控制台生成的密钥"},
	},
	"tencent": {
		{name: keys.TencentSecretID, label: "SecretId", placeholder: "AKID…"},
		{name: keys.TencentSecretKey, label: "SecretKey", placeholder: "控制台密钥"},
	},
	"youdao": {
		{name: keys.YoudaoAppKey, label: "应用 ID", placeholder: "控制台 appKey"},
		{name: keys.YoudaoSecret, label: "应用密钥", placeholder: "控制台密钥"},
	},
	"azure": {
		{name: keys.AzureKey, label: "订阅密钥", placeholder: "Key 1 或 Key 2"},
		{name: keys.AzureRegion, label: "区域", placeholder: "如 eastasia"},
	},
	"magpie":          nil,
	"google":          nil,
	"index-translate": nil,
	"youdaoweb":       nil,
	"dictionary":      nil,
}

var serviceNotes = map[string]string{
	"siliconflow": "需实名认证，费用及限流以平台为准",
	"zhipu":       "费用及限流以平台为准",
	"baidu":       "需开通「通用文本翻译」",
	"volcengine":  "需开通「机器翻译」并授权 Access Key",
}

var defaultServiceSettings = config.Default().Services

type copyFormatOption struct {
	style   string
	label   string
	example string
}

var settingsCopyFormats = []copyFormatOption{
	{style: naming.LowerCamel, label: "小驼峰", example: "userName"},
	{style: naming.UpperCamel, label: "大驼峰", example: "UserName"},
	{style: naming.Snake, label: "下划线", example: "user_name"},
	{style: naming.Constant, label: "常量", example: "USER_NAME"},
	{style: naming.Kebab, label: "短横线", example: "user-name"},
}

const (
	settingsContentPadding   = 24
	settingsPageGap          = 16
	settingsSectionGap       = 8
	settingsHeadingGap       = 4
	settingsPageTitleSize    = 18
	settingsSectionTitleSize = 16
)

func (v *View) Render(c *ui.Context) {
	p := settingsPaletteForTheme(c.Theme())
	c.SetTheme(p.theme)

	v.mu.Lock()
	toastMsg := v.pendingToast
	v.pendingToast = ""
	active := v.activeTab
	v.mu.Unlock()

	if toastMsg != "" {
		c.Toast(toastMsg)
	}

	c.Root().Background(p.panel).Padding(0).Children(func() {
		ui.Row(c).Fill().Children(func() {
			v.renderSidebar(c, p, active)
			ui.Box(c).Width(1).FillHeight().Background(p.border)
			if active == TabServices {
				v.renderServices(c, p)
			} else {
				ui.Scroll(c).Grow(1).FillHeight().Children(func() {
					ui.Column(c).FillWidth().Padding(settingsContentPadding).Gap(settingsPageGap).Children(func() {
						switch active {
						case TabGeneral:
							v.renderGeneral(c, p)
						case TabHotkeys:
							v.renderHotkeys(c, p)
						case TabNaming:
							v.renderNaming(c, p)
						}
					})
				})
			}
		})
		v.renderHistoryConfirmation(c, p)
		v.renderAddServiceDialog(c, p)
		v.renderDeleteServiceConfirmation(c, p)
	})
}

func (v *View) renderSidebar(c *ui.Context, p settingsPalette, active Tab) {
	ui.Column(c).Width(164).FillHeight().Background(p.sidebar).Padding(16, 12).Gap(4).Children(func() {
		for _, item := range settingsNavItems {
			isActive := item.id == active
			btn := ui.ButtonBase(c).
				Label(item.label).
				Cursor(ui.CursorPointer).
				FillWidth().
				Radius(7).
				Padding(8, 10)
			if isActive {
				btn.Background(p.selectedRow)
			} else if btn.Hovered() {
				btn.Background(p.rowHover)
			}
			if btn.Clicked() {
				v.SetActiveTab(item.id)
			}
			btn.Children(func() {
				color := p.muted
				weight := 400
				if isActive {
					color = p.accentText
					weight = 600
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					barColor := ui.Transparent
					if isActive {
						barColor = p.accent
					}
					ui.Box(c).Size(3, 14).Radius(999).Background(barColor)
					ui.Text(c, item.label).FontSize(13).FontWeight(weight).TextColor(color).SingleLine()
				})
			})
		}
	})
}

var targetLanguageOptions = append([]string{"auto"}, languages.List...)

func targetLanguageLabel(code string) string {
	if code == "auto" {
		return "自动（中文↔英文）"
	}
	return shared.LanguageName(code)
}

var trayClickActionLabels = map[string]string{
	config.TrayActionPanel:    "翻译面板",
	config.TrayActionOcr:      "截图翻译",
	config.TrayActionHistory:  "翻译历史",
	config.TrayActionMenu:     "托盘菜单",
	config.TrayActionSettings: "设置",
}

func trayClickActionLabel(action string) string {
	if label, ok := trayClickActionLabels[action]; ok {
		return label
	}
	return trayClickActionLabels[config.TrayActionPanel]
}

func (v *View) renderGeneral(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings
	openAtLogin, savingOpenAtLogin := cfg.OpenAtLogin, v.savingOpenAtLogin
	globalInstructions, savingGlobalInstructions := v.globalInstructionsDraft, v.savingGlobalInstructions
	loginStateKnown := v.actions.ReadOpenAtLogin == nil || v.openAtLogin != nil
	if v.openAtLogin != nil && !savingOpenAtLogin {
		openAtLogin = *v.openAtLogin
	}
	v.mu.Unlock()

	renderSettingsHeading(c, p, "通用", "", settingsPageTitleSize)

	renderSettingsSection(c, p, "翻译行为", "", func() {
		v.renderSettingRow(c, p, "默认翻译到", "未指定目标时气泡首选的翻译语言", true, func() {
			renderGeneralSelect(c.Key("target-language"), p, cfg.TargetLanguage, targetLanguageOptions, targetLanguageLabel, "选择默认翻译语言", "默认翻译语言选项", false, func(code string) {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.TargetLanguage = code
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			})
		})

		v.renderSettingRow(c, p, "正文字号", "应用于气泡、词典和简约浮层", true, func() {
			currentSize := config.NormalizeBodyFontSize(cfg.BodyFontSize)
			size := float64(currentSize)
			ui.Column(c).Width(176).Shrink(0).Children(func() {
				ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "译文示例").Grow(1).FontSize(float32(currentSize)).TextColor(p.fg).SingleLine().AccessHidden(true)
					ui.Text(c, fmt.Sprintf("%d DIP", currentSize)).FontSize(12).TextColor(p.muted).SingleLine().AccessHidden(true)
				})
				ui.StepSlider(c.Key("body-font-size"), &size, config.MinBodyFontSize, config.MaxBodyFontSize, 1).
					FillWidth().Label("调整正文字号").Cursor(ui.CursorPointer).
					OnChange(func() { v.setBodyFontSize(int(size)) })
			})
		})

		minimalTranslation := cfg.MinimalTranslation
		v.renderSettingRow(c, p, "简约翻译模式", "划词和截图时仅显示译文，使用排在首位的已启用服务", true, func() {
			ui.Switch(c, &minimalTranslation).Label("切换简约翻译模式").OnClick(func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				next := v.settings
				next.MinimalTranslation = minimalTranslation
				v.enqueueToggleLocked(next, minimalTranslation, v.actions.SaveMinimalTranslation)
			})
		})

		minimalAutoHide := cfg.MinimalAutoHide
		v.renderSettingRow(c, p, "简约浮层自动隐藏", "浮层失去焦点时隐藏", true, func() {
			ui.Switch(c, &minimalAutoHide).Label("切换简约浮层自动隐藏").OnClick(func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				next := v.settings
				next.MinimalAutoHide = minimalAutoHide
				v.enqueueSaveLocked(next)
			})
		})

		autoHide := cfg.Bubble.AutoHide
		v.renderSettingRow(c, p, "气泡失焦自动隐藏", "未钉住的气泡失去焦点即隐藏", true, func() {
			sw := ui.Switch(c, &autoHide).Label("切换气泡失焦自动隐藏")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.Bubble.AutoHide = autoHide
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})

		selectionButton := cfg.SelectionButton
		v.renderSettingRow(c, p, "划词后显示翻译按钮", "用鼠标选中文字后，点击选区旁的按钮翻译", true, func() {
			ui.Switch(c.Key("selection-button"), &selectionButton).Label("切换划词翻译按钮").OnClick(func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				next := v.settings
				next.SelectionButton = selectionButton
				v.enqueueSaveLocked(next)
			})
		})

		protectClipboard := cfg.ProtectClipboard
		v.renderSettingRow(c, p, "划词时保护剪贴板", "需要模拟复制时，若无法备份剪贴板，将跳过本次取词", true, func() {
			ui.Switch(c.Key("protect-clipboard"), &protectClipboard).Label("切换划词剪贴板保护").OnClick(func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				next := v.settings
				next.ProtectClipboard = protectClipboard
				v.enqueueSaveLocked(next)
			})
		})

		value := cfg.Services.GlobalPrompt()
		if globalInstructions != nil {
			value = *globalInstructions
		}
		ui.Box(c.Key("global-translation-instructions")).FillWidth().Padding(13, 16).Children(func() {
			renderTranslationInstructions(c.Key("editor"), p, 136, 16, "全局自定义翻译指令", "各 AI 服务可单独设置",
				value, savingGlobalInstructions, v.editGlobalTranslationInstructions, func() {
					ui.Row(c.Key("actions")).FillWidth().Justify(ui.End).Children(func() {
						v.renderSecondaryButtonDisabled(c, p, "保存指令", "保存全局翻译指令",
							globalInstructions == nil || savingGlobalInstructions || v.actions.SaveGlobalInstructions == nil,
							v.saveGlobalTranslationInstructions)
					})
				})
		})
	})

	renderSettingsSection(c, p, "应用", "", func() {
		v.renderSettingRow(c, p, "主题", "", true, func() {
			type themeOption struct {
				value string
				label string
			}
			options := []themeOption{
				{config.ThemeSystem, "系统"},
				{config.ThemeLight, "浅色"},
				{config.ThemeDark, "深色"},
			}
			selected := slices.IndexFunc(options, func(option themeOption) bool { return option.value == cfg.Theme })
			segments := ui.SegmentedBase(c.Key("theme"), &selected, len(options))
			track := segments.Track.Label("主题").AlignItems(ui.Stretch).
				Padding(2).Gap(2).Radius(6).Background(p.field).Border(1, p.inputBorder)
			track.Children(func() {
				for i, option := range options {
					segment := segments.Segment(i).Label(option.label).Cursor(ui.CursorPointer).
						MinWidth(50).MinHeight(24).Padding(2, 8, 4).Radius(5)
					ink := p.fg
					switch {
					case i == selected:
						segment.Background(p.primaryBg)
						ink = p.onAccent
					case segment.Pressed():
						segment.Background(p.pill)
					case segment.Hovered():
						segment.Background(p.hover)
					}
					segment.Children(func() {
						ui.Text(c, option.label).FontSize(13).FontWeight(500).TextColor(ink).SingleLine()
					})
				}
			})
			if track.Changed() {
				v.mu.Lock()
				next := v.settings
				next.Theme = options[selected].value
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})

		v.renderSettingRow(c, p, "开机自启", "登录后常驻托盘", true, func() {
			ui.Switch(c, &openAtLogin).Label("切换开机自启").Disabled(!loginStateKnown || savingOpenAtLogin).OnClick(func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				v.enqueueOpenAtLoginLocked(openAtLogin)
			})
		})

		v.renderSettingRow(c, p, "点击托盘图标", "左键点击托盘图标时执行，右键打开菜单", true, func() {
			renderGeneralSelect(c.Key("tray-click-action"), p, cfg.TrayClickAction, config.TrayClickActions, trayClickActionLabel, "选择点击托盘图标动作", "点击托盘图标选项", false, func(action string) {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.TrayClickAction = action
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			})
		})

		autoUpdate := cfg.AutoUpdate
		v.renderSettingRow(c, p, "自动更新", platform.UpdateDescription(), false, func() {
			sw := ui.Switch(c, &autoUpdate).Label("切换自动更新")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.AutoUpdate = autoUpdate
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})
	})
	v.renderHistorySettings(c, p, cfg.History)
	if version := mygo.App.Version(); version != "" {
		ui.Text(c, "Sotto v"+version).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(p.muted)
	}
}

const instructionVariables = "{source} 源语言  {target} 目标语言  {text} 原文"

func renderTranslationInstructions(c *ui.Context, p settingsPalette, labelWidth, gap float32, title, help string, value config.Prompt, disabled bool, onChange func(config.Prompt), footer func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(gap).Children(func() {
		ui.Column(c).Width(labelWidth).Padding(6, 0, 0, 0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.fg)
			ui.Text(c, help).FontSize(12).LineHeight(1.5).TextColor(p.muted)
		})
		renderTranslationInstructionsInput(c, p, title, value, 4, true, disabled, false, onChange, footer)
	})
}

func renderStackedTranslationInstructions(c *ui.Context, p settingsPalette, title, help string, value config.Prompt, minLines int, disabled, inheritedOverride bool, onChange func(config.Prompt)) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.fg)
		renderTranslationInstructionsInput(c, p, title, value, minLines, false, disabled, inheritedOverride, onChange, nil)
		ui.Text(c, help).FontSize(11.5).TextColor(p.muted)
	})
}

func renderTranslationInstructionsInput(c *ui.Context, p settingsPalette, title string, value config.Prompt, minLines int, growWidth, disabled, inheritedOverride bool, onChange func(config.Prompt), footer func()) {
	col := ui.Column(c).FillWidth().Gap(8)
	if growWidth {
		col.Grow(1).MinWidth(0)
	}
	col.Children(func() {
		input := ui.TextArea(c.Key("input"), &value.Text).
			Label("编辑"+title).
			Placeholder("例如：\n保留专业术语与代码标识符原文\n将 workspace 统一译为「工作区」").
			PlaceholderColor(p.placeholder).
			Disabled(disabled).
			FillWidth().
			MinHeight(0).
			Lines(minLines, 6).
			Padding(7, 10).
			Radius(6).
			FontSize(13)
		if input.Changed() && !disabled {
			onChange(value)
		}
		ui.Text(c, instructionVariables).FontSize(11.5).TextColor(p.muted)
		ui.Row(c.Key("override")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "覆盖内置提示词").FontSize(13).TextColor(p.fg).Grow(1)
			blank := strings.TrimSpace(value.Text) == ""
			on := value.Override
			if blank {
				on = inheritedOverride
			}
			ui.Switch(c.Key("switch"), &on).Label("切换覆盖内置提示词").Disabled(disabled || blank).OnClick(func() {
				value.Override = on
				onChange(value)
			})
		})
		if footer != nil {
			footer()
		}
	})
}

func settingsTitle(c *ui.Context, p settingsPalette, title string, size float32) ui.Element {
	return ui.Text(c, title).FontSize(size).FontWeight(600).TextColor(p.fg)
}

func settingsDescription(c *ui.Context, message string, color ui.Color) ui.Element {
	return ui.Text(c, message).FillWidth().FontSize(12).LineHeight(1.5).TextColor(color)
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
		ui.Column(c).FillWidth().Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow).Clip().Children(rows)
	})
}

func renderGeneralSelect(c *ui.Context, p settingsPalette, current string, options []string, labelOf func(string) string, triggerLabel, popupLabel string, disabled bool, onChange func(string)) {
	selected := current
	parts := ui.SelectBase(c, &selected)
	trigger := parts.Trigger.Label(triggerLabel).Disabled(disabled).
		Cursor(ui.CursorPointer).MinWidth(176).
		Padding(5, 9).Radius(6).Background(p.inputBg).Border(1, p.inputBorder)
	trigger.OnChange(func() { onChange(selected) })
	if trigger.Hovered() {
		trigger.Background(p.btnHover)
	}
	trigger.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, labelOf(selected)).Grow(1).FontSize(12).TextColor(p.fg).SingleLine()
			ui.Icon(c, shared.ChevronDown).Size(12, 12).TextColor(p.muted)
		})
	})
	parts.Popup(func(panel ui.Element) {
		// Match the popup width to the committed trigger width.
		bounds := trigger.Bounds()
		shared.StylePopup(panel.Label(popupLabel).Width(bounds.W), p.panel, p.border)
		_, windowH := c.Size()
		room := max(bounds.Y-8, windowH-bounds.Y-bounds.H-8)
		ui.Scroll(c).Height(min(float32(len(options))*30, max(30, room-10))).Children(func() {
			for _, opt := range options {
				item := parts.Item(opt).Height(30).Padding(0, 8).Radius(6).Cursor(ui.CursorPointer)
				if item.Highlighted() {
					item.Background(p.hover)
				} else if opt == selected {
					item.Background(p.control)
				}
				item.Children(func() { ui.Text(c, labelOf(opt)).FontSize(12).TextColor(p.fg).SingleLine() })
			}
		})
	})
}

func (v *View) renderSettingRow(c *ui.Context, p settingsPalette, title, sub string, divider bool, control func()) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).FillWidth().Padding(13, 16).AlignItems(ui.Center).Gap(16).Children(func() {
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
}

func (v *View) renderServices(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	loaded := v.credentialsLoaded
	credErr := v.credentialErrors[""]
	readingCredentials := v.credentialReads[""]
	loading := !loaded && readingCredentials && credErr == ""
	cfg := v.settings

	var enabledNames, configuredDisabled, keylessDisabled []string
	for _, svc := range cfg.Services.Order {
		if !cfg.Services.KnowsService(svc) {
			continue
		}
		if v.serviceOnLocked(svc) {
			enabledNames = append(enabledNames, svc)
			continue
		}
		// Keep available rows together so later enabled rows cannot push them down.
		if loading {
			continue
		}
		keyless := len(credentialFieldsFor(svc)) == 0
		if (!loaded && !keyless && !slices.Contains(v.credentials.Configured, svc)) || v.needsServiceSetupLocked(svc) {
			continue
		}
		if keyless && svc != "magpie" {
			keylessDisabled = append(keylessDisabled, svc)
		} else {
			configuredDisabled = append(configuredDisabled, svc)
		}
	}
	disabledNames := append(configuredDisabled, keylessDisabled...)

	displayEnabled := enabledNames
	if sameServiceSet(enabledNames, v.drag.preview) {
		displayEnabled = v.drag.preview
	} else if len(v.drag.preview) != 0 {
		v.drag.clear()
	}

	var loadUsage, refreshMDict, refreshMagpie bool
	selected := v.selectedService
	inLeftList := slices.Contains(enabledNames, selected) || slices.Contains(disabledNames, selected)
	waitingForCredentials := !loaded && (loading || len(credentialFieldsFor(selected)) != 0)
	keepSelection := waitingForCredentials && cfg.Services.KnowsService(selected)
	if !inLeftList && !keepSelection {
		switch {
		case len(enabledNames) > 0:
			selected = enabledNames[0]
		case len(disabledNames) > 0:
			selected = disabledNames[0]
		default:
			selected = ""
		}
		v.selectedService = selected
		loadUsage = selected == "deepl" && slices.Contains(v.credentials.Stored, keys.DeeplKey)
		refreshMDict = selected == "dictionary"
		refreshMagpie = selected == "magpie"
	}

	canDelete := v.canDeleteServiceLocked(selected)
	v.mu.Unlock()

	if loadUsage {
		v.loadDeeplUsageAsync()
	}
	if refreshMDict {
		v.RefreshMDictBooks()
	}
	if refreshMagpie {
		v.RefreshMagpieAsync()
	}

	ui.Column(c).Grow(1).FillHeight().Padding(settingsContentPadding).Gap(settingsPageGap).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(settingsHeadingGap).Children(func() {
				settingsTitle(c, p, "翻译服务", settingsPageTitleSize)
				message, color := "开启的服务将在翻译时使用，拖动已启用服务的序号可调整结果顺序", p.muted
				if credErr != "" {
					message, color = credErr, p.error
				}
				subtitle := settingsDescription(c, message, color).SingleLine().Ellipsis("…")
				if subtitle.Truncated() {
					subtitle.Tooltip(message)
				}
			})
			if credErr != "" {
				v.renderSecondaryButtonDisabled(c.Key("retry-credentials"), p, "重试", "重试", readingCredentials, v.RefreshCredentialsAsync)
			}
		})
		ui.Row(c.Key("service-columns")).Grow(1).FillWidth().Gap(14).Children(func() {
			v.renderServicesMasterColumn(c, p, cfg, displayEnabled, disabledNames, loaded, selected, canDelete)
			v.renderServicesDetailColumn(c, p, cfg, enabledNames, selected, loading)
		})
	})
}

func (v *View) renderServicesMasterColumn(c *ui.Context, p settingsPalette, cfg config.Settings, displayEnabled, disabledNames []string, loaded bool, selected string, canDelete bool) {
	selectedTitle := ""
	if selected != "" {
		selectedTitle = shared.ServiceDisplayName(cfg.Services, selected)
	}
	removeLabel := "移除服务"
	if canDelete && selectedTitle != "" {
		removeLabel = "删除" + selectedTitle
	}

	ui.Column(c).Width(224).Shrink(0).FillHeight().Gap(10).Children(func() {
		ui.Column(c).Grow(1).FillWidth().Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow).Clip().Children(func() {
			ui.Scroll(c.Key("service-list-scroll")).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Padding(8).Gap(settingsSectionGap).Children(func() {
					v.renderLeftEnabledGroup(c, p, cfg, displayEnabled, loaded, selected)
					if len(disabledNames) > 0 {
						ui.Box(c).FillWidth().Height(1).Background(p.divider)
						v.renderLeftGroupHeader(c, p, "可启用", len(disabledNames), "")
						ui.Column(c.Key("configurable-list")).FillWidth().Gap(2).Children(func() {
							for _, svc := range disabledNames {
								v.renderLeftServiceRow(c.Key("svc:"+svc), p, cfg, svc, false, 0, nil, selected == svc)
							}
						})
					}
				})
			})
		})

		ui.Row(c).FillWidth().Height(28).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("master-actions")).Height(26).Radius(6).Background(p.btnFace).Border(1, p.btnBorder).Shadow(0, 1, 2, 0, p.btnShadow).Clip().Children(func() {
				addBtn := ui.ButtonBase(c.Key("add-service")).
					Label("添加服务").
					Tooltip("添加服务").
					Width(30).
					FillHeight().
					Center().
					Cursor(ui.CursorPointer)
				if addBtn.Hovered() {
					addBtn.Background(p.btnHover)
				}
				addBtn.OnClick(v.openAddService)
				addBtn.Children(func() {
					ui.Icon(c, shared.PlusIcon).Size(12, 12).TextColor(p.fg)
				})

				ui.Box(c).Width(1).FillHeight().Background(p.divider)

				removeBtn := ui.ButtonBase(c.Key("remove-service")).
					Label(removeLabel).
					Tooltip("移除所选服务").
					Disabled(!canDelete).
					Width(30).
					FillHeight().
					Center().
					Cursor(ui.CursorPointer)
				if !canDelete {
					removeBtn.Opacity(0.35)
				} else if removeBtn.Hovered() {
					removeBtn.Background(p.btnHover)
				}
				removeBtn.OnClick(func() { v.promptDeleteService(selected) })
				removeBtn.Children(func() {
					ui.Icon(c, shared.MinusIcon).Size(12, 12).TextColor(p.fg)
				})
			})
		})
	})
}

func (v *View) renderLeftGroupHeader(c *ui.Context, p settingsPalette, title string, count int, hint string) {
	ui.Row(c).FillWidth().Padding(4, 6, 0, 6).AlignItems(ui.Center).Gap(6).Children(func() {
		settingsTitle(c, p, title, settingsSectionTitleSize).SingleLine()
		ui.Text(c, fmt.Sprintf("· %d", count)).FontSize(12).TextColor(p.muted).SingleLine()
		if hint != "" && count > 0 {
			ui.Spacer(c)
			ui.Text(c, hint).FontSize(11).TextColor(p.muted).SingleLine()
		}
	})
}

func (v *View) renderLeftEnabledGroup(c *ui.Context, p settingsPalette, cfg config.Settings, displayEnabled []string, loaded bool, selected string) {
	title := "已启用"
	if !loaded {
		if len(displayEnabled) == 0 {
			return
		}
		title = "已确认启用"
	}
	hint := "拖动排序"
	if cfg.MinimalTranslation {
		hint = "简约用首位"
	}
	v.renderLeftGroupHeader(c, p, title, len(displayEnabled), hint)
	if len(displayEnabled) == 0 {
		ui.Text(c, "还没有启用的服务，可开启下方服务或点击左下角「+」添加").Padding(6, 6).FontSize(12).LineHeight(1.45).TextColor(p.muted)
		return
	}
	anyDragging := false
	hoveredTarget := ""
	listCol := ui.Column(c.Key("enabled-list")).FillWidth().Gap(2)
	if droppedSvc, ok := ui.Drop[string](listCol); ok && droppedSvc != "" {
		v.mu.Lock()
		v.finishDragLocked()
		v.mu.Unlock()
	}
	listCol.Children(func() {
		for i, svc := range displayEnabled {
			draggingRow, overRow := v.renderLeftServiceRow(c.Key("svc:"+svc), p, cfg, svc, true, i+1, displayEnabled, selected == svc)
			if draggingRow {
				anyDragging = true
			}
			if overRow != "" {
				hoveredTarget = overRow
			}
		}
	})
	v.mu.Lock()
	if hoveredTarget == "" {
		v.drag.target = ""
	}
	if !anyDragging && v.drag.preview != nil {
		v.drag.clear()
	}
	v.mu.Unlock()
}

func (v *View) renderLeftServiceRow(c *ui.Context, p settingsPalette, cfg config.Settings, svc string, enabled bool, position int, displayEnabled []string, isSelected bool) (bool, string) {
	title := shared.ServiceDisplayName(cfg.Services, svc)
	fields := credentialFieldsFor(svc)
	keyless := len(fields) == 0

	v.mu.Lock()
	credentialError := v.credentialErrors[svc] != ""
	isConfigured := keyless || slices.Contains(v.credentials.Configured, svc)
	magpieHint := ""
	if svc == "magpie" {
		isConfigured, magpieHint = v.magpieReadinessLocked()
	}
	_, dirty := v.serviceDrafts[svc]
	busy := v.serviceSaving[svc]
	missingBook := svc == "dictionary" && slices.ContainsFunc(v.mdictBooks, func(book mdict.Book) bool { return book.Unavailable })
	toggle := v.serviceToggles[svc]
	if toggle == nil {
		toggle = &ui.Handle{}
		v.serviceToggles[svc] = toggle
	}
	dragAnimating := v.drag.preview != nil
	v.mu.Unlock()

	subHint := ""
	subColor := p.muted
	switch {
	case busy:
		subHint = "正在保存…"
	case dirty:
		subHint, subColor = "有未保存的更改", p.accentText
	case credentialError:
		subHint, subColor = "凭证待确认", p.warning
	case svc == "magpie" && !isConfigured:
		subHint = magpieHint
	case !isConfigured:
		subHint, subColor = "需补全凭证", p.warning
	case missingBook:
		subHint, subColor = "词典需定位", p.warning
	}

	row := ui.ButtonBase(c).Label(title).Justify(ui.Start).
		FillWidth().
		MinHeight(34).
		Padding(5, 8).
		Radius(7).
		Border(1, ui.Transparent).
		AlignItems(ui.Center).
		Gap(7).
		Cursor(ui.CursorPointer)
	if isSelected {
		row.Background(p.selectedRow).Border(1, p.selectedBorder).Shadow(0, 1, 2, 0, p.cardShadow)
	} else if row.Hovered() {
		row.Background(p.rowHover)
	}
	if dragAnimating {
		row.Transition(ui.ElementTransition{Duration: design.StateTransition, Ease: ui.EaseOut})
	}
	row.OnClick(func() { v.selectService(svc) })

	dragging := false
	overTarget := ""
	if enabled {
		row.Drag(svc)
		if row.Dragging() {
			dragging = true
			row.Opacity(0.4).Background(p.accentSoft)
		} else {
			if droppedSvc, ok := ui.Drop[string](row); ok && droppedSvc != "" {
				v.mu.Lock()
				v.finishDragLocked()
				v.mu.Unlock()
			}
			if overSvc, over := ui.DragOver[string](row); over && overSvc != "" && overSvc != svc {
				overTarget = svc
				v.mu.Lock()
				_, pointerY, _ := c.Root().PointerPosition()
				_, localY, _ := row.PointerPosition()
				bounds := row.LayoutBounds()
				from, to := slices.Index(displayEnabled, overSvc), slices.Index(displayEnabled, svc)
				crossed := (from > to && localY <= bounds.H/2+2) || (from < to && localY >= bounds.H/2-2)
				moved := pointerY-v.drag.pointerY >= 1 || v.drag.pointerY-pointerY >= 1
				// Layout animation must not swap the same pair back under a still
				// pointer; actual pointer motion can cross it again in either direction.
				if crossed && (v.drag.target != svc || moved) {
					v.drag.target = svc
					v.drag.pointerY = pointerY
					nextPreview := moveSliceItem(displayEnabled, overSvc, svc)
					if !slices.Equal(v.drag.preview, nextPreview) {
						v.drag.preview = nextPreview
						c.AnimationFrame()
					}
				}
				v.mu.Unlock()
			}
		}
	}

	row.Children(func() {
		if enabled {
			grip := ui.Row(c).
				Label("拖动"+title).
				Size(19, 19).
				Radius(5).
				Background(p.badgeBg).
				Center().
				Cursor(ui.CursorPointer).
				Tooltip("拖动排序")
			gripNumColor := p.badgeInk
			if grip.Hovered() {
				grip.Background(p.accentSoft)
				gripNumColor = p.accentText
			}
			grip.Children(func() {
				ui.Text(c, fmt.Sprintf("%d", position)).FontSize(10.5).FontWeight(600).TextColor(gripNumColor)
			})
		}

		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			weight := 500
			if isSelected {
				weight = 600
			}
			ui.Text(c, title).FontSize(13).FontWeight(weight).TextColor(p.fg).SingleLine().Ellipsis("…")
			if subHint != "" {
				ui.Text(c, subHint).FontSize(11).TextColor(subColor).SingleLine().Ellipsis("…")
			}
		})

		showSwitch := enabled || (isConfigured && !credentialError)
		if !showSwitch {
			return
		}
		v.mu.Lock()
		focus := v.focusService == svc || toggle.Focused(c)
		if focus {
			v.focusService = ""
		}
		v.mu.Unlock()
		if focus {
			toggle.Focus(c)
		}
		on := enabled
		sw := ui.Switch(c, &on).
			Label("启用" + title).
			Bind(toggle).
			Disabled(busy)
		if sw.Changed() {
			v.mu.Lock()
			if on && (v.credentialErrors[svc] != "" || svc == "magpie" && !v.magpieReadyLocked()) {
				v.mu.Unlock()
				return
			}
			v.focusService = svc
			next := cloneSettings(v.settings)
			next.Services.Enabled = slices.DeleteFunc(next.Services.Enabled, func(s string) bool {
				return s == svc
			})
			if on {
				next.Services.Enabled = append(next.Services.Enabled, svc)
			}
			v.enqueueSaveLocked(next)
			v.mu.Unlock()
		}
	})
	return dragging, overTarget
}

func (v *View) renderServicesDetailColumn(c *ui.Context, p settingsPalette, cfg config.Settings, enabledNames []string, selected string, loading bool) {
	detailKey := "empty"
	if selected != "" {
		detailKey = "svc:" + selected
	}

	ui.Column(c.Key("detail:" + detailKey)).Grow(1).MinWidth(0).FillHeight().Gap(10).Children(func() {
		if selected == "" {
			message := "从左侧选择服务查看配置，或点击左下角「+」添加新服务"
			if loading {
				message = "正在读取服务状态…"
			}
			ui.Column(c).Grow(1).FillWidth().Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow).Center().Gap(10).Padding(24).Children(func() {
				ui.Text(c, message).FontSize(13).TextColor(p.muted).TextAlign(ui.Center)
			})
			ui.Box(c).FillWidth().Height(28)
			return
		}

		v.renderDetailBoxAndActions(c, p, cfg, enabledNames, selected)
	})
}

func (v *View) renderDetailBoxAndActions(c *ui.Context, p settingsPalette, cfg config.Settings, enabledNames []string, svc string) {
	title := shared.ServiceDisplayName(cfg.Services, svc)
	v.mu.Lock()
	fields := credentialFieldsFor(svc)
	keyless := len(fields) == 0
	isConfigured := keyless || slices.Contains(v.credentials.Configured, svc)
	magpieHint := ""
	if svc == "magpie" {
		isConfigured, magpieHint = v.magpieReadinessLocked()
	}
	busy := v.serviceSaving[svc]
	status := v.testStatuses[svc]
	credErr := v.credentialErrors[svc]
	readingCredentials := v.credentialReads[svc]
	locked := busy || status.testing
	draft, dirty := v.serviceDrafts[svc]
	draft.credentials = maps.Clone(draft.credentials)
	stored := v.credentials.Stored
	deeplText := v.deeplUsageText
	deeplPct := v.deeplUsagePct
	magpie := v.magpie
	v.mu.Unlock()

	pos := slices.Index(enabledNames, svc)
	enabled := pos >= 0
	badgeText := "未启用"
	badgeBg, badgeFg := p.control, p.muted
	if enabled {
		badgeText = fmt.Sprintf("已启用 · 第 %d 位", pos+1)
		badgeBg, badgeFg = p.accentSoft, p.accentText
	}

	hasFormActions := svc != "google" && svc != "youdaoweb" && svc != "dictionary"
	willDisable := enabled && slices.ContainsFunc(fields, func(field serviceCredentialField) bool {
		return draft.credentials[field.name].remove && !slices.Contains(translate.WithoutCredential(cfg, field.name), svc)
	})

	detail := ui.Scroll(c.Key("detail-scroll:"+svc)).FillWidth().
		Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow)
	// The dictionary card fits short lists and scrolls when it runs out of height.
	if svc != "dictionary" {
		detail.Grow(1)
	}
	detail.Children(func() {
		ui.Column(c).FillWidth().Padding(16, 18).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					settingsTitle(c, p, title, settingsSectionTitleSize).SingleLine().Ellipsis("…")
					ui.Box(c).Shrink(0).Padding(2, 7).Radius(6).Background(badgeBg).Children(func() {
						ui.Text(c, badgeText).FontSize(11).FontWeight(500).TextColor(badgeFg).SingleLine()
					})
				})
				if len(fields) != 0 && hasServiceConsole(cfg.Services, svc, draft) {
					link := ui.ButtonBase(c.Key("console")).Shrink(0).Label("前往控制台获取凭证").Cursor(ui.CursorPointer).Padding(4, 8).Radius(6)
					if link.Hovered() {
						link.Background(p.accentSoft)
					}
					link.OnClick(func() { v.openKeyPageAsync(svc) })
					link.Children(func() {
						txt := ui.Text(c, "前往控制台获取凭证").FontSize(12).FontWeight(500).TextColor(p.accentText).SingleLine()
						if link.Hovered() {
							txt.Underline()
						}
					})
				}
			})

			ui.Box(c).FillWidth().Height(1).Background(p.divider)

			switch svc {
			case "dictionary":
				ui.Text(c, "内置英文词典，也可导入本地 MDX 词典在完整气泡中离线查词。").FontSize(12.5).LineHeight(1.5).TextColor(p.muted)
				if v.actions.ImportMDict != nil {
					v.renderMDict(c, p)
				}
				return
			case "google", "youdaoweb":
				desc := "内置 Google 翻译服务，无需配置凭证，打开左侧开关即可启用。"
				if svc == "youdaoweb" {
					desc = "内置有道查词与翻译服务，无需配置凭证；在完整气泡中可查看英文单词释义。"
				}
				ui.Text(c, desc).FontSize(13).LineHeight(1.55).TextColor(p.muted)
				return
			case "index-translate":
				ui.Text(c, "内置 Bilibili 翻译接口，无需配置凭证；可在下方设置专属翻译指令。").FontSize(12.5).LineHeight(1.55).TextColor(p.muted)
			}

			if credErr != "" {
				ui.Row(c.Key("credential-error")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, credErr).FontSize(12).TextColor(p.error).Grow(1)
					v.renderSecondaryButtonDisabled(c, p, "重试", "重试读取"+title+"状态", readingCredentials, func() {
						v.refreshCredentialsAsync(svc)
					})
				})
			}

			if svc == "magpie" && !isConfigured {
				ui.Text(c, magpieHint).FontSize(12).TextColor(p.muted)
			}

			v.renderServiceOptions(c, p, svc, cfg.Services, draft, stored, magpie, locked)

			if svc == "deepl" && slices.Contains(stored, keys.DeeplKey) {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, deeplText).FontSize(12).TextColor(p.muted)
					ui.Progress(c, deeplPct).FillWidth().Height(6)
				})
			}
		})
	})

	if !hasFormActions {
		ui.Box(c).FillWidth().Height(28)
		return
	}

	message, color := status.result, p.muted
	switch {
	case busy:
		message = ""
	case status.isError:
		color = p.error
	case willDisable:
		message, color = "保存后将停用此服务", p.warning
	case message != "" && !status.testing:
		color = p.success
	}

	ui.Row(c.Key("actions")).FillWidth().MinHeight(28).Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
		v.renderSecondaryButtonDisabled(c.Key("test"), p, "测试连接", "测试连接", !isConfigured || locked || dirty || credErr != "", func() {
			v.testConnection(svc)
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			if message != "" {
				statusText := ui.Text(c.Key("status"), message).
					FontSize(12).
					TextColor(color).
					SingleLine().
					Ellipsis("…")
				if statusText.Truncated() {
					statusText.Tooltip(message)
				}
			}
		})
		v.renderSecondaryButtonDisabled(c.Key("discard"), p, "放弃更改", "放弃更改", !dirty || locked, func() {
			v.discardService(svc)
		})

		saveText := "保存配置"
		if busy {
			saveText = "保存中…"
		}
		v.renderPrimaryButtonDisabled(c.Key("save"), p, saveText, "保存配置", !dirty || locked, 10, func() {
			v.saveService(svc)
		})
	})
}

func (v *View) renderAddServiceDialog(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	if !v.addingMode {
		v.mu.Unlock()
		return
	}
	addingService := v.addingService
	loaded := v.credentialsLoaded
	credErr := v.credentialErrors[""]
	readingCredentials := v.credentialReads[""]
	cfg := v.settings
	stored := v.credentials.Stored
	var unconfigured []string
	if addingService == "" {
		for _, svc := range cfg.Services.Order {
			if len(credentialFieldsFor(svc)) != 0 && (!loaded || credErr != "") {
				continue
			}
			if svc != "openai" && v.needsServiceSetupLocked(svc) {
				unconfigured = append(unconfigured, svc)
			}
		}
	}
	v.mu.Unlock()

	w, h := c.Size()
	backdropAlpha := float32(0.32)
	shadowAlpha := float32(0.18)
	if p.dark {
		backdropAlpha = 0.58
		shadowAlpha = 0.52
	}

	panelW := min(float32(620), max(float32(340), w-44))
	if addingService != "" {
		panelW = min(float32(500), max(float32(340), w-44))
	}
	maxH := max(float32(260), h-44)

	dialogOpen := true
	dialog := ui.DialogBase(c.Key("add-service-dialog"), &dialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, backdropAlpha))
		panel.Label("添加翻译服务").
			Width(panelW).
			MaxHeight(maxH).
			Padding(18, 20).
			Radius(design.CardRadius).
			Background(p.modal).
			Border(1, p.modalBorder).
			Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, shadowAlpha))

		ui.Column(c).FillWidth().Gap(12).Children(func() {
			if addingService == "" {
				v.renderAddServiceDialogCatalog(c, p, unconfigured, stored, loaded, credErr, readingCredentials, panelW, maxH)
			} else {
				v.renderAddServiceDialogForm(c, p, cfg, addingService, maxH)
			}
		})
	})

	if dialog.Dismissed() || !dialogOpen {
		v.closeAddService()
	}
}

func (v *View) renderAddServiceDialogCatalog(c *ui.Context, p settingsPalette, unconfigured, stored []string, loaded bool, credErr string, readingCredentials bool, panelW, maxH float32) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, "添加翻译服务").FontSize(16).FontWeight(600).TextColor(p.fg)
			ui.Text(c, "选择需要接入的服务，保存后将加入左侧可启用列表").FontSize(12).TextColor(p.muted)
		})
		closeBtn := ui.ButtonBase(c.Key("close-add")).
			Label("关闭添加服务").
			Size(28, 28).
			Radius(6).
			Center().
			Cursor(ui.CursorPointer)
		if closeBtn.Hovered() {
			closeBtn.Background(p.hover)
		}
		closeBtn.OnClick(v.closeAddService)
		closeBtn.Children(func() {
			ui.Icon(c, shared.CloseIcon).Size(14, 14).TextColor(p.muted)
		})
	})
	ui.Box(c).FillWidth().Height(1).Background(p.divider)

	cols := 3
	if panelW < 460 {
		cols = 2
	}

	ui.Scroll(c.Key("add-catalog-scroll")).FillWidth().MaxHeight(max(float32(160), maxH-148)).Children(func() {
		ui.Column(c).FillWidth().Gap(14).Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				ui.Text(c, "自定义接口").FontSize(12).FontWeight(600).TextColor(p.muted)
				openAICard := ui.ButtonBase(c.Key("add-openai")).
					Label("添加OpenAI 兼容服务").
					Justify(ui.Start).
					FillWidth().
					Padding(11, 14).
					Radius(8).
					Background(p.btnFace).
					Border(1, p.tileBorder).
					Shadow(0, 1, 2, 0, p.cardShadow).
					AlignItems(ui.Center).
					Gap(12).
					Cursor(ui.CursorPointer)
				if openAICard.Hovered() {
					openAICard.Background(p.btnHover).Border(1, p.accent.Alpha(0.55))
				}
				openAICard.OnClick(func() { v.startAddingService(config.NewOpenAICompatibleID()) })
				openAICard.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, "OpenAI 兼容服务").FontSize(13.5).FontWeight(600).TextColor(p.fg).SingleLine()
							ui.Box(c).Shrink(0).Padding(2, 7).Radius(6).Background(p.accentSoft).Children(func() {
								ui.Text(c, "可重复添加").FontSize(11).FontWeight(500).TextColor(p.accentText).SingleLine()
							})
						})
						ui.Text(c, "支持 OpenAI、DeepSeek、本地模型或自定义兼容接口，可自定义名称").FontSize(12).TextColor(p.muted)
					})
					pillBg := p.btnFace
					if openAICard.Hovered() {
						pillBg = p.btnHover
					}
					ui.Box(c).Shrink(0).Padding(6, 11).Radius(6).Background(pillBg).Border(1, p.btnBorder).Shadow(0, 1, 2, 0, p.btnShadow).Children(func() {
						ui.Text(c, "添加").FontSize(12).FontWeight(500).TextColor(p.fg).SingleLine()
					})
				})
			})

			ui.Column(c).FillWidth().Gap(7).Children(func() {
				ui.Text(c, "内置服务").FontSize(12).FontWeight(600).TextColor(p.muted)
				if !loaded || credErr != "" {
					ui.Row(c.Key("catalog-cred-status")).FillWidth().Padding(10, 12).Radius(8).Background(p.card).Border(1, p.tileBorder).AlignItems(ui.Center).Gap(10).Children(func() {
						msg := "正在读取其余内置服务状态…"
						color := p.muted
						if credErr != "" {
							msg = credErr
							color = p.error
						}
						ui.Text(c, msg).FontSize(12).TextColor(color).Grow(1)
						if credErr != "" {
							v.renderSecondaryButtonDisabled(c, p, "重试", "重试读取服务状态", readingCredentials, v.RefreshCredentialsAsync)
						}
					})
				}
				if len(unconfigured) == 0 {
					if loaded && credErr == "" {
						ui.Box(c).FillWidth().Padding(14, 16).Radius(8).Background(p.card).Border(1, p.tileBorder).Children(func() {
							ui.Text(c, "其他内置翻译服务均已配置").FontSize(12).TextColor(p.muted)
						})
					}
					return
				}
				ui.Grid(c).FillWidth().Columns(cols).Gap(8).Children(func() {
					for _, svc := range unconfigured {
						v.renderAddServiceTile(c, p, svc, stored)
					}
				})
			})
		})
	})

	ui.Box(c).FillWidth().Height(1).Background(p.divider)
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		v.renderSecondaryButton(c.Key("cancel-catalog"), p, "取消", v.closeAddService)
	})
}

func (v *View) renderAddServiceTile(c *ui.Context, p settingsPalette, svc string, stored []string) {
	title := shared.ServiceName(svc)
	hint := addServiceHint(svc, stored)
	tile := ui.ButtonBase(c.Key("unconfigured:"+svc)).Column().AlignItems(ui.Start).Justify(ui.Start).
		Label("配置"+title).
		FillWidth().
		FillHeight().
		Padding(10, 12).
		Radius(8).
		Background(p.btnFace).
		Border(1, p.tileBorder).
		Shadow(0, 1, 2, 0, p.cardShadow).
		Gap(3).
		Cursor(ui.CursorPointer)
	if tile.Hovered() {
		tile.Background(p.btnHover).Border(1, p.accent.Alpha(0.55))
	}
	tile.OnClick(func() { v.startAddingService(svc) })
	tile.Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.fg).SingleLine().Ellipsis("…")
		if hint != "" {
			ui.Text(c, hint).FontSize(11).TextColor(p.muted).SingleLine().Ellipsis("…")
		}
	})
}

func (v *View) renderAddServiceDialogForm(c *ui.Context, p settingsPalette, cfg config.Settings, svc string, maxH float32) {
	title := "OpenAI 兼容服务"
	if !config.IsOpenAICompatibleID(svc) {
		title = shared.ServiceDisplayName(cfg.Services, svc)
	}
	v.mu.Lock()
	busy := v.serviceSaving[svc]
	fields := credentialFieldsFor(svc)
	status := v.testStatuses[svc]
	credErr := v.credentialErrors[svc]
	readingCredentials := v.credentialReads[svc]
	locked := busy || status.testing
	draft, dirty := v.serviceDrafts[svc]
	draft.credentials = maps.Clone(draft.credentials)
	stored := v.credentials.Stored
	magpie := v.magpie
	isNewOpenAI := config.IsOpenAICompatibleID(svc)
	v.mu.Unlock()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		backBtn := ui.ButtonBase(c.Key("back")).
			Label("返回添加服务").
			Disabled(busy).
			Cursor(ui.CursorPointer).
			Padding(5, 9).
			Radius(6).
			Background(p.btnFace).
			Border(1, p.btnBorder)
		if busy {
			backBtn.Opacity(0.45)
		} else {
			backBtn.Shadow(0, 1, 2, 0, p.btnShadow)
			if backBtn.Hovered() {
				backBtn.Background(p.btnHover)
			}
		}
		backBtn.OnClick(v.backFromAddService)
		backBtn.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
				ui.Icon(c, shared.ChevronLeftIcon).Size(12, 12).TextColor(p.fg)
				ui.Text(c, "返回").FontSize(12).TextColor(p.fg).SingleLine()
			})
		})
		ui.Text(c, "添加 "+title).FontSize(16).FontWeight(600).TextColor(p.fg).Grow(1).SingleLine().Ellipsis("…")
		closeBtn := ui.ButtonBase(c.Key("close-add")).
			Label("关闭添加服务").
			Disabled(busy).
			Size(28, 28).
			Radius(6).
			Center().
			Cursor(ui.CursorPointer)
		if !busy && closeBtn.Hovered() {
			closeBtn.Background(p.hover)
		}
		closeBtn.OnClick(v.closeAddService)
		closeBtn.Children(func() {
			ui.Icon(c, shared.CloseIcon).Size(14, 14).TextColor(p.muted)
		})
	})
	ui.Box(c).FillWidth().Height(1).Background(p.divider)

	ui.Column(c.Key("add-form:" + svc)).FillWidth().Gap(12).Children(func() {
		ui.Scroll(c.Key("add-form-scroll:" + svc)).FillWidth().MaxHeight(max(float32(150), maxH-148)).Children(func() {
			ui.Column(c).FillWidth().Padding(2, 2).Gap(12).Children(func() {
				if len(fields) != 0 {
					ui.Row(c.Key("keyring")).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, "凭证保存在系统密钥环").FontSize(12).TextColor(p.muted).SingleLine()
						ui.Spacer(c)
						if !hasServiceConsole(cfg.Services, svc, draft) {
							return
						}
						targetSvc := svc
						if isNewOpenAI {
							targetSvc = "openai"
						}
						link := ui.ButtonBase(c.Key("console")).Label("前往控制台获取凭证").Cursor(ui.CursorPointer).Padding(2, 0)
						link.OnClick(func() { v.openKeyPageAsync(targetSvc) })
						link.Children(func() {
							txt := ui.Text(c, "前往控制台获取凭证").FontSize(12).TextColor(p.accentText).SingleLine()
							if link.Hovered() {
								txt.Underline()
							}
						})
					})
				}

				if credErr != "" {
					ui.Row(c.Key("credential-error")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, credErr).FontSize(12).TextColor(p.error).Grow(1)
						v.renderSecondaryButtonDisabled(c, p, "重试", "重试读取"+title+"状态", readingCredentials, func() {
							v.refreshCredentialsAsync(svc)
						})
					})
				}

				v.renderServiceOptions(c, p, svc, cfg.Services, draft, stored, magpie, locked)
			})
		})

		ui.Box(c).FillWidth().Height(1).Background(p.divider)
		message, color := status.result, p.muted
		switch {
		case busy:
			message = ""
		case status.isError:
			color = p.error
		case message != "" && !status.testing:
			color = p.success
		}
		if message != "" {
			ui.Text(c.Key("status"), message).FillWidth().FontSize(12).LineHeight(1.45).TextColor(color)
		}
		ui.Row(c.Key("actions")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spacer(c)
			if dirty {
				v.renderSecondaryButtonDisabled(c.Key("discard"), p, "放弃更改", "放弃更改", locked, func() {
					v.discardService(svc)
				})
			} else {
				v.renderSecondaryButtonDisabled(c.Key("cancel-add"), p, "取消", "取消添加", locked, v.backFromAddService)
			}

			saveText := "保存配置"
			if busy {
				saveText = "保存中…"
			}
			v.renderPrimaryButtonDisabled(c.Key("save"), p, saveText, "保存配置", !dirty || locked, 14, func() {
				v.saveService(svc)
			})
		})
	})
}

// A compatible gateway issues its own keys. Only link to OpenAI for the default endpoint.
func hasServiceConsole(services config.ServiceSettings, svc string, draft serviceDraft) bool {
	if !config.IsOpenAICompatibleID(svc) {
		return true
	}
	base := ""
	if opts := services.OpenAIOptionsFor(svc); opts != nil {
		base = opts.BaseURL
	}
	if draft.baseURL != nil {
		base = strings.TrimSpace(*draft.baseURL)
	}
	return base == "" || strings.TrimRight(base, "/") == defaultServiceSettings.OpenAI.BaseURL
}

func (v *View) renderServiceOptions(c *ui.Context, p settingsPalette, svc string, saved config.ServiceSettings, draft serviceDraft, stored []string, magpie magpieStatus, locked bool) {
	if config.IsOpenAICompatibleID(svc) {
		nameValue, baseValue := "", ""
		if opts := saved.OpenAIOptionsFor(svc); opts != nil {
			nameValue, baseValue = opts.Name, opts.BaseURL
		}
		if draft.name != nil {
			nameValue = *draft.name
		}
		namePlaceholder := "OpenAI 兼容"
		if svc == "openai" {
			namePlaceholder = "OpenAI"
		}
		v.renderServiceField(c.Key("name"), p, svc, serviceEditorField{
			label: "服务名称", help: "显示在左侧列表、译文卡片与历史记录中",
			placeholder: namePlaceholder, value: nameValue,
		}, locked, func(value string) { v.editServiceName(svc, value) })

		if draft.baseURL != nil {
			baseValue = *draft.baseURL
		}
		v.renderServiceField(c.Key("baseURL"), p, svc, serviceEditorField{
			label: "Base URL", help: "OpenAI 兼容接口地址，如 https://api.openai.com/v1",
			placeholder: defaultServiceSettings.OpenAI.BaseURL, value: baseValue,
		}, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}

	if svc == "magpie" {
		v.renderMagpieOptions(c.Key("magpie"), p, saved.Magpie, draft, magpie, locked)
	} else if model := saved.Model(svc); config.IsOpenAICompatibleID(svc) || model != nil {
		value := ""
		if model != nil {
			value = *model
		}
		if draft.model != nil {
			value = *draft.model
		}
		placeholder := defaultServiceSettings.OpenAI.Model
		if def := defaultServiceSettings.Model(svc); def != nil {
			placeholder = *def
		}
		v.renderServiceField(c.Key("model"), p, svc, serviceEditorField{
			label: "模型", help: "留空恢复默认模型",
			placeholder: placeholder, value: value,
		}, locked, func(value string) { v.editServiceModel(svc, value) })
	}

	for _, field := range credentialFieldsFor(svc) {
		isStored := slices.Contains(stored, field.name)
		edit := draft.credentials[field.name]
		value := edit.value
		help := ""
		if field.name == keys.AzureRegion {
			help = "可选，全局资源留空"
		} else if isStored {
			help = "凭证已加密保存在系统密钥环中"
		}
		placeholder := field.placeholder
		if isStored {
			placeholder = "已保存，留空保留"
		}
		if edit.remove {
			placeholder = "保存后清除"
			value = ""
		}
		v.renderServiceField(c.Key(field.name), p, svc, serviceEditorField{
			credential: field.name, label: field.label, help: help, placeholder: placeholder, value: value,
			stored: isStored, remove: edit.remove,
		}, locked, func(value string) { v.editServiceCredential(svc, field.name, value) })
	}

	if config.SupportsTranslationInstructions(svc) {
		value := saved.ServicePrompt(svc)
		if draft.translationInstructions != nil {
			value = *draft.translationInstructions
		}
		minLines := 4
		if svc == "index-translate" {
			minLines = 5
		}
		renderStackedTranslationInstructions(c.Key("translation-instructions"), p, "自定义翻译指令", "留空时，指令和开关均沿用全局设置",
			value, minLines, locked, saved.GlobalOverrideBuiltinPrompt, func(value config.Prompt) { v.editServiceTranslationInstructions(svc, value) })
	}

	if note, ok := serviceNotes[svc]; ok {
		ui.Text(c, note).FontSize(12).TextColor(p.muted)
	}
}

func addServiceHint(svc string, stored []string) string {
	if svc == "magpie" {
		return "本地网关服务"
	}
	fields := serviceCredentialFields[svc]
	for _, field := range fields {
		if slices.Contains(stored, field.name) {
			return "凭证待补全"
		}
	}
	switch {
	case len(fields) == 0:
		return ""
	case svc == "volcengine":
		return "需 Access Key 与密钥"
	case len(fields) == 1:
		return "需 " + fields[0].label
	default:
		return fmt.Sprintf("需 %s 与 %s", fields[0].label, fields[1].label)
	}
}

func (v *View) renderDeleteServiceConfirmation(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	target := v.deletingService
	open := target != ""
	displayName := ""
	isOpenAI := false
	if target != "" {
		displayName = shared.ServiceDisplayName(v.settings.Services, target)
		isOpenAI = target != "openai" && v.settings.Services.IsOpenAICompatible(target)
	}
	v.mu.Unlock()
	if !open {
		return
	}
	title := "移除「" + displayName + "」的配置？"
	msg := "将清除服务配置和系统密钥环中的凭证，并停用此服务。"
	if target == "magpie" {
		msg = "将重置本地网关端口和模型，并停用此服务。"
	}
	if isOpenAI {
		title = "删除「" + displayName + "」？"
		msg = "将移除此服务的配置与系统密钥环中的 API Key。"
	}
	shared.ConfirmDialog(c.Key("delete-service-dialog"), &open, shared.ConfirmDialogOptions{
		Title:        title,
		Message:      msg,
		CancelLabel:  "取消",
		ConfirmLabel: "删除",
		Colors: shared.ConfirmDialogColors{
			Dark:   p.dark,
			Panel:  p.panel,
			Border: p.border,
			Text:   p.fg,
			Muted:  p.muted,
		},
		OnConfirm: func() {
			v.mu.Lock()
			v.deletingService = ""
			v.mu.Unlock()
			v.deleteService(target)
		},
		OnCancel: func() {
			v.mu.Lock()
			v.deletingService = ""
			v.mu.Unlock()
		},
	})
}

type serviceEditorField struct {
	credential, label, help, placeholder, value string
	stored, remove                              bool
}

func (v *View) renderServiceField(c *ui.Context, p settingsPalette, svc string, field serviceEditorField, locked bool, onChange func(string)) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, field.label).FontSize(13).FontWeight(500).TextColor(p.fg)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			input := ui.TextInput(c.Key("input"), &field.value).
				Label("编辑"+field.label).
				Placeholder(field.placeholder).
				PlaceholderColor(p.placeholder).
				Disabled(locked).
				Grow(1).
				MinWidth(0).
				Padding(6, 9).
				Radius(6).
				FontSize(13)
			if field.credential != "" {
				input.Password()
			}
			if input.Changed() && !locked {
				onChange(field.value)
			}
			if field.stored {
				action := "清除"
				if field.remove {
					action = "撤销清除"
				}
				v.renderSecondaryButtonDisabled(c.Key("remove"), p, action, action+field.label, locked, func() {
					v.toggleCredentialRemoval(svc, field.credential)
				})
			}
		})
		if field.help != "" {
			ui.Text(c, field.help).FontSize(11.5).TextColor(p.muted).SingleLine().Ellipsis("…")
		}
	})
}

func (v *View) renderSecondaryButton(c *ui.Context, p settingsPalette, label string, onClick func()) {
	v.renderSecondaryButtonDisabled(c, p, label, label, false, onClick)
}

func settingsButton(c *ui.Context, label string, disabled bool, padH float32, onClick func()) ui.Element {
	// Extra space below compensates for how Chinese glyphs sit in the line box.
	btn := ui.ButtonBase(c).
		Label(label).
		Disabled(disabled).
		Cursor(ui.CursorPointer).
		Padding(5, padH, 7).
		Radius(6).
		OnClick(onClick)
	if disabled {
		btn.Opacity(0.56)
	}
	return btn
}

func (v *View) renderSecondaryButtonDisabled(c *ui.Context, p settingsPalette, textLabel, accessLabel string, disabled bool, onClick func()) {
	btn := settingsButton(c, accessLabel, disabled, 11, onClick).Background(p.btnFace).Border(1, p.btnBorder)
	if !disabled {
		btn.Shadow(0, 1, 2, 0, p.btnShadow)
		if btn.Hovered() {
			btn.Background(p.btnHover)
		}
	}
	btn.Children(func() {
		ui.Text(c, textLabel).FontSize(12).FontWeight(500).TextColor(p.fg).SingleLine()
	})
}

func (v *View) renderPrimaryButtonDisabled(c *ui.Context, p settingsPalette, textLabel, accessLabel string, disabled bool, padH float32, onClick func()) {
	btn := settingsButton(c, accessLabel, disabled, padH, onClick).Background(p.primaryBg).Border(1, p.primaryBg)
	ink := p.onAccent
	if disabled {
		btn.Background(p.btnFace).Border(1, p.btnBorder)
		ink = p.muted
	} else {
		btn.Shadow(0, 1, 3, 0, p.btnShadow)
		if btn.Hovered() {
			hovered := p.primaryBg.Mix(p.onAccent, 0.08)
			btn.Background(hovered).Border(1, hovered)
		}
	}
	btn.Children(func() {
		ui.Text(c, textLabel).FontSize(12).FontWeight(600).TextColor(ink).SingleLine()
	})
}

func (v *View) renderNaming(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := cloneSettings(v.settings)
	v.mu.Unlock()

	renderSettingsHeading(c, p, "命名转换", "", settingsPageTitleSize)

	renderSettingsSection(c, p, "文本处理", "", func() {
		autoSplit := cfg.Identifier.AutoSplit
		v.renderSettingRow(c, p, "自动拆分标识符", "英文输入自动识别 camelCase / snake_case / kebab-case 并拆词后翻译", true, func() {
			sw := ui.Switch(c, &autoSplit).Label("切换自动拆分标识符")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.Identifier.AutoSplit = autoSplit
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})

		stripComments := cfg.Identifier.StripCodeComments
		v.renderSettingRow(c, p, "自动去除代码注释符号", "去掉 //、/* … */ 和 # 等注释符号，保留注释正文", true, func() {
			sw := ui.Switch(c, &stripComments).Label("切换自动去除代码注释符号")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.Identifier.StripCodeComments = stripComments
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})

		flattenNewlines := cfg.Identifier.FlattenNewlines
		v.renderSettingRow(c, p, "自动将换行符替换为空格", "将换行处合并为一个空格", true, func() {
			sw := ui.Switch(c, &flattenNewlines).Label("切换自动将换行符替换为空格")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.Identifier.FlattenNewlines = flattenNewlines
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})

		stripMD := cfg.Identifier.StripMarkdown
		v.renderSettingRow(c, p, "自动去除 Markdown 格式", "去掉常见的标题、列表、链接和强调标记，保留文字", false, func() {
			sw := ui.Switch(c, &stripMD).Label("切换自动去除 Markdown 格式")
			if sw.Changed() {
				v.mu.Lock()
				next := cloneSettings(v.settings)
				next.Identifier.StripMarkdown = stripMD
				v.enqueueSaveLocked(next)
				v.mu.Unlock()
			}
		})
	})

	renderSettingsSection(c, p, "复制格式", "英语译文下方会显示已开启的复制格式", func() {
		for i, opt := range settingsCopyFormats {
			divider := i < len(settingsCopyFormats)-1

			ui.Column(c).FillWidth().Children(func() {
				ui.Row(c).FillWidth().Padding(12, 16).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, opt.label).FontSize(13).FontWeight(500).TextColor(p.fg).Width(76)
					ui.Row(c).Padding(3, 9).Radius(6).Background(p.field).Children(func() {
						ui.Text(c, opt.example).Font("monospace").FontSize(11).TextColor(p.muted).SingleLine()
					})
					ui.Spacer(c)
					on := slices.Contains(cfg.CopyFormats, opt.style)
					sw := ui.Switch(c, &on).Label("切换" + opt.label)
					if sw.Changed() {
						v.mu.Lock()
						next := cloneSettings(v.settings)
						next.CopyFormats = slices.DeleteFunc(slices.Clone(next.CopyFormats), func(s string) bool {
							return s == opt.style
						})
						if on {
							next.CopyFormats = append(next.CopyFormats, opt.style)
						}
						v.enqueueSaveLocked(next)
						v.mu.Unlock()
					}
				})
				if divider {
					ui.Box(c).FillWidth().Height(1).Background(p.border)
				}
			})
		}
	})
}
