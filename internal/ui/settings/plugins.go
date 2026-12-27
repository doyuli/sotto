package settings

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

type pluginRow struct {
	prefix, name, version string
	pack                  *plugin.Package
	count                 int
	digest                string
	network               plugin.NetworkEdit
	pending               []string // one capability per unlinked account
}

type pluginAction int

const (
	installPlugin pluginAction = iota
	updatePlugin
	editPluginNetwork
	removePlugin
)

type pluginForm struct {
	pluginRow
	action                          pluginAction
	suggested                       string
	previousVersion, previousDigest string
}

// Restored rows stay discoverable even if no code is present on this device.
func pluginRows(cfg config.Settings) []pluginRow {
	var rows []pluginRow
	indexes := map[string]int{}
	for _, g := range cfg.Plugins {
		prefix := g.Prefix()
		pack := plugin.Lookup(prefix)
		row := pluginRow{prefix: prefix, name: g.Name, version: g.Version, digest: g.Digest, pack: pack,
			network: plugin.NetworkEdit{Original: g.Network, Value: g.Network}}
		if pack != nil {
			row.name, row.version = pack.Name, pack.Version
		}
		indexes[prefix] = len(rows)
		rows = append(rows, row)
	}
	add := func(b plugin.Binding, capability string) {
		key := b.Prefix()
		i, ok := indexes[key]
		if !ok {
			i = len(rows)
			indexes[key] = i
			rows = append(rows, pluginRow{prefix: key})
		}
		row := &rows[i]
		row.count++
		if row.name == "" {
			d := b.Data()
			row.name, row.version, row.digest = cmp.Or(d.Name, d.ID), d.Version, d.Digest
		}
		if b.Package(capability) == nil {
			row.pending = append(row.pending, capability)
		}
	}
	for _, s := range cfg.Services {
		if s.Provider == plugin.Provider {
			add(s.Plugin, "translate")
		}
	}
	for _, s := range cfg.OCR.Services {
		if s.Provider == plugin.Provider {
			add(s.Plugin, "ocr")
		}
	}
	for _, s := range cfg.Speech.Services {
		if s.Provider == plugin.Provider {
			add(s.Plugin, "tts")
		}
	}
	return rows
}

func pluginCapabilities(pack *plugin.Package) string {
	var parts []string
	if pack.Has("translate") {
		parts = append(parts, "文本翻译")
	}
	if pack.Has("ocr") {
		parts = append(parts, "文字识别")
	}
	if pack.Has("tts") {
		parts = append(parts, "语音合成")
	}
	return strings.Join(parts, " · ")
}

func (v *View) renderPlugins(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg, busy, problem := v.settings, v.pluginBusy, v.pluginError
	dialogOpen := v.pluginForm != nil
	v.mu.Unlock()

	rows := pluginRows(cfg)
	renderSettingsHeading(c, p, "插件", "安装后，前往「翻译服务」「文字识别」或「语音合成」配置并启用服务", settingsPageTitleSize)
	ui.Column(c).FillWidth().Gap(settingsSectionGap).Children(func() {
		renderSettingsCard(c, p, func() {
			title := "安装与更新"
			if len(rows) == 0 {
				title = "尚未安装插件"
			}
			renderSettingRow(c, p, title, "选择本地 .sottoplugin 或 .bobplugin 文件，重新导入即可更新", false, func() {
				p.saveButton(c.Key("import"), "导入插件", false, busy, func() { v.pickPlugin("") })
			})
		})
		settingsDescription(c, "插件可读取交给它的原文、截图和服务凭证，请只安装来源可信的插件", p.muted)
		if problem != "" && !dialogOpen {
			settingsDescription(c, problem, p.error)
		}
	})

	var installed, missing []pluginRow
	for _, r := range rows {
		if r.pack == nil {
			missing = append(missing, r)
		} else {
			installed = append(installed, r)
		}
	}
	if len(missing) > 0 {
		v.renderPluginGroup(c.Key("missing"), p, "待恢复", "插件缺失或版本不匹配，已保留服务配置，请重新导入原插件", missing, busy)
	}
	if len(installed) > 0 {
		v.renderPluginGroup(c.Key("installed"), p, "已安装", "", installed, busy)
	}
}

func (v *View) renderPluginGroup(c *ui.Context, p settingsPalette, title, hint string, rows []pluginRow, busy bool) {
	renderSettingsSection(c, p, title, hint, func() {
		for i, r := range rows {
			if i > 0 {
				ui.Box(c).Height(1).FillWidth().Background(p.border)
			}
			ui.Row(c.Key(r.prefix)).FillWidth().AlignItems(ui.Center).Gap(8).Padding(12, 16).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					renderPluginName(c, p, r)
					detail := fmt.Sprintf("%d 个关联服务", r.count)
					if r.pack != nil {
						if len(r.pending) > 0 {
							detail = fmt.Sprintf("%d 个服务，%d 个待恢复", r.count, len(r.pending))
						}
						access := "联网时询问"
						if slices.Contains(strings.Split(r.network.Value, ", "), plugin.AllOrigins) {
							access = "允许访问所有地址"
						} else if r.pack.NetworkAllowed() {
							access = "已设置联网权限"
						}
						detail = pluginCapabilities(r.pack) + " · " + detail + " · " + access
					}
					line := settingsDescription(c, detail, p.muted).SingleLine().Ellipsis("…")
					tooltipIfTruncated(line, detail)
				})
				if r.pack == nil || len(r.pending) > 0 {
					p.button(c.Key("link"), "重新导入", busy, func() { v.pickPlugin(r.prefix) }).Label("重新导入" + r.name)
				}
				if r.pack != nil {
					p.button(c.Key("details"), "详情与权限", busy, func() { v.openPlugin(r, editPluginNetwork) }).Label("管理" + r.name)
				} else {
					p.button(c.Key("remove"), "移除配置", busy, func() { v.openPlugin(r, removePlugin) }).Label("移除配置" + r.name)
				}
			})
		}
	})
}

func renderPluginName(c *ui.Context, p settingsPalette, r pluginRow) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		name := cmp.Or(r.name, "无法加载的插件")
		title := settingsTitle(c, p, name, 13).MinWidth(0).SingleLine().Ellipsis("…")
		tooltipIfTruncated(title, name)
		if r.version != "" {
			version := ui.Text(c, r.version).FontSize(12).TextColor(p.muted).MaxWidth(110).Shrink(0).SingleLine().Ellipsis("…")
			tooltipIfTruncated(version, r.version)
		}
	})
}

func (v *View) openPlugin(r pluginRow, action pluginAction) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pluginForm = &pluginForm{pluginRow: r, action: action}
	v.pluginError = ""
}

func (v *View) pickPlugin(expected string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.pluginBusy || v.actions.PickPlugin == nil {
		return
	}
	generation := v.windowGeneration
	v.pluginBusy = true
	v.pluginError = ""
	v.enqueueTaskLocked(func() {
		pack, err := v.actions.PickPlugin(context.Background())
		v.mu.Lock()
		v.pluginBusy = false
		if generation == v.windowGeneration && !v.disposed && v.activeTab == TabPlugins {
			switch {
			case err != nil:
				v.pluginError = usermessage.Format("导入失败", err)
			case pack == nil:
			case expected != "" && expected != pack.Prefix():
				v.pluginError = "插件来源或标识不匹配，请选择原插件"
			default:
				v.pluginForm = importPluginForm(pack, pluginRows(v.settings), expected != "")
				if v.pluginForm == nil && expected != "" {
					v.pluginError = "当前版本不支持待恢复的服务，请选择其他版本"
				} else if v.pluginForm == nil {
					v.pendingToast = "该插件已安装"
				}
			}
		}
		v.mu.Unlock()
		v.invalidate()
	})
}

func importPluginForm(pack *plugin.Package, rows []pluginRow, restoring bool) *pluginForm {
	form := &pluginForm{
		pluginRow: pluginRow{prefix: pack.Prefix(), name: pack.Name, version: pack.Version, pack: pack},
		action:    installPlugin, suggested: strings.Join(pack.Permissions.Network, ", "),
	}
	form.network.Value = form.suggested
	for _, old := range rows {
		if old.prefix != form.prefix {
			continue
		}
		// Reimporting an identical archive can repair a stale binding, but
		// replacing a working installation cannot help if the capability is absent.
		same := old.pack != nil && old.pack.Digest == pack.Digest
		if (same || restoring && len(old.pending) > 0) && !slices.ContainsFunc(old.pending, pack.Has) {
			return nil
		}
		form.action = updatePlugin
		form.count = old.count
		// Preserve an explicit empty grant even if the archive is missing.
		form.network = old.network
		if len(old.digest) >= 16 && old.digest != pack.Digest {
			form.previousVersion, form.previousDigest = old.version, old.digest
		}
		break
	}
	return form
}

func (v *View) renderPluginDialog(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	form := v.pluginForm
	if form == nil {
		v.mu.Unlock()
		return
	}
	f, busy, problem := *form, v.pluginBusy, v.pluginError
	v.mu.Unlock()
	closeDialog := func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		if !v.pluginBusy {
			v.pluginForm = nil
			v.pluginError = ""
		}
	}
	title, confirm := "安装插件", "安装"
	switch f.action {
	case updatePlugin:
		title, confirm = "更新并关联插件", "更新并关联"
	case editPluginNetwork:
		title, confirm = "详情与权限", "保存权限"
	case removePlugin:
		cancel := closeDialog
		confirm = "移除配置"
		if f.pack != nil {
			confirm = "卸载"
			// Canceling removal should return to the unsaved permissions draft.
			cancel = func() { v.openPlugin(f.pluginRow, editPluginNetwork) }
		}
		open := true
		shared.ConfirmDialog(c.Key("remove-plugin"), &open, shared.ConfirmDialogOptions{
			Title:   confirm + "「" + cmp.Or(f.name, "无法加载的插件") + "」？",
			Message: fmt.Sprintf("将删除 %d 个关联服务及其配置和凭证。正在使用的识别或语音服务将切回本机", f.count),
			Colors:  shared.ConfirmDialogColors{Dark: p.dark, Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
			Content: func() {
				if problem != "" {
					settingsDescription(c, problem, p.error)
				}
			},
			CancelLabel: "取消", ConfirmLabel: confirm, Disabled: busy,
			OnCancel: func() {
				if !busy {
					cancel()
				}
			},
			OnConfirm: func() { v.commitPlugin(form) },
		})
		return
	}
	granted, _ := plugin.NetworkInput(f.network.Value)
	all := slices.Contains(granted, plugin.AllOrigins)
	renderServiceDialog(c.Key("plugin-dialog"), p, title, false, closeDialog, func(_, maxH float32) {
		renderFormHeader(c, p, title, "关闭"+title, busy, nil, closeDialog)
		scrollH := maxH - 196
		if problem != "" {
			scrollH -= 48
		}
		ui.Scroll(c.Key("permissions")).FillWidth().MaxHeight(max(100, scrollH)).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Padding(2, 12, 2, 2).Children(func() {
				renderPluginDetails(c, p, f, granted)
				renderPluginNetwork(c, p, f, granted, busy, func(value string) {
					v.mu.Lock()
					defer v.mu.Unlock()
					form.network.Value = value
				})
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(p.divider)
		if problem != "" {
			errorText := settingsDescription(c, problem, p.error).MaxLines(2).Ellipsis("…")
			tooltipIfTruncated(errorText, problem)
		}
		if f.action == updatePlugin && f.count > 0 {
			settingsDescription(c, fmt.Sprintf("共 %d 个已有服务，确认后将关联插件支持的服务并沿用原有凭证，已删除字段的凭证将清除", f.count), p.warning)
		} else if all {
			settingsDescription(c, "插件可向任意地址发送原文、截图和服务凭证，包括本机和内网地址", p.warning)
		} else if strings.TrimSpace(f.network.Value) == "" {
			settingsDescription(c, "插件可读取原文、截图和当前服务的凭证，请确认来源可信", p.warning)
		} else {
			settingsDescription(c, "插件可向上述地址发送原文、截图和当前服务的凭证，请确认来源可信", p.warning)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if f.action == editPluginNetwork {
				p.button(c.Key("remove"), "卸载插件", busy, func() { v.openPlugin(f.pluginRow, removePlugin) }).Label("卸载" + f.name)
			}
			ui.Spacer(c)
			p.button(c.Key("cancel"), "取消", busy, closeDialog)
			p.saveButton(c.Key("confirm"), confirm, busy, false, func() { v.commitPlugin(form) })
		})
	})
}

func renderPluginNetwork(c *ui.Context, p settingsPalette, f pluginForm, granted []string, busy bool, change func(string)) {
	if f.action == installPlugin {
		if suggested := f.suggested; suggested != "" {
			renderSettingsCard(c.Key("suggested"), p, func() {
				renderSwitchRow(c, p, "允许访问以下地址", suggested, "切换安装时授权", f.network.Value != "", false, busy, func(on bool) {
					if on {
						change(suggested)
					} else {
						change("")
					}
				})
			})
		}
		settingsDescription(c, "访问未授权的地址时会询问，安装后可在「详情与权限」中管理地址", p.muted)
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		settingsTitle(c, p, "允许访问的地址", 13)
		network := f.network.Value
		input := ui.TextArea(c.Key("network"), &network).Label("编辑允许访问的地址").Placeholder("如 api.example.com, http://localhost:1188").PlaceholderColor(p.placeholder).FillWidth().Lines(2, 3).Padding(8, 10).FontSize(13).Radius(6).Disabled(busy)
		if input.Changed() {
			change(network)
		}
		all := slices.Contains(granted, plugin.AllOrigins)
		switch {
		case f.action == updatePlugin && plugin.AddsWildcard(f.network.Original, granted):
			settingsDescription(c, "如需新增通配符，请在更新后前往「详情与权限」设置", p.warning)
		case all && f.action == updatePlugin:
			settingsDescription(c, "更新后，插件仍可访问所有地址，包括本机和内网地址", p.warning)
		case all:
			settingsDescription(c, "仅对完全信任的插件使用 *，移除后其余地址仍然有效", p.muted)
		case f.action == editPluginNetwork:
			settingsDescription(c, "用逗号或换行分隔，*.example.com 匹配各级子域名，* 允许所有地址", p.muted)
		default:
			settingsDescription(c, "可粘贴完整网址，多个地址用逗号和空格分隔", p.muted)
		}
	})
}

func renderPluginDetails(c *ui.Context, p settingsPalette, f pluginForm, granted []string) {
	pack := f.pack
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		renderPluginName(c, p, f.pluginRow)
		info := pluginCapabilities(pack)
		if pack.Author != "" {
			info += " · " + pack.Author
		}
		summary := settingsDescription(c, info, p.muted).MaxLines(2).Ellipsis("…")
		tooltipIfTruncated(summary, info)
		if pack.Description != "" {
			description := settingsDescription(c, pack.Description, p.muted).MaxLines(3).Ellipsis("…")
			tooltipIfTruncated(description, pack.Description)
		}
	})
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		detail := func(label, value, tooltip string) {
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
				ui.Text(c, label).Width(72).FontSize(12).LineHeight(1.5).TextColor(p.muted)
				text := ui.Text(c, value).Grow(1).MinWidth(0).FontSize(12).LineHeight(1.5).TextColor(p.fg)
				if tooltip != "" {
					text.Tooltip(tooltip)
				}
			})
		}
		detail("插件标识", pack.Source.DisplayName()+" · "+pack.ID, "")
		detail("文件指纹", pack.Digest[:16], pack.Digest)
		var secrets []string
		for _, key := range pack.SecretFields() {
			secrets = append(secrets, pack.Settings[key].Label)
		}
		if len(secrets) > 0 {
			detail("可读取的凭证", strings.Join(secrets, "、"), "")
		}
		if f.previousDigest != "" {
			detail("原文件指纹", f.previousDigest[:16], f.previousDigest)
			if f.previousVersion == pack.Version {
				settingsDescription(c, "版本号相同，文件指纹已改变，请核实插件来源后再关联", p.warning)
			} else {
				settingsDescription(c, "原版本 "+f.previousVersion+"，插件内容已改变", p.warning)
			}
		}
		if f.action == updatePlugin {
			suggested, _ := plugin.Origins(f.suggested)
			pending := slices.DeleteFunc(suggested, func(origin string) bool { return plugin.AllowsOrigin(granted, origin) })
			if len(pending) > 0 {
				detail("访问时询问", strings.Join(pending, "、"), "")
			}
		}
	})
}

func (v *View) commitPlugin(form *pluginForm) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pluginBusy || v.disposed || v.pluginForm != form {
		return
	}
	f := *form
	if f.action == editPluginNetwork {
		if v.actions.SavePluginNetwork == nil {
			return
		}
	} else {
		if v.actions.ChangePlugin == nil {
			return
		}
		for id := range v.serviceDrafts {
			if strings.HasPrefix(id, form.prefix) {
				v.pluginError = "请先保存或放弃该插件的服务更改"
				return
			}
		}
	}
	v.pluginBusy = true
	v.enqueueTaskLocked(func() {
		var err error
		switch f.action {
		case editPluginNetwork:
			err = v.actions.SavePluginNetwork(f.pack, f.network)
		case removePlugin:
			err = v.actions.ChangePlugin(f.prefix, nil, plugin.NetworkEdit{})
		case installPlugin, updatePlugin:
			err = v.actions.ChangePlugin(f.prefix, f.pack, f.network)
		}
		v.mu.Lock()
		v.pluginBusy = false
		if !v.disposed {
			if err != nil {
				v.pluginError = usermessage.Format("操作失败", err)
			} else {
				v.pluginError = ""
				v.pluginForm = nil
				// The runtime cancels affected probes on revocation. A grant
				// addition or reorder must not stop an active connection test.
				if f.action != editPluginNetwork {
					v.credentialsLoaded = false
					v.credentials = CredentialStatus{}
					v.resetServiceProbesLocked(f.prefix)
				}
				if v.actions.GetSettings != nil {
					v.setSettingsLocked(v.actions.GetSettings())
				}
			}
		}
		v.mu.Unlock()
		v.invalidate()
	})
}

func (v *View) renderPluginFields(c *ui.Context, p settingsPalette, pack *plugin.Package, current plugin.Values, busy bool, change func(plugin.Values)) {
	values := current.Map()
	for _, key := range pack.Fields() {
		f := pack.Settings[key]
		if f.Type == "secret" {
			continue
		}
		value := f.Value(values, key)
		set := func(x string) {
			if x == fmt.Sprint(f.Default) {
				delete(values, key)
			} else {
				values[key] = x
			}
			change(plugin.Encode(values))
		}
		field := c.Key(key)
		switch f.Type {
		case "boolean":
			renderSwitchRow(field, p, f.Label, f.Description, "切换"+f.Label, value == "true", false, busy, func(on bool) { set(fmt.Sprint(on)) })
			continue
		case "select":
			i := slices.IndexFunc(f.Options, func(o plugin.Choice) bool { return o.Value == value })
			renderServiceFieldLabel(field, p, f.Label, !f.Required)
			renderSelect(field.Key("select"), p, f.Options[max(i, 0)], f.Options, func(o plugin.Choice) string { return cmp.Or(o.Label, o.Value) }, selectOptions{label: "选择" + f.Label, popup: f.Label + "选项", disabled: busy, menuWidth: 220}, func(o plugin.Choice) { set(o.Value) }).FillWidth()
		case "multiline":
			renderServiceFieldLabel(field, p, f.Label, !f.Required)
			if ui.TextArea(field.Key("input"), &value).Label("编辑"+f.Label).Placeholder(f.Placeholder).PlaceholderColor(p.placeholder).FillWidth().Lines(3, 5).Padding(7, 10).Radius(6).FontSize(13).Disabled(busy).Changed() {
				set(value)
			}
		default:
			v.renderServiceField(field, p, pack.Prefix(), serviceEditorField{label: f.Label, optional: !f.Required, placeholder: f.Placeholder, value: value}, busy, set)
		}
		if f.Description != "" {
			help := settingsDescription(field.Key("help"), f.Description, p.muted).MaxLines(2).Ellipsis("…")
			tooltipIfTruncated(help, f.Description)
		}
	}
}
