package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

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

	renderServiceDialog(c.Key("add-service-dialog"), p, "添加翻译服务", addingService == "", v.closeAddService, func(panelW, maxH float32) {
		if addingService == "" {
			v.renderAddServiceDialogCatalog(c, p, unconfigured, stored, loaded, credErr, readingCredentials, panelW, maxH)
		} else {
			v.renderAddServiceDialogForm(c, p, cfg, addingService, maxH)
		}
	})
}

// Service pickers and editors share the same modal frame and window margins.
func renderServiceDialog(c *ui.Context, p settingsPalette, label string, catalog bool, closeDialog func(), body func(panelW, maxH float32)) {
	w, h := c.Size()
	backdropAlpha := float32(0.32)
	shadowAlpha := float32(0.18)
	if p.dark {
		backdropAlpha = 0.58
		shadowAlpha = 0.52
	}

	panelW := min(float32(620), max(float32(340), w-44))
	if !catalog {
		panelW = min(float32(500), max(float32(340), w-44))
	}
	maxH := max(float32(260), h-44)

	dialogOpen := true
	dialog := ui.DialogBase(c, &dialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, backdropAlpha))
		panel.Label(label).
			Width(panelW).
			MaxHeight(maxH).
			Padding(18, 20).
			Radius(design.CardRadius).
			Background(p.modal).
			Border(1, p.modalBorder).
			Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, shadowAlpha))

		ui.Column(c).FillWidth().Gap(12).Children(func() {
			body(panelW, maxH)
		})
	})

	if dialog.Dismissed() || !dialogOpen {
		closeDialog()
	}
}

func (v *View) renderAddServiceDialogCatalog(c *ui.Context, p settingsPalette, unconfigured, stored []string, loaded bool, credErr string, readingCredentials bool, panelW, maxH float32) {
	renderCatalogHeader(c, p, "添加翻译服务", "选择需要接入的服务，保存后将加入左侧可启用列表", v.closeAddService)
	renderServiceCatalog(c, p, panelW, maxH, v.closeAddService, func() {
		for _, d := range config.RepeatableServices() {
			title := d.InstanceName + "服务"
			renderCompatibleCard(c.Key(d.ID), p, title, "添加"+title, d.InstanceHint, func() { v.startAddingService(config.NewInstanceID(d.ID)) })
		}
	}, func(cols int) {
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
					p.button(c, "重试", readingCredentials, v.RefreshCredentialsAsync).Label("重试读取服务状态")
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
}

func renderServiceCatalog(c *ui.Context, p settingsPalette, panelW, maxH float32, closeDialog, custom func(), builtins func(cols int)) {
	cols := 3
	if panelW < 460 {
		cols = 2
	}

	ui.Scroll(c.Key("add-catalog-scroll")).FillWidth().MaxHeight(max(float32(160), maxH-148)).Children(func() {
		ui.Column(c).FillWidth().Gap(14).Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				ui.Text(c, "自定义接口").FontSize(12).FontWeight(600).TextColor(p.muted)
				custom()
			})

			ui.Column(c).FillWidth().Gap(7).Children(func() {
				ui.Text(c, "内置服务").FontSize(12).FontWeight(600).TextColor(p.muted)
				builtins(cols)
			})
		})
	})

	ui.Box(c).FillWidth().Height(1).Background(p.divider)
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		p.button(c.Key("cancel-catalog"), "取消", false, closeDialog)
	})
}

func (v *View) renderAddServiceTile(c *ui.Context, p settingsPalette, svc string, stored []string) {
	title := shared.ServiceName(svc)
	hint := addServiceHint(svc, stored)
	if config.TranslationDefinition(svc).ModeFilter != nil {
		hint += " · 模式取决于模型"
	} else if config.SupportsPromptModes(svc, "") {
		hint += " · 多种模式"
	}
	renderCatalogTile(c.Key("unconfigured:"+svc), p, title, "配置"+title, hint, func() { v.startAddingService(svc) })
}

func renderCatalogHeader(c *ui.Context, p settingsPalette, title, subtitle string, closeDialog func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(p.fg)
			ui.Text(c, subtitle).FontSize(12).TextColor(p.muted)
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
		closeBtn.OnClick(closeDialog)
		closeBtn.Children(func() {
			ui.Icon(c, shared.CloseIcon).Size(14, 14).TextColor(p.muted)
		})
	})
	ui.Box(c).FillWidth().Height(1).Background(p.divider)
}

func renderCompatibleCard(c *ui.Context, p settingsPalette, title, label, hint string, add func()) {
	card := ui.ButtonBase(c.Key("add-instance")).
		Label(label).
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
	if card.Hovered() {
		card.Background(p.btnHover).Border(1, p.accent.Alpha(0.55))
	}
	card.OnClick(add)
	card.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(p.fg).SingleLine()
				ui.Box(c).Shrink(0).Padding(2, 7).Radius(6).Background(p.accentSoft).Children(func() {
					ui.Text(c, "可重复添加").FontSize(11).FontWeight(500).TextColor(p.accentText).SingleLine()
				})
			})
			ui.Text(c, hint).FontSize(12).TextColor(p.muted)
		})
		pillBg := p.btnFace
		if card.Hovered() {
			pillBg = p.btnHover
		}
		ui.Box(c).Shrink(0).Padding(6, 11).Radius(6).Background(pillBg).Border(1, p.btnBorder).Shadow(0, 1, 2, 0, p.btnShadow).Children(func() {
			ui.Text(c, "添加").FontSize(12).FontWeight(500).TextColor(p.fg).SingleLine()
		})
	})
}

func renderCatalogTile(c *ui.Context, p settingsPalette, title, label, hint string, add func()) {
	tile := ui.ButtonBase(c).Column().AlignItems(ui.Start).Justify(ui.Start).
		Label(label).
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
	tile.OnClick(add)
	tile.Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.fg).SingleLine().Ellipsis("…")
		if hint != "" {
			ui.Text(c, hint).FontSize(11).TextColor(p.muted).SingleLine().Ellipsis("…")
		}
	})
}

func (v *View) renderAddServiceDialogForm(c *ui.Context, p settingsPalette, cfg config.Settings, svc string, maxH float32) {
	title := shared.ServiceDisplayName(cfg.Services, svc)
	if config.IsServiceInstance(svc) {
		title += "服务"
	}
	def := config.TranslationDefinition(svc)
	v.mu.Lock()
	busy := v.serviceSaving[svc]
	status := v.testStatuses[svc]
	credErr := v.credentialErrors[svc]
	readingCredentials := v.credentialReads[svc]
	locked := busy || status.testing
	draft, dirty := v.snapshotServiceDraftLocked(svc)
	stored := v.credentials.Stored
	magpie := v.magpie
	v.mu.Unlock()
	promptValid := true
	renderServiceFormHeader(c, p, "添加 "+title, busy, v.backFromAddService, v.closeAddService)

	ui.Column(c.Key("add-form:" + svc)).FillWidth().Gap(12).Children(func() {
		ui.Scroll(c.Key("add-form-scroll:" + svc)).FillWidth().MaxHeight(max(float32(150), maxH-148)).Children(func() {
			ui.Column(c).FillWidth().Padding(2, 12, 2, 2).Gap(12).Children(func() {
				if len(def.Credentials) != 0 {
					ui.Text(c, "凭证保存在系统密钥环").FontSize(12).TextColor(p.muted).SingleLine()
				}

				if credErr != "" {
					ui.Row(c.Key("credential-error")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, credErr).FontSize(12).TextColor(p.error).Grow(1)
						p.button(c, "重试", readingCredentials, func() {
							v.refreshCredentialsAsync(svc)
						}).Label("重试读取" + title + "状态")
					})
				}

				v.renderConnectionFields(c, p, svc, def, cfg.Services, draft, stored, magpie, locked)
				if def.Instructions {
					promptValid = v.renderPrompt(c.Key("prompt:"+svc), p, svc, def, cfg.Services, draft, locked)
				}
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
				p.button(c.Key("discard"), "放弃更改", locked, func() {
					v.discardService(svc)
				})
			} else {
				p.button(c.Key("cancel-add"), "取消", locked, v.backFromAddService).Label("取消添加")
			}

			p.saveButton(c.Key("save"), "保存配置", busy, !dirty || locked || !promptValid, func() { v.saveService(svc) })
		})
	})
}

func renderServiceFormHeader(c *ui.Context, p settingsPalette, title string, busy bool, back, closeDialog func()) {
	closeLabel := "关闭添加服务"
	if back == nil {
		closeLabel = "关闭编辑服务"
	}
	renderFormHeader(c, p, title, closeLabel, busy, back, closeDialog)
}

func renderFormHeader(c *ui.Context, p settingsPalette, title, closeLabel string, busy bool, back, closeDialog func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		if back != nil {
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
			backBtn.OnClick(back)
			backBtn.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
					ui.Icon(c, shared.ChevronLeftIcon).Size(12, 12).TextColor(p.fg)
					ui.Text(c, "返回").FontSize(12).TextColor(p.fg).SingleLine()
				})
			})
		}
		ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(p.fg).Grow(1).SingleLine().Ellipsis("…")
		closeBtn := ui.ButtonBase(c.Key("close-add")).
			Label(closeLabel).
			Disabled(busy).
			Size(28, 28).
			Radius(6).
			Center().
			Cursor(ui.CursorPointer)
		if !busy && closeBtn.Hovered() {
			closeBtn.Background(p.hover)
		}
		closeBtn.OnClick(closeDialog)
		closeBtn.Children(func() {
			ui.Icon(c, shared.CloseIcon).Size(14, 14).TextColor(p.muted)
		})
	})
	ui.Box(c).FillWidth().Height(1).Background(p.divider)
}

func addServiceHint(svc string, stored []string) string {
	def := config.TranslationDefinition(svc)
	if def.Address.Required {
		return "需填写" + def.Address.Label
	}
	var required []string
	for _, field := range credentialFieldsFor(svc) {
		if field.Optional {
			continue
		}
		if slices.Contains(stored, field.Name) {
			return "凭证待补全"
		}
		required = append(required, field.Label)
	}
	switch {
	case def.AddHint != "":
		return def.AddHint
	case len(required) == 0:
		return ""
	default:
		return "需 " + strings.Join(required, " 与 ")
	}
}

func (v *View) renderDeleteServiceConfirmation(c *ui.Context, p settingsPalette) {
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
