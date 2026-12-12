package settings

import (
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/keys"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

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
	expanded := ui.Local(detail, "connection", func() bool { return false })
	collapsible := config.SupportsTranslationInstructions(svc) && svc != "index-translate"
	// Keep connection edits and failed probes visible. A prompt-only error belongs in the editor.
	pinned := draft.connectionChanged() || (status.isError && !dirty)
	if pinned {
		*expanded = true
	}
	showFields := !collapsible || !isConfigured || credErr != "" || *expanded
	promptValid := true
	detail.Children(func() {
		ui.Column(c).FillWidth().Padding(16, 18).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					settingsTitle(c, p, title, settingsSectionTitleSize).SingleLine().Ellipsis("…")
					ui.Box(c).Shrink(0).Padding(2, 7).Radius(6).Background(badgeBg).Children(func() {
						ui.Text(c, badgeText).FontSize(11).FontWeight(500).TextColor(badgeFg).SingleLine()
					})
				})
				if showFields && len(fields) != 0 && hasServiceConsole(cfg.Services, svc, draft) {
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
				ui.Text(c, "内置英文词典，也可导入本地 MDX 词典在完整气泡中离线查词").FontSize(12.5).LineHeight(1.5).TextColor(p.muted)
				if v.actions.ImportMDict != nil {
					v.renderMDict(c, p)
				}
				return
			case "google", "youdaoweb":
				desc := "内置 Google 翻译服务，无需配置凭证，打开左侧开关即可启用"
				if svc == "youdaoweb" {
					desc = "内置有道查词与翻译服务，无需配置凭证，在完整气泡中可查看英文单词释义"
				}
				ui.Text(c, desc).FontSize(13).LineHeight(1.55).TextColor(p.muted)
				return
			case "index-translate":
				ui.Text(c, "内置 Bilibili 翻译接口，无需配置凭证，可在下方设置专属翻译指令").FontSize(12.5).LineHeight(1.55).TextColor(p.muted)
			}

			if credErr != "" {
				ui.Row(c.Key("credential-error")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, credErr).FontSize(12).TextColor(p.error).Grow(1)
					p.button(c, "重试", readingCredentials, func() {
						v.refreshCredentialsAsync(svc)
					}).Label("重试读取" + title + "状态")
				})
			}

			if svc == "magpie" && !isConfigured {
				ui.Text(c, magpieHint).FontSize(12).TextColor(p.muted)
			}

			if collapsible && isConfigured && credErr == "" {
				model, description := connectionSummary(cfg.Services, svc, magpie)
				if showFields {
					model, description = "连接配置", "修改后请保存配置"
				}
				ui.Row(c.Key("connection")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, model).FontSize(13).FontWeight(500).TextColor(p.fg).SingleLine().Ellipsis("…").Tooltip(model)
						ui.Text(c, description).FontSize(12).TextColor(p.muted).SingleLine().Ellipsis("…").Tooltip(description)
					})
					label := "编辑连接"
					if showFields {
						label = "收起连接"
					}
					p.button(c, label, locked || pinned, func() { *expanded = !*expanded })
				})
			}
			if showFields {
				v.renderConnectionFields(c, p, svc, cfg.Services, draft, stored, magpie, locked)
			}
			if config.SupportsTranslationInstructions(svc) {
				if collapsible {
					ui.Box(c).FillWidth().Height(1).Background(p.divider)
				}
				promptValid = v.renderPrompt(c.Key("prompt:"+svc), p, svc, cfg.Services, draft, locked)
			}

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
	case dirty && promptValid:
		message = "保存配置后可测试连接"
	case message != "" && !status.testing:
		color = p.success
	}

	ui.Row(c.Key("actions")).FillWidth().MinHeight(28).Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
		p.button(c.Key("test"), "测试连接", !isConfigured || locked || dirty || credErr != "", func() {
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
		p.button(c.Key("discard"), "放弃更改", !dirty || locked, func() {
			v.discardService(svc)
		})

		p.saveButton(c.Key("save"), "保存配置", busy, !dirty || locked || !promptValid, func() { v.saveService(svc) })
	})
}

// Keep URL credentials, paths and query parameters out of the summary.
func connectionSummary(services config.ServiceSettings, id string, magpie magpieStatus) (string, string) {
	model := services.ModelName(id)
	if id == "magpie" {
		resolved, _ := magpie.gateway.SelectModel(model)
		return resolved, fmt.Sprintf("本机网关 · 端口 %d", magpie.gateway.Port)
	}
	if model == "" {
		model = "默认模型"
	}
	if service := services.OpenAIOptionsFor(id); service != nil {
		if u, err := url.Parse(service.BaseURL); err == nil && u.Host != "" {
			return model, u.Host + " · 已保存密钥"
		}
	}
	return model, "已保存密钥"
}
