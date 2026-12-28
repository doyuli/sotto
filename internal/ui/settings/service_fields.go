package settings

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/service"
)

func credentialFieldsFor(name string) config.CredentialFields {
	return config.TranslationDefinition(name).Credentials
}

const consoleCaption = "前往控制台获取凭证"

// A compatible gateway issues its own keys.
func officialOpenAIEndpoint(base string) bool {
	return strings.TrimRight(strings.TrimSpace(base), "/") == config.DefaultOpenAIBaseURL
}

func (v *View) renderConnectionFields(c *ui.Context, p settingsPalette, svc string, def config.ServiceDefinition, saved config.ServiceSettings, draft serviceDraft, stored []string, magpie magpieStatus, locked bool) {
	console := svc
	if def.Console == "" {
		console = ""
	}
	opts := saved.Find(svc)
	var name, baseURL string
	if opts != nil {
		name, baseURL = opts.Name, opts.BaseURL
	}
	if def.InstancePrefix != "" {
		renderServiceField(c.Key("name"), p, serviceEditorField{
			label: "服务名称", optional: true, help: "显示在左侧列表、译文卡片与历史记录中",
			placeholder: def.Name, value: draftValue(draft.name, name),
		}, locked, func(value string) { v.editServiceName(svc, value) })
	}
	if pack := plugin.Lookup(svc); pack != nil {
		var savedValues plugin.Values
		if opts != nil {
			savedValues = opts.Plugin.Data().Values
		}
		values := savedValues
		if draft.pluginValues != nil {
			values = *draft.pluginValues
		}
		v.renderPluginFields(c.Key("plugin"), p, pack, values, locked, func(next plugin.Values) {
			v.mu.Lock()
			defer v.mu.Unlock()
			if !v.canEditServiceLocked(svc) {
				return
			}
			d := v.serviceDrafts[svc]
			d.pluginValues = &next
			if savedValues == next {
				d.pluginValues = nil
			}
			v.updateServiceDraftLocked(svc, d)
		})
	}
	address := def.Address
	renderAddress := func() {
		value := draftValue(draft.baseURL, baseURL)
		base := serviceEditorField{label: address.Label, optional: !address.Required, help: address.Help, placeholder: address.Placeholder, value: value}
		if config.IsOpenAICompatibleID(svc) {
			console = ""
			if strings.TrimSpace(value) == "" || officialOpenAIEndpoint(value) {
				console = def.ID
			}
		}
		if opts == nil && draft.canUseMagpie(svc) {
			v.magpieLink(&base, magpie, draft.magpie, func() { v.fillMagpieService(svc, magpie.gateway) })
		}
		renderServiceField(c.Key("baseURL"), p, base, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}
	if address.Resolve != nil && !address.AfterCredentials {
		renderAddress()
	}

	if svc == "magpie" {
		v.renderMagpieOptions(c.Key("magpie"), p, saved.MagpieOptions(), draft, magpie, locked)
	} else if def.Model {
		field := serviceEditorField{label: "模型", value: draftValue(draft.model, saved.ModelName(svc))}
		if draft.magpie {
			field.placeholder = "请输入模型 ID"
			field.models = magpie.modelsFor(draftValue(draft.baseURL, ""))
		} else {
			field.optional, field.help = true, "留空恢复默认模型"
			field.placeholder = def.Defaults.Model
		}
		renderServiceField(c.Key("model"), p, field, locked, func(value string) { v.editServiceModel(svc, value) })
	}

	for _, field := range def.Selects {
		value, edited := draft.selections[field.Name]
		if !edited {
			value = savedSelection(field, opts, def.Defaults)
		}
		renderOptionSelect(c.Key("select:"+field.Name), p, def.Name, field, value, locked, func(value string) {
			v.editServiceSelection(svc, field, value)
		})
	}

	for i, spec := range def.Credentials {
		edit := draft.credentials[spec.Name]
		field := serviceEditorField{
			credential: spec.Name, label: spec.Label, optional: spec.Optional,
			help: spec.Help, placeholder: spec.Placeholder, value: edit.value,
			remove: edit.remove,
		}
		if slices.Contains(stored, spec.Name) {
			field.onToggle = func() { v.toggleCredentialRemoval(svc, spec.Name) }
			field.placeholder = "已保存，留空保留"
			if field.help == "" {
				field.help = "凭证已加密保存在系统密钥环中"
			}
		}
		if i == 0 && console != "" {
			field.link = consoleCaption
			field.onLink = func() { v.openKeyPageAsync(v.actions.OpenKeyPage, console) }
		}
		renderServiceField(c.Key(spec.Name), p, field, locked, func(value string) {
			v.editServiceCredential(svc, spec.Name, value)
		})
	}

	if address.Resolve != nil && address.AfterCredentials {
		renderAddress()
	}
	if def.Note != "" {
		ui.Text(c, def.Note).FontSize(12).TextColor(p.muted)
	}
}

func savedSelection(field service.SelectField, item *config.Service, defaults config.ServiceOptions) string {
	if item != nil {
		return field.Value(&item.ServiceOptions, &defaults)
	}
	return field.Value(nil, &defaults)
}

func renderOptionSelect(c *ui.Context, p settingsPalette, provider string, field service.SelectField, value string, locked bool, onChange func(string)) {
	selected, _ := field.Choice(value)
	title := provider + " " + field.Label
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		renderServiceFieldLabel(c, p, field.Label, false)
		renderSelect(c.Key("picker"), p, selected, field.Choices, func(choice service.Choice) string {
			return cmp.Or(choice.Label, choice.Value)
		}, selectOptions{
			label: "选择 " + title, popup: title + "选项", disabled: locked, menuWidth: 210,
		}, func(choice service.Choice) { onChange(choice.Value) }).FillWidth()
	})
}

type serviceEditorField struct {
	inlineHint                                  string
	models                                      []string
	credential, label, help, placeholder, value string
	link                                        string
	onLink                                      func()
	onToggle                                    func()
	optional, remove                            bool
}

func renderServiceFieldLabel(c *ui.Context, p settingsPalette, label string, optional bool) ui.Element {
	var hint ui.Element
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(p.fg).SingleLine().Ellipsis("…")
		if optional {
			hint = ui.Text(c, "选填").FontSize(12).TextColor(p.muted).SingleLine()
		}
	})
	return hint
}

// Keep replacement text in the editor for Undo, never in a cleared request or save.
func credentialSnapshot(values map[string]string, cleared map[string]bool) (map[string]string, map[string]bool) {
	values = maps.Clone(values)
	for name, remove := range cleared {
		if remove {
			delete(values, name)
		}
	}
	return values, maps.Clone(cleared)
}

func toggleCleared(cleared map[string]bool, name string) {
	if cleared[name] {
		delete(cleared, name)
	} else {
		cleared[name] = true
	}
}

func (status EngineCredentialStatus) field(spec service.CredentialField, value string, removed, local, changed bool, toggle func()) serviceEditorField {
	f := serviceEditorField{label: spec.Label, credential: spec.Name, optional: spec.Optional, help: spec.Help, value: value}
	f.placeholder = cmp.Or(spec.Placeholder, "请输入 "+spec.Label)
	if local && spec.Optional {
		f.placeholder = "仅在本机服务需要认证时填写"
	}
	if slices.Contains(status.Stored, spec.Name) || removed {
		f.remove, f.onToggle = removed, toggle
		f.placeholder = "已保存，留空保留"
		if changed {
			f.placeholder = "留空时会向新地址发送已保存的凭证"
		}
	}
	return f
}

func renderServiceField(c *ui.Context, p settingsPalette, field serviceEditorField, locked bool, onChange func(string)) {
	if field.remove {
		field.placeholder, field.value = "保存后清除", ""
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		var hint ui.Element
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Children(func() {
			hint = renderServiceFieldLabel(c, p, field.label, field.optional)
			if field.inlineHint != "" || field.onLink != nil {
				ui.Spacer(c)
			}
			if field.inlineHint != "" {
				ui.Text(c, field.inlineHint).FontSize(11.5).TextColor(p.muted).Margin(0, 8, 0, 0)
			}
			if field.onLink != nil {
				link := ui.ButtonBase(c.Key(field.link)).Label(field.link).Cursor(ui.CursorPointer).
					Disabled(locked).OnClick(field.onLink)
				link.Children(func() {
					text := ui.Text(c, field.link).FontSize(12).FontWeight(500).TextColor(p.accentText).SingleLine()
					if link.Hovered() {
						text.Underline()
					}
				})
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if len(field.models) > 0 {
				renderModelInput(c.Key("model-input"), p, field, locked, onChange)
				return
			}
			input := settingsTextInput(c.Key("input"), &field.value).
				Label("编辑" + field.label).DescribedBy(hint).
				Placeholder(field.placeholder).
				PlaceholderColor(p.placeholder).
				Disabled(locked).
				Grow(1).
				MinWidth(0)
			if field.credential != "" {
				input.Password()
			}
			if input.Changed() && !locked {
				onChange(field.value)
			}
			if field.onToggle != nil {
				action := "清除"
				if field.remove {
					action = "撤销清除"
				}
				p.button(c.Key("remove"), action, locked, field.onToggle).Label(action + field.label)
			}
		})
		if field.help != "" {
			ui.Text(c, field.help).FontSize(11.5).TextColor(p.muted).SingleLine().Ellipsis("…")
		}
	})
}
