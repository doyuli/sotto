package settings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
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

func (v *View) renderPlugins(p settingsPalette) {
	type listState struct {
		busy, dialog bool
		err          string
		rows         []pluginRow
	}
	state := snapshot(v, func() listState {
		return listState{v.pluginBusy, v.pluginForm != nil, v.pluginError, pluginRows(v.settings)}
	})
	ui.Dynamic(func() {
		state.Get()

		v.mu.Lock()
		cfg, busy, problem := v.settings, v.pluginBusy, v.pluginError
		dialogOpen := v.pluginForm != nil
		v.mu.Unlock()

		rows := pluginRows(cfg)
		renderSettingsHeading(p, "插件", "安装后，前往「翻译服务」「文字识别」或「语音合成」配置并启用服务", settingsPageTitleSize)
		ui.Column().Style(style.Width(style.Fill), style.Gap(settingsSectionGap)).Children(func() {
			renderSettingsCard(p, func() {
				title := "安装与更新"
				if len(rows) == 0 {
					title = "尚未安装插件"
				}
				renderSettingRow(p, title, "选择本地 .sottoplugin 或 .bobplugin 文件，重新导入即可更新", false, func() {
					p.saveButton("导入插件", false, busy, func() { v.pickPlugin("") })
				})
			})
			settingsDescription("插件可读取交给它的原文、截图和服务凭证，请只安装来源可信的插件", p.muted)
			if problem != "" && !dialogOpen {
				settingsDescription(problem, p.error)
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
			v.renderPluginGroup(p, "待恢复", "插件缺失或版本不匹配，已保留服务配置，请重新导入原插件", missing, busy)
		}
		if len(installed) > 0 {
			v.renderPluginGroup(p, "已安装", "", installed, busy)
		}
	})
}

func (v *View) renderPluginGroup(p settingsPalette, title, hint string, rows []pluginRow, busy bool) {
	renderSettingsSection(p, title, hint, func() {
		for i, r := range rows {
			if i > 0 {
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.border))
			}
			ui.Row().Key(r.prefix).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Padding(12, 16)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					renderPluginName(p, r)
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
					line := settingsDescription(detail, p.muted).Style(style.SingleLine(true), style.Ellipsis("…"))
					line.TooltipTruncated()
				})
				if r.pack == nil || len(r.pending) > 0 {
					p.button("重新导入", busy, func() { v.pickPlugin(r.prefix) }).Label("重新导入" + r.name)
				}
				if r.pack != nil {
					p.button("详情与权限", busy, func() { v.openPlugin(r, editPluginNetwork) }).Label("管理" + r.name)
				} else {
					p.button("移除配置", busy, func() { v.openPlugin(r, removePlugin) }).Label("移除配置" + r.name)
				}
			})
		}
	})
}

func renderPluginName(p settingsPalette, r pluginRow) {
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
		name := cmp.Or(r.name, "无法加载的插件")
		title := settingsTitle(p, name, 13).Style(style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
		title.TooltipTruncated()
		if r.version != "" {
			version := ui.Text(r.version).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxWidth(110), style.NoShrink(true), style.SingleLine(true), style.Ellipsis("…"))
			version.TooltipTruncated()
		}
	})
}

func (v *View) openPlugin(r pluginRow, action pluginAction) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pluginForm = &pluginForm{pluginRow: r, action: action}
	v.pluginError = ""
}

func (v *View) pickPlugin(expected string) {
	defer v.postReadback()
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
		v.notify()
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

func (v *View) renderPluginDialog(p settingsPalette) {
	type dialogState struct {
		form *pluginForm
		busy bool
		err  string
	}
	state := setting(v, func() dialogState { return dialogState{v.pluginForm, v.pluginBusy, v.pluginError} })
	ui.Dynamic(func() {
		state.Get()

		v.mu.Lock()
		form := v.pluginForm
		if form == nil {
			v.mu.Unlock()
			return
		}
		f, busy, problem := *form, v.pluginBusy, v.pluginError
		v.mu.Unlock()
		closeDialog := func() {
			defer v.postReadback()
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
			shared.ConfirmDialog(ui.NewSignal(true), shared.ConfirmDialogOptions{
				Title:   confirm + "「" + cmp.Or(f.name, "无法加载的插件") + "」？",
				Message: fmt.Sprintf("将删除 %d 个关联服务及其配置和凭证。正在使用的识别或语音服务将切回本机", f.count),
				Colors:  shared.ConfirmDialogColors{Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
				Content: func() {
					if problem != "" {
						settingsDescription(problem, p.error)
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
		network := setting(v, func() string { return form.network.Value })
		grants := ui.NewMemoFunc(func() []string { g, _ := plugin.NetworkInput(network.Get()); return g }, slices.Equal[[]string])

		renderServiceDialog(title, false, closeDialog, func(_ int, maxH func() float32) {
			renderFormHeader(p, title, "关闭"+title, busy, nil, closeDialog)
			inset := float32(196)
			if problem != "" {
				inset += 48
			}
			ui.ScrollView().Key("permissions").Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return max(100, maxH()-inset) })).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(12), style.Padding(2, 12, 2, 2)).Children(func() {
					renderPluginDetails(p, f, grants)
					renderPluginNetwork(p, f, network, grants, busy, func(value string) {
						v.mu.Lock()
						defer v.mu.Unlock()
						if v.pluginForm == form && !v.pluginBusy {
							form.network.Value = value
							v.postReadback()
						}
					})
				})
			})

			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.divider))
			if problem != "" {
				errorText := settingsDescription(problem, p.error).Style(style.MaxLines(2), style.Ellipsis("…"))
				errorText.TooltipTruncated()
			}
			ui.Dynamic(func() {
				all := slices.Contains(grants.Get(), plugin.AllOrigins)
				if f.action == updatePlugin && f.count > 0 {
					settingsDescription(fmt.Sprintf("共 %d 个已有服务，确认后将关联插件支持的服务并沿用原有凭证，已删除字段的凭证将清除", f.count), p.warning)
				} else if all {
					settingsDescription("插件可向任意地址发送原文、截图和服务凭证，包括本机和内网地址", p.warning)
				} else if strings.TrimSpace(network.Get()) == "" {
					settingsDescription("插件可读取原文、截图和当前服务的凭证，请确认来源可信", p.warning)
				} else {
					settingsDescription("插件可向上述地址发送原文、截图和当前服务的凭证，请确认来源可信", p.warning)
				}
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				if f.action == editPluginNetwork {
					p.button("卸载插件", busy, func() {
						v.mu.Lock()
						row := form.pluginRow
						v.mu.Unlock()
						v.openPlugin(row, removePlugin)
					}).Label("卸载" + f.name)
				}
				ui.Spacer()

				p.button("取消", busy, closeDialog)

				p.saveButton(confirm, busy, false, func() { v.commitPlugin(form) })
			})
		})
	})
}

func renderPluginNetwork(p settingsPalette, f pluginForm, network *ui.Signal[string], grants ui.Reader[[]string], busy bool, change func(string)) {
	if f.action == installPlugin {
		if suggested := f.suggested; suggested != "" {
			renderSettingsCard(p, func() {
				renderSwitchRow(p, "允许访问以下地址", suggested, "切换安装时授权", ui.NewSignal(f.network.Value != ""), false, busy, func(on bool) {
					if on {
						change(suggested)
					} else {
						change("")
					}
				})
			})
		}
		settingsDescription("访问未授权的地址时会询问，安装后可在「详情与权限」中管理地址", p.muted)
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		settingsTitle(p, "允许访问的地址", 13)

		input := ui.TextArea(network).Placeholder("如 api.example.com, http://localhost:1188").Lines(2, 3).Key("network").Label("编辑允许访问的地址").Style(style.PlaceholderColor(p.placeholder), style.Width(style.Fill), style.Padding(8, 10), style.FontSize(13), style.Radius(6)).Disabled(busy)

		input.OnChange(func() { change(network.Peek()) })
		ui.Dynamic(func() {
			granted := grants.Get()
			all := slices.Contains(granted, plugin.AllOrigins)
			switch {
			case f.action == updatePlugin && plugin.AddsWildcard(f.network.Original, granted):
				settingsDescription("如需新增通配符，请在更新后前往「详情与权限」设置", p.warning)
			case all && f.action == updatePlugin:
				settingsDescription("更新后，插件仍可访问所有地址，包括本机和内网地址", p.warning)
			case all:
				settingsDescription("仅对完全信任的插件使用 *，移除后其余地址仍然有效", p.muted)
			case f.action == editPluginNetwork:
				settingsDescription("用逗号或换行分隔，*.example.com 匹配各级子域名，* 允许所有地址", p.muted)
			default:
				settingsDescription("可粘贴完整网址，多个地址用逗号和空格分隔", p.muted)
			}
		})
	})
}

func renderPluginDetails(p settingsPalette, f pluginForm, grants ui.Reader[[]string]) {
	pack := f.pack
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		renderPluginName(p, f.pluginRow)
		info := pluginCapabilities(pack)
		if pack.Author != "" {
			info += " · " + pack.Author
		}
		summary := settingsDescription(info, p.muted).Style(style.MaxLines(2), style.Ellipsis("…"))
		summary.TooltipTruncated()
		if pack.Description != "" {
			description := settingsDescription(pack.Description, p.muted).Style(style.MaxLines(3), style.Ellipsis("…"))
			description.TooltipTruncated()
		}
	})
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		detail := func(label, value, tooltip string) {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(12)).Children(func() {
				ui.Text(label).Style(style.Width(72), style.FontSize(12), style.LineHeight(1.5), style.TextColor(p.muted))

				text := ui.Text(value).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12), style.LineHeight(1.5), style.TextColor(p.fg))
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
				settingsDescription("版本号相同，文件指纹已改变，请核实插件来源后再关联", p.warning)
			} else {
				settingsDescription("原版本 "+f.previousVersion+"，插件内容已改变", p.warning)
			}
		}
		if f.action == updatePlugin {
			ui.Dynamic(func() {
				granted := grants.Get()
				suggested, _ := plugin.Origins(f.suggested)
				pending := slices.DeleteFunc(suggested, func(origin string) bool { return plugin.AllowsOrigin(granted, origin) })
				if len(pending) > 0 {
					detail("访问时询问", strings.Join(pending, "、"), "")
				}
			})
		}
	})
}

func (v *View) commitPlugin(form *pluginForm) {
	defer v.postReadback()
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
		v.notify()
	})
}

func (v *View) renderPluginFields(p settingsPalette, pack *plugin.Package, current *ui.Signal[plugin.Values], busy bool, change func(plugin.Values)) {
	values := ui.NewMemoFunc(func() map[string]string { return current.Get().Map() }, maps.Equal[map[string]string, map[string]string])

	for _, key := range pack.Fields() {
		f := pack.Settings[key]
		if f.Type == "secret" {
			continue
		}
		value := ui.NewMemo(func() string { return f.Value(values.Get(), key) })
		set := func(x string) {
			values := current.Peek().Map()
			if x == fmt.Sprint(f.Default) {
				delete(values, key)
			} else {
				values[key] = x
			}
			change(plugin.Encode(values))
		}

		text := ui.NewSignal(value.Peek())
		ui.Watch(value.Get, func(next, _ string) { text.Set(next) })
		switch f.Type {
		case "boolean":

			checked := ui.NewSignal(value.Peek() == "true")
			ui.Watch(value.Get, func(next, _ string) { checked.Set(next == "true") })
			renderSwitchRow(p, f.Label, f.Description, "切换"+f.Label, checked, false, busy, func(on bool) { set(fmt.Sprint(on)) })
			continue
		case "select":
			ui.DynamicOn(value.Get, func(value string) {
				i := slices.IndexFunc(f.Options, func(o plugin.Choice) bool { return o.Value == value })

				renderServiceFieldLabel(p, f.Label, !f.Required)

				renderSelect(p, f.Options[max(i, 0)], f.Options, func(o plugin.Choice) string { return cmp.Or(o.Label, o.Value) }, selectOptions{label: "选择" + f.Label, popup: f.Label + "选项", disabled: busy, menuWidth: 220}, func(o plugin.Choice) { set(o.Value) }).Style(style.Width(style.Fill))
			})
		case "multiline":

			renderServiceFieldLabel(p, f.Label, !f.Required)

			ui.TextArea(text).Placeholder(f.Placeholder).Lines(3, 5).Label("编辑"+f.Label).Style(style.PlaceholderColor(p.placeholder), style.Width(style.Fill), style.Padding(7, 10), style.Radius(6), style.FontSize(13)).Disabled(busy).OnChange(func() { set(text.Peek()) })
		default:

			renderServiceField(p, serviceEditorField{label: f.Label, optional: !f.Required, placeholder: f.Placeholder, text: text}, busy, set)
		}
		if f.Description != "" {
			help := settingsDescription(f.Description, p.muted).Style(style.MaxLines(2), style.Ellipsis("…"))
			help.TooltipTruncated()
		}
	}
}
