package settings

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

func (v *View) renderConnectionFields(p settingsPalette, svc string, def config.ServiceDefinition, saved config.ServiceSettings, draft serviceDraft, stored []string, magpie magpieStatus, locked bool) {
	opts := saved.Find(svc)
	var name, baseURL string
	if opts != nil {
		name, baseURL = opts.Name, opts.BaseURL
	}
	if def.InstancePrefix != "" {
		renderServiceField(p, serviceEditorField{
			label: "服务名称", optional: true, help: "显示在左侧列表、译文卡片与历史记录中",
			placeholder: def.Name, text: setting(v, func() string { return draftValue(v.serviceDrafts[svc].name, name) }),
		}, locked, func(value string) { v.editServiceName(svc, value) })
	}
	if pack := plugin.Lookup(svc); pack != nil {
		var savedValues plugin.Values
		if opts != nil {
			savedValues = opts.Plugin.Data().Values
		}
		values := setting(v, func() plugin.Values {
			if d := v.serviceDrafts[svc].pluginValues; d != nil {
				return *d
			}
			return savedValues
		})
		v.renderPluginFields(p, pack, values, locked, func(next plugin.Values) {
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
			v.postReadback()
		})
	}
	address := def.Address
	renderAddress := func() {
		value := draftValue(draft.baseURL, baseURL)
		base := serviceEditorField{label: address.Label, optional: !address.Required, help: address.Help, placeholder: address.Placeholder, value: value, text: setting(v, func() string { return draftValue(v.serviceDrafts[svc].baseURL, baseURL) })}
		if opts == nil && config.IsOpenAICompatibleID(svc) {
			base.showLink = setting(v, func() bool { return v.serviceDrafts[svc].canUseMagpie(svc) })
			v.magpieLink(&base, magpie, draft.magpie, func() { v.fillMagpieService(svc, magpie.gateway) })
		}

		renderServiceField(p, base, locked, func(value string) { v.editServiceBaseURL(svc, value) })
	}
	if address.Resolve != nil && !address.AfterCredentials {
		renderAddress()
	}

	if svc == "magpie" {
		v.renderMagpieOptions(p, saved.MagpieOptions(), magpie, locked)
	} else if def.Model {
		field := serviceEditorField{label: "模型", value: draftValue(draft.model, saved.ModelName(svc))}
		if draft.magpie {
			field.placeholder = "请输入模型 ID"
			field.models = magpie.modelsFor(draftValue(draft.baseURL, ""))
		} else {
			field.text = setting(v, func() string { return draftValue(v.serviceDrafts[svc].model, saved.ModelName(svc)) })
			field.optional, field.help = true, "留空恢复默认模型"
			field.placeholder = def.Defaults.Model
		}

		renderServiceField(p, field, locked, func(value string) { v.editServiceModel(svc, value) })
	}

	for _, field := range def.Selects {
		value, edited := draft.selections[field.Name]
		if !edited {
			value = savedSelection(field, opts, def.Defaults)
		}

		renderOptionSelect(p, def.Name, field, value, locked, func(value string) {
			v.editServiceSelection(svc, field, value)
		})
	}

	type endpoint struct{ baseChanged, official, local bool }
	addressState := setting(v, func() endpoint {
		d := v.serviceDrafts[svc]
		raw := draftValue(d.baseURL, baseURL)
		current := config.TranslationDefinitionAt(svc, raw)
		return endpoint{strings.TrimSpace(raw) != baseURL, strings.TrimSpace(raw) == "" || officialOpenAIEndpoint(raw), len(current.Credentials) > 0 && current.Credentials[0].Optional}
	})
	ui.Dynamic(func() {
		addr := addressState.Get()
		v.mu.Lock()
		draft, _ := v.snapshotServiceDraftLocked(svc)
		v.mu.Unlock()
		def := config.TranslationDefinitionAt(svc, draftValue(draft.baseURL, baseURL))
		console := svc
		if def.Console == "" {
			console = ""
		}
		if config.IsOpenAICompatibleID(svc) {
			console = ""
			if addr.official {
				console = def.ID
			}
		}
		for i, spec := range def.Credentials {
			edit := draft.credentials[spec.Name]
			field := serviceEditorField{
				credential: spec.Name, label: spec.Label, optional: spec.Optional,
				help: spec.Help, placeholder: spec.Placeholder, text: setting(v, func() string { return v.serviceDrafts[svc].credentials[spec.Name].value }),
				remove: edit.remove,
			}
			if slices.Contains(stored, spec.Name) {
				field.onToggle = func() { v.toggleCredentialRemoval(svc, spec.Name) }
				field.placeholder = "已保存，留空保留"
				if addr.baseChanged {
					field.placeholder = "留空时会向新地址发送已保存的凭证"
				}
				if field.help == "" {
					field.help = "凭证已加密保存在系统密钥环中"
				}
			}
			if i == 0 && console != "" {
				field.link = consoleCaption
				field.onLink = func() { v.openKeyPageAsync(v.actions.OpenKeyPage, console) }
			}

			renderServiceField(p, field, locked, func(value string) {
				v.editServiceCredential(svc, spec.Name, value)
			})
		}
	})
	if address.Resolve != nil && address.AfterCredentials {
		renderAddress()
	}
	if def.Note != "" {
		ui.Text(def.Note).Style(s.FontSize(12), s.TextColor(p.muted))
	}
}

func savedSelection(field service.SelectField, item *config.Service, defaults config.ServiceOptions) string {
	if item != nil {
		return field.Value(&item.ServiceOptions, &defaults)
	}
	return field.Value(nil, &defaults)
}

func renderOptionSelect(p settingsPalette, provider string, field service.SelectField, value string, locked bool, onChange func(string)) {
	selected, _ := field.Choice(value)
	title := provider + " " + field.Label
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		renderServiceFieldLabel(p, field.Label, false)

		renderSelect(p, selected, field.Choices, func(choice service.Choice) string {
			return cmp.Or(choice.Label, choice.Value)
		}, selectOptions{
			label: "选择 " + title, popup: title + "选项", disabled: locked, menuWidth: 210,
		}, func(choice service.Choice) { onChange(choice.Value) }).Style(s.Width(s.Fill))
	})
}

type serviceEditorField struct {
	showLink                                    *ui.Signal[bool]
	text                                        *ui.Signal[string]
	inlineHint                                  string
	models                                      []string
	credential, label, help, placeholder, value string
	link                                        string
	onLink                                      func()
	onToggle                                    func()
	optional, remove                            bool
}

func renderServiceFieldLabel(p settingsPalette, label string, optional bool) ui.Element {
	var hint ui.Element
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg), s.SingleLine(true), s.Ellipsis("…"))
		if optional {
			hint = ui.Text("选填").Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		}
	})
	return hint
}

func renderServiceField(p settingsPalette, field serviceEditorField, locked bool, onChange func(string)) {
	if field.remove {
		field.placeholder, field.value = "保存后清除", ""
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		var hint ui.Element
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center)).Children(func() {
			hint = renderServiceFieldLabel(p, field.label, field.optional)
			if field.inlineHint != "" || field.onLink != nil {
				ui.Spacer()
			}
			if field.inlineHint != "" {
				ui.Text(field.inlineHint).Style(s.FontSize(11.5), s.TextColor(p.muted), s.Margin(0, 8, 0, 0))
			}
			if field.onLink != nil {
				ui.Show(func() bool { return field.showLink == nil || field.showLink.Get() }, func() {
					link := ui.ButtonBase().Group().Key(field.link).Label(field.link).Style(s.Cursor(s.CursorPointer)).
						Disabled(locked).OnClick(field.onLink)
					link.Children(func() {
						text := ui.Text(field.link).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.accentText), s.SingleLine(true))

						text.Style(s.GroupHover(s.Underline(true)))
					})
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			if len(field.models) > 0 {
				renderModelInput(p, field, locked, onChange)
				return
			}

			value := field.text
			if value == nil || field.remove {
				value = ui.NewSignal(field.value)
			}
			input := settingsTextInput(value).Placeholder(field.placeholder).Password(field.credential != "")
			input.Label("编辑"+field.label).DescribedBy(hint).Style(s.PlaceholderColor(p.placeholder), s.Grow(1), s.MinWidth(0)).Disabled(locked)
			input.OnChange(func() { onChange(value.Peek()) })
			if field.onToggle != nil {
				action := "清除"
				if field.remove {
					action = "撤销清除"
				}

				p.button(action, locked, field.onToggle).Label(action + field.label)
			}
		})
		if field.help != "" {
			ui.Text(field.help).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
		}
	})
}
