package settings

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/keys"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

func (v *View) renderServicesDetailColumn(c *ui.Context, p settingsPalette, cfg config.Settings, selected string, loading bool) {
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

		if cfg.Services.Find(selected).PluginMissing() {
			settingsDescription(c, "插件未安装或代码已更改，请前往「插件」重新导入并确认关联", p.warning)
			return
		}
		v.renderDetailBoxAndActions(c, p, cfg, selected)
	})
}

func (v *View) renderDetailBoxAndActions(c *ui.Context, p settingsPalette, cfg config.Settings, svc string) {
	title := shared.ServiceDisplayName(cfg.Services, svc)
	v.mu.Lock()
	readiness := v.serviceReadinessLocked(svc)
	busy := v.serviceSaving[svc]
	status := v.testStatuses[svc]
	credErr := v.credentialErrors[svc]
	readingCredentials := v.credentialReads[svc]
	locked := busy || status.testing
	draft, dirty := v.snapshotServiceDraftLocked(svc)
	stored := v.credentials.Stored
	deeplText := v.deeplUsageText
	deeplPct := v.deeplUsagePct
	magpie := v.magpie
	v.mu.Unlock()

	def := config.TranslationDefinitionAt(svc, draftValue(draft.baseURL, cfg.Services.Find(svc).BaseURL))
	willDisable := cfg.Services.IsEnabled(svc) && readiness.ready && slices.ContainsFunc(def.Credentials, func(field config.CredentialField) bool {
		edit := draft.credentials[field.Name]
		return !field.Optional && (edit.remove || (draft.baseURL != nil && edit.value == "" && !slices.Contains(stored, field.Name)))
	})

	detail := ui.Scroll(c.Key("detail-scroll:"+svc)).FillWidth().
		Radius(design.CardRadius).Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, p.cardShadow)
	// The dictionary card fits short lists and scrolls when it runs out of height.
	if svc != "dictionary" {
		detail.Grow(1)
	}
	expanded := ui.Local(detail, "connection", func() bool { return false })
	collapsible := def.Modes
	editable := def.Resettable() || len(def.Selects) != 0 || def.Instructions
	// Keep connection edits and failed probes visible. A prompt-only error belongs in the editor.
	pinned := draft.connectionChanged() || (status.isError && !dirty)
	if pinned {
		*expanded = true
	}
	// Keep the summary in place while the gateway is being discovered.
	showSummary := collapsible && (readiness.ready || readiness.checking) && credErr == ""
	showFields := !showSummary || *expanded
	promptValid := true
	detail.Children(func() {
		ui.Column(c).FillWidth().Padding(16, 18).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				name := settingsTitle(c, p, title, settingsSectionTitleSize).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				tooltipIfTruncated(name, title)
				v.renderExecutionSwitch(c.Key("execution"), p, svc, cfg.Services.IsManual(svc), locked)
			})

			ui.Box(c).FillWidth().Height(1).Background(p.divider)

			if svc == "dictionary" {
				ui.Text(c, "内置英文词典，也可导入本地 MDX 词典在完整气泡中离线查词").FontSize(12.5).LineHeight(1.5).TextColor(p.muted)
				if v.actions.ImportMDict != nil {
					v.renderMDict(c, p)
				}
				return
			}
			if def.Description != "" {
				size := float32(13)
				if editable {
					size = 12.5
				}
				ui.Text(c, def.Description).FontSize(size).LineHeight(1.55).TextColor(p.muted)
			}
			if !editable {
				return
			}

			if credErr != "" {
				ui.Row(c.Key("credential-error")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, credErr).FontSize(12).TextColor(p.error).Grow(1)
					p.button(c, "重试", readingCredentials, func() {
						v.refreshCredentialsAsync(svc)
					}).Label("重试读取" + title + "状态")
				})
			}

			if readiness.problem != "" {
				ui.Text(c, readiness.problem).FontSize(12).TextColor(p.muted)
			}

			if showSummary {
				model, description := "连接配置", "修改后请保存配置"
				if !showFields {
					model, description = connectionSummary(cfg.Services, svc, readiness)
				}
				ui.Row(c.Key("connection")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						modelText := ui.Text(c, model).FontSize(13).FontWeight(500).TextColor(p.fg).SingleLine().Ellipsis("…")
						tooltipIfTruncated(modelText, model)
						detailText := ui.Text(c, description).FontSize(12).TextColor(p.muted).SingleLine().Ellipsis("…")
						tooltipIfTruncated(detailText, description)
					})
					label := "编辑连接"
					if showFields {
						label = "收起连接"
					}
					p.button(c, label, locked || pinned, func() { *expanded = !*expanded })
				})
			}
			if showFields {
				v.renderConnectionFields(c, p, svc, def, cfg.Services, draft, stored, magpie, locked)
			}
			if def.Instructions {
				if collapsible {
					ui.Box(c).FillWidth().Height(1).Background(p.divider)
				}
				promptValid = v.renderPrompt(c.Key("prompt:"+svc), p, svc, def, cfg.Services, draft, locked)
			}

			if svc == "deepl" && slices.Contains(stored, keys.DeeplKey) && cfg.Services.SupportsDeepLUsage() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, deeplText).FontSize(12).TextColor(p.muted)
					ui.Progress(c, deeplPct).FillWidth().Height(6)
				})
			}
		})
	})

	if !editable {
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
		if status.testing {
			p.button(c.Key("cancel-test"), "取消测试", false, func() { v.cancelConnectionTest(svc) })
		} else {
			p.button(c.Key("test"), "测试连接", !readiness.ready || busy || dirty || credErr != "", func() {
				v.testConnection(svc)
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			if message != "" {
				statusText := ui.Text(c.Key("status"), message).
					FontSize(12).
					TextColor(color).
					SingleLine().
					Ellipsis("…")
				tooltipIfTruncated(statusText, message)
			}
		})
		p.button(c.Key("discard"), "放弃更改", !dirty || locked, func() {
			v.discardService(svc)
		})

		p.saveButton(c.Key("save"), "保存配置", busy, !dirty || locked || !promptValid, func() { v.saveService(svc) })
	})
}

// Keep the per-service policy next to the name, independent of the
// connection fields, dictionary list and prompt modes available below.
func (v *View) renderExecutionSwitch(c *ui.Context, p settingsPalette, svc string, manual, locked bool) {
	auto := !manual
	toggle := func() { v.editServiceExecution(svc, !manual) }
	const tip = "关闭后，在翻译气泡中点击「执行」才会运行此服务"
	row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Tooltip(tip)
	row.Children(func() {
		ui.Text(c, "自动执行").Grow(1).FontSize(13).TextColor(p.fg).SingleLine()
		ui.Switch(c, &auto).Label("切换自动执行").Tooltip(tip).Disabled(locked).OnClick(toggle)
	})
	if !locked {
		row.Cursor(ui.CursorPointer).OnClick(toggle)
	}
}

// Keep URL credentials, paths and query parameters out of the summary.
func connectionSummary(services config.ServiceSettings, id string, readiness serviceReadiness) (string, string) {
	if id == "magpie" && readiness.ready {
		return readiness.model, fmt.Sprintf("本机网关 · 端口 %d", readiness.port)
	}
	model := services.ModelName(id)
	if readiness.checking {
		if model == "" {
			model = "自动选择模型"
		}
		return model, "正在检测本机网关…"
	}
	if model == "" {
		model = "默认模型"
	}
	if service := services.Find(id); service != nil && config.SupportsCustomBaseURL(id) {
		u, err := service.ResolveEndpoint()
		if err != nil {
			return model, usermessage.Text(err)
		}
		return model, u.Host + " · 已保存密钥"
	}
	return model, "已保存密钥"
}
