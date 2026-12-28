package settings

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/keys"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

func (v *View) renderServicesDetailColumn(p settingsPalette, selected string, loading, missing bool) {
	detailKey := "empty"
	if selected != "" {
		detailKey = "svc:" + selected
	}

	ui.Column().Key("detail:"+detailKey).Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(10)).Children(func() {
		if selected == "" {
			message := "从左侧选择服务查看配置，或点击左下角「+」添加新服务"
			if loading {
				message = "正在读取服务状态…"
			}

			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(design.CardRadius), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: p.cardShadow}), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
				ui.Text(message).Style(s.FontSize(13), s.TextColor(p.muted), s.TextAlign(s.Center))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(28))
			return
		}

		if missing {
			settingsDescription("插件未安装或代码已更改，请前往「插件」重新导入并确认关联", p.warning)
			return
		}
		v.renderDetailBoxAndActions(p, selected)
	})
}

func (v *View) renderDetailBoxAndActions(p settingsPalette, svc string) {
	expanded := ui.NewSignal(false)
	form := v.serviceForm(svc)
	actions := v.serviceActions(svc)
	scroll := ui.NewScrollState()
	ui.Dynamic(func() {
		form.Get()
		expanded.Get()
		v.mu.Lock()
		cfg := v.settings
		if cfg.Services.Find(svc) == nil {
			v.mu.Unlock()
			return
		}
		title := shared.ServiceDisplayName(cfg.Services, svc)
		readiness := v.serviceReadinessLocked(svc)
		busy := v.serviceSaving[svc]
		status := v.testStatuses[svc]
		credErr := v.credentialErrors[svc]
		readingCredentials := v.credentialReads[svc]
		locked := busy || status.testing
		draft, dirty := v.snapshotServiceDraftLocked(svc)
		stored := v.credentials.Stored

		magpie := v.magpie
		v.mu.Unlock()

		def := config.TranslationDefinitionAt(svc, draftValue(draft.baseURL, cfg.Services.Find(svc).BaseURL))
		detail := ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.Radius(design.CardRadius), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: p.cardShadow}))
		// The dictionary card fits short lists and scrolls when it runs out of height.
		if svc != "dictionary" {
			detail.Style(s.Grow(1))
		}

		collapsible := def.Modes
		editable := def.Resettable() || len(def.Selects) != 0 || def.Instructions
		// Keep connection edits and failed probes visible. A prompt-only error belongs in the editor.
		pinned := draft.connectionChanged() || (status.isError && !dirty)

		// Keep the summary in place while the gateway is being discovered.
		showSummary := collapsible && (readiness.ready || readiness.checking) && credErr == ""
		showFields := !showSummary || pinned || expanded.Peek()

		detail.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 18), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					name := settingsTitle(p, title, settingsSectionTitleSize).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					name.TooltipTruncated()

					v.renderExecutionSwitch(p, svc, locked)
				})

				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))

				if svc == "dictionary" {
					ui.Text("内置英文词典，也可导入本地 MDX 词典在完整气泡中离线查词").Style(s.FontSize(12.5), s.LineHeight(1.5), s.TextColor(p.muted))
					if v.actions.ImportMDict != nil {
						v.renderMDict(p)
					}
					return
				}

				if def.Description != "" {
					size := float32(13)
					if editable {
						size = 12.5
					}

					ui.Text(def.Description).Style(s.FontSize(size), s.LineHeight(1.55), s.TextColor(p.muted))
				}
				if !editable {
					return
				}

				if credErr != "" {
					ui.Row().Key("credential-error").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(credErr).Style(s.FontSize(12), s.TextColor(p.error), s.Grow(1))
						p.button("重试", readingCredentials, func() {
							v.refreshCredentialsAsync(svc)
						}).Label("重试读取" + title + "状态")
					})
				}

				if readiness.problem != "" {
					ui.Text(readiness.problem).Style(s.FontSize(12), s.TextColor(p.muted))
				}

				if showSummary {
					model, description := "连接配置", "修改后请保存配置"
					if !showFields {
						model, description = connectionSummary(cfg.Services, svc, readiness)
					}
					ui.Row().Key("connection").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							modelText := ui.Text(model).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg), s.SingleLine(true), s.Ellipsis("…"))
							modelText.TooltipTruncated()

							detailText := ui.Text(description).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
							detailText.TooltipTruncated()
						})
						label := "编辑连接"
						if showFields {
							label = "收起连接"
						}
						ui.DynamicOn(func() bool { a := actions.Get(); return a.connection || a.status.isError && !a.dirty }, func(edited bool) {
							p.button(label, locked || edited, func() { expanded.Set(!showFields) })
						})
					})
				}
				if showFields {
					v.renderConnectionFields(p, svc, def, cfg.Services, draft, stored, magpie, locked)
				}

				if def.Instructions {
					if collapsible {
						ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
					}

					v.renderPrompt(p, svc, def, cfg.Services, locked)
				}

				if svc == "deepl" && slices.Contains(stored, keys.DeeplKey) && cfg.Services.SupportsDeepLUsage() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text(setting(v, func() string { return v.deeplUsageText })).Style(s.FontSize(12), s.TextColor(p.muted))
						ui.ProgressBar(setting(v, func() float64 { return v.deeplUsagePct })).Style(s.Width(s.Fill), s.Height(6))
					})
				}
			})
		})

		if !editable {
			ui.Box().Style(s.Width(s.Fill), s.Height(28))
			return
		}

		ui.DynamicOn(actions.Get, func(a serviceActions) {
			dirty, promptValid, willDisable := a.dirty, a.valid, a.willDisable
			status := a.status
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

			ui.Row().Key("actions").Style(s.Width(s.Fill), s.MinHeight(28), s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
				if status.testing {
					p.button("取消测试", false, func() { v.cancelConnectionTest(svc) })
				} else {
					p.button("测试连接", !readiness.ready || busy || dirty || credErr != "", func() {
						v.testConnection(svc)
					})
				}
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					if message != "" {
						statusText := ui.Text(message).Key("status").
							Style(s.FontSize(12), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"))
						statusText.TooltipTruncated()
					}
				})

				p.button("放弃更改", !dirty || locked, func() {
					v.discardService(svc)
				})

				p.saveButton("保存配置", busy, !dirty || locked || !promptValid, func() { v.saveService(svc) })
			})
		})
	})
}

// Keep the per-service policy next to the name, independent of the
// connection fields, dictionary list and prompt modes available below.
func (v *View) renderExecutionSwitch(p settingsPalette, svc string, locked bool) {
	auto := setting(v, func() bool { return !v.settings.Services.IsManual(svc) })
	const tip = "关闭后，在翻译气泡中点击「执行」才会运行此服务"
	row := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Tooltip(tip)
	row.Children(func() {
		ui.Text("自动执行").Style(s.Grow(1), s.FontSize(13), s.TextColor(p.fg), s.SingleLine(true))

		ui.Switch(auto, "").Label("切换自动执行").Tooltip(tip).Disabled(locked).OnChange(func() { v.editServiceExecution(svc, !auto.Peek()) })
	})
	if !locked {
		row.Style(s.Cursor(s.CursorPointer)).OnClick(func() { v.editServiceExecution(svc, auto.Peek()) })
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
