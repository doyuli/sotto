package settings

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

func (v *View) renderAddServiceDialog(p settingsPalette) {
	type addState struct {
		open, loaded, reading bool
		id, problem           string
	}
	state := setting(v, func() addState {
		return addState{v.addingMode, v.credentialsLoaded, v.credentialReads[""], v.addingService, v.credentialErrors[""]}
	})
	ui.Dynamic(func() {
		state.Get()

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
			for _, svc := range cfg.Services.IDs() {
				if cfg.Services.Find(svc).PluginMissing() {
					continue
				}
				if len(credentialFieldsFor(svc)) != 0 && (!loaded || credErr != "") {
					continue
				}
				if config.TranslationDefinition(svc).InstancePrefix == "" && v.needsServiceSetupLocked(svc) {
					unconfigured = append(unconfigured, svc)
				}
			}
		}
		v.mu.Unlock()

		renderServiceDialog("添加翻译服务", addingService == "", v.closeAddService, func(cols int, maxH func() float32) {
			if addingService == "" {
				v.renderAddServiceDialogCatalog(p, unconfigured, stored, loaded, credErr, readingCredentials, cols, maxH)
			} else {
				v.renderAddServiceDialogForm(p, cfg, addingService, maxH)
			}
		})
	})
}

// Service pickers and editors share the same modal frame and window margins.
func renderServiceDialog(label string, catalog bool, closeDialog func(), body func(cols int, maxH func() float32)) {
	c := ui.Current()

	size := c.Size()
	p := settingsColors
	dialogOpen := ui.NewSignal(true)
	ui.Watch(dialogOpen.Get, func(open, was bool) {
		if !open && was {
			closeDialog()
		}
	})
	ui.DialogBase(dialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.LightDark(s.RGBA(0, 0, 0, .32), s.RGBA(0, 0, 0, .58))))
		width := func() float32 {
			limit := float32(500)
			if catalog {
				limit = 620
			}
			return min(limit, max(340, size.Get().Width-44))
		}
		height := func() float32 { return max(260, size.Get().Height-44) }
		panel.Label(label).Style(s.Width(width), s.MaxHeight(height), s.Padding(18, 20), s.Radius(design.CardRadius), s.BorderWidth(1), s.Background(p.modal), s.BorderColor(p.modalBorder),
			s.Shadow(s.BoxShadow{Y: 14, Blur: 36, Color: s.LightDark(s.RGBA(0, 0, 0, .18), s.RGBA(0, 0, 0, .52))}))
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// Keep editors mounted on resize. Only the catalog grid changes its structure.
			if !catalog {
				body(0, height)
				return
			}
			ui.DynamicOn(func() int {
				if width() < 580 {
					return 2
				}
				return 3
			}, func(cols int) { body(cols, height) })
		})
	})
}

func (v *View) renderAddServiceDialogCatalog(p settingsPalette, unconfigured, stored []string, loaded bool, credErr string, readingCredentials bool, cols int, maxH func() float32) {
	renderCatalogHeader(p, "添加翻译服务", "选择需要接入的服务，保存后将加入左侧可启用列表", v.closeAddService)
	renderServiceCatalog(p, cols, maxH, v.closeAddService, func() {
		for _, d := range config.RepeatableServices() {
			title := d.InstanceName

			renderCatalogTile(p, title, "添加 "+title, d.InstanceHint, func() { v.startAddingService(config.NewInstanceID(d.ID)) })
		}
	}, func(cols int) {
		if !loaded || credErr != "" {
			ui.Row().Key("catalog-cred-status").Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(8), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.tileBorder), s.Align(s.Center), s.Gap(10)).Children(func() {
				msg := "正在读取其余内置服务状态…"
				color := p.muted
				if credErr != "" {
					msg = credErr
					color = p.error
				}

				ui.Text(msg).Style(s.FontSize(12), s.TextColor(color), s.Grow(1))
				if credErr != "" {
					p.button("重试", readingCredentials, v.RefreshCredentialsAsync).Label("重试读取服务状态")
				}
			})
		}
		if len(unconfigured) == 0 {
			if loaded && credErr == "" {
				ui.Box().Style(s.Width(s.Fill), s.Padding(14, 16), s.Radius(8), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.tileBorder)).Children(func() {
					ui.Text("其他内置翻译服务均已配置").Style(s.FontSize(12), s.TextColor(p.muted))
				})
			}
			return
		}
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(8)).Children(func() {
			for _, svc := range unconfigured {
				v.renderAddServiceTile(p, svc, stored)
			}
		})
	})
}

func renderServiceCatalog(p settingsPalette, cols int, maxH func() float32, closeDialog, custom func(), builtins func(cols int)) {
	ui.ScrollView().Key("add-catalog-scroll").Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return max(160, maxH()-148) })).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 0), s.Gap(14)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				ui.Text("自定义接口").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted))
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(8)).Children(custom)
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				ui.Text("内置服务").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted))
				builtins(cols)
			})
		})
	})

	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		p.button("取消", false, closeDialog)
	})
}

func (v *View) renderAddServiceTile(p settingsPalette, svc string, stored []string) {
	title := shared.ServiceName(svc)
	def := config.TranslationDefinition(svc)
	hint := def.Address.Label
	if !def.Address.Required {
		hint = catalogCredentialHint(def.Credentials, stored, def.AddHint)
	}
	if def.ModeFilter != nil {
		hint += " · 模式取决于模型"
	} else if config.SupportsPromptModes(svc, "") {
		hint += " · 多种模式"
	}

	renderCatalogTile(p, title, "配置"+title, hint, func() { v.startAddingService(svc) })
}

func renderCatalogHeader(p settingsPalette, title, subtitle string, closeDialog func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.fg))

			ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(p.muted))
		})
		closeBtn := ui.ButtonBase().Key("close-add").
			Label("关闭添加服务").
			Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))

		closeBtn.Style(s.Hover(s.Background(p.hover)))
		closeBtn.OnClick(closeDialog)
		closeBtn.Children(func() {
			ui.Icon(shared.CloseIcon).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
		})
	})

	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
}

func renderCatalogTile(p settingsPalette, title, label, hint string, add func()) {
	tile := ui.ButtonBase().Style(s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Start), s.Width(s.Fill), s.Height(s.Fill), s.Padding(10, 12), s.Radius(8), s.Background(p.btnFace), s.BorderWidth(1), s.BorderColor(p.tileBorder), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: p.cardShadow}), s.Gap(3), s.Cursor(s.CursorPointer)).Label(label).
		Description(hint)

	tile.Style(s.Hover(s.Background(p.btnHover), s.BorderColor(p.accent.Alpha(.55))))
	tile.OnClick(add)
	tile.Children(func() {
		name := ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.fg), s.SingleLine(true), s.Ellipsis("…"))

		truncated := name.Truncated()
		var sub ui.Reader[bool]
		if hint != "" {
			detail := ui.Text(hint).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))

			sub = detail.Truncated()
		}
		tile.Tooltip(func() string {
			if truncated.Get() || sub != nil && sub.Get() {
				return strings.TrimSpace(title + "\n" + hint)
			}
			return ""
		})
	})
}

func (v *View) renderAddServiceDialogForm(p settingsPalette, cfg config.Settings, svc string, maxH func() float32) {
	form := v.serviceForm(svc)
	actions := v.serviceActions(svc)
	scroll := ui.NewScrollState()
	ui.Dynamic(func() {
		form.Get()
		title := shared.ServiceDisplayName(cfg.Services, svc)
		v.mu.Lock()
		busy := v.serviceSaving[svc]
		status := v.testStatuses[svc]
		credErr := v.credentialErrors[svc]
		readingCredentials := v.credentialReads[svc]
		locked := busy || status.testing
		draft, _ := v.snapshotServiceDraftLocked(svc)

		stored := v.credentials.Stored
		magpie := v.magpie
		v.mu.Unlock()
		def := config.TranslationDefinitionAt(svc, draftValue(draft.baseURL, ""))

		renderServiceFormHeader(p, "添加 "+title, busy, v.backFromAddService, v.closeAddService)

		ui.Column().Key("add-form:"+svc).Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return max(150, maxH()-148) })).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(2, 12, 2, 2), s.Gap(12)).Children(func() {
					if len(def.Credentials) != 0 {
						ui.Text("凭证保存在系统密钥环").Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					}

					if credErr != "" {
						ui.Row().Key("credential-error").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(credErr).Style(s.FontSize(12), s.TextColor(p.error), s.Grow(1))
							p.button("重试", readingCredentials, func() {
								v.refreshCredentialsAsync(svc)
							}).Label("重试读取" + title + "状态")
						})
					}

					v.renderConnectionFields(p, svc, def, cfg.Services, draft, stored, magpie, locked)
					if def.Instructions {
						v.renderPrompt(p, svc, def, cfg.Services, locked)
					}
				})
			})

			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
			ui.DynamicOn(actions.Get, func(a serviceActions) {
				dirty, promptValid, canSave := a.dirty, a.valid, a.canSave
				status := a.status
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
					ui.Text(message).Key("status").Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.45), s.TextColor(color))
				}
				ui.Row().Key("actions").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Spacer()
					if dirty {
						p.button("放弃更改", locked, func() {
							v.discardService(svc)
						})
					} else {
						p.button("取消", locked, v.backFromAddService).Label("取消添加")
					}

					p.saveButton("保存配置", busy, !canSave || locked || !promptValid, func() { v.saveService(svc) })
				})
			})
		})
	})
}

func renderServiceFormHeader(p settingsPalette, title string, busy bool, back, closeDialog func()) {
	closeLabel := "关闭添加服务"
	if back == nil {
		closeLabel = "关闭编辑服务"
	}
	renderFormHeader(p, title, closeLabel, busy, back, closeDialog)
}

func renderFormHeader(p settingsPalette, title, closeLabel string, busy bool, back, closeDialog func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		if back != nil {
			backBtn := ui.ButtonBase().Key("back").
				Label("返回添加服务").
				Disabled(busy).
				Style(s.Cursor(s.CursorPointer), s.Padding(5, 9), s.Radius(6), s.Background(p.btnFace), s.BorderWidth(1), s.BorderColor(p.btnBorder))
			if busy {
				backBtn.Style(ui.LiveOpacity(0.45))
			} else {
				backBtn.Style(s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: p.btnShadow}), s.Hover(s.Background(p.btnHover)))
			}
			backBtn.OnClick(back)
			backBtn.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
					ui.Icon(shared.ChevronLeftIcon).Style(s.Width(12), s.Height(12), s.TextColor(p.fg))

					ui.Text("返回").Style(s.FontSize(12), s.TextColor(p.fg), s.SingleLine(true))
				})
			})
		}

		ui.Text(title).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.fg), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
		closeBtn := ui.ButtonBase().Key("close-add").
			Label(closeLabel).
			Disabled(busy).
			Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))

		closeBtn.Style(s.Hover(s.Background(p.hover)))
		closeBtn.OnClick(closeDialog)
		closeBtn.Children(func() {
			ui.Icon(shared.CloseIcon).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
		})
	})

	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
}

func catalogCredentialHint(fields config.CredentialFields, stored []string, hint string) string {
	var required []string
	for _, field := range fields {
		if field.Optional {
			continue
		}
		if slices.Contains(stored, field.Name) {
			return "凭证待补全"
		}
		required = append(required, field.Label)
	}
	if hint != "" {
		return hint
	}
	return strings.Join(required, " 和 ")
}

func (v *View) renderDeleteServiceConfirmation(p settingsPalette) {
	targetID := setting(v, func() string { return v.deletingService })
	ui.Dynamic(func() {
		targetID.Get()

		v.mu.Lock()
		target := v.deletingService
		open := target != ""
		displayName := ""
		custom := false
		if target != "" {
			displayName = shared.ServiceDisplayName(v.settings.Services, target)
			custom = config.IsServiceInstance(target)
		}
		v.mu.Unlock()
		if !open {
			return
		}
		title := "移除「" + displayName + "」的配置？"
		msg := "将清除服务配置和系统密钥环中的凭证，并停用此服务"
		if target == "magpie" {
			msg = "将重置本地网关端口和模型，并停用此服务"
		}
		if custom {
			title = "删除「" + displayName + "」？"
			msg = "将移除此服务的配置与系统密钥环中的凭证"
		}
		shared.ConfirmDialog(ui.NewSignal(open), shared.ConfirmDialogOptions{
			Title:        title,
			Message:      msg,
			CancelLabel:  "取消",
			ConfirmLabel: "删除",
			Colors: shared.ConfirmDialogColors{
				Panel:  p.panel,
				Border: p.border,
				Text:   p.fg,
				Muted:  p.muted,
			},
			OnConfirm: func() {
				v.mu.Lock()
				v.deletingService = ""
				defer v.postReadback()
				v.mu.Unlock()
				v.deleteService(target)
			},
			OnCancel: func() {
				v.mu.Lock()
				v.deletingService = ""
				defer v.postReadback()
				v.mu.Unlock()
			},
		})
	})
}
