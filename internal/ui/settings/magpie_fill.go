package settings

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/providers/magpie"
	"sotto/internal/ui/shared"
)

func magpieName(model string) string {
	if strings.TrimSpace(model) == "" {
		return "Magpie"
	}
	return "Magpie · " + model
}

// A manual model ID is valid even if the gateway omits it from its catalog.
func magpieDefaults(gateway magpie.Gateway, name, model string) (string, string) {
	if strings.TrimSpace(model) == "" && len(gateway.Models) == 1 {
		model = gateway.Models[0]
	}
	if strings.TrimSpace(name) == "" {
		name = magpieName(model)
	}
	return name, model
}

// Only new OpenAI-compatible drafts can opt into the local gateway.
// Recheck on click in case a credential was entered after the last render.
func (d serviceDraft) canUseMagpie(svc string) bool {
	return config.IsOpenAICompatibleID(svc) && (d.magpie || len(d.credentials) == 0)
}

func (v *View) fillMagpieService(svc string, gateway magpie.Gateway) {
	defer v.publish()
	v.mu.Lock()
	defer v.mu.Unlock()
	d := v.serviceDrafts[svc]
	if v.addingService != svc || !v.canEditServiceLocked(svc) || !d.canUseMagpie(svc) {
		return
	}
	base := gateway.CompatibleURL()
	d.baseURL = &base
	if !d.magpie {
		d.magpie = true
		name, model := magpieDefaults(gateway, draftValue(d.name, ""), draftValue(d.model, ""))
		d.name, d.model = &name, &model
		d.credentials = map[string]credentialDraft{keys.OpenAIKeyFor(svc): {value: magpie.ClientID}}
	}
	v.updateServiceDraftLocked(svc, d)
}

// A manually edited address no longer belongs to the discovered gateway.
// Drop only the prefilled client ID, preserving a key the user supplied.
func (draft *serviceDraft) detachMagpie(name string) {
	if !draft.magpie {
		return
	}
	draft.magpie = false
	key := keys.OpenAIKeyFor(name)
	if draft.credentials[key].value == magpie.ClientID {
		delete(draft.credentials, key)
	}
}

func (e ocrEditor) canUseMagpie() bool {
	return e.edit.Service.Provider == config.OCROpenAI && (e.magpie || e.edit.Credentials[config.OCRSecret] == "")
}

func (e *ocrEditor) useMagpie(gateway magpie.Gateway) {
	if !e.canUseMagpie() {
		return
	}
	s := &e.edit.Service
	s.BaseURL = gateway.CompatibleURL()
	if !e.magpie {
		e.magpie = true
		e.edit.Credentials[config.OCRSecret] = magpie.ClientID
		s.Name, s.Model = magpieDefaults(gateway, s.Name, s.Model)
	}
}

func (e *ocrEditor) detachMagpie() {
	if e.magpie && e.edit.Credentials[config.OCRSecret] == magpie.ClientID {
		e.edit.Credentials[config.OCRSecret] = ""
	}
	e.magpie = false
}

// Keep suggestions tied to the endpoint the user accepted, even if a refresh
// discovers a restarted gateway on another port.
func (status magpieStatus) modelsFor(base string) []string {
	if status.gateway.Port == 0 || status.gateway.CompatibleURL() != base {
		return nil
	}
	return status.gateway.Models
}

// Use the existing label row so discovery never shifts a form under the pointer.
func (v *View) magpieLink(field *serviceEditorField, status magpieStatus, active bool, fill func()) {
	g := status.gateway
	if !active {
		if g.Port != 0 && status.cancel == nil {
			field.link, field.onLink = "使用本机 Magpie", fill
		}
		return
	}
	field.help = ""
	if status.cancel != nil {
		field.inlineHint = "正在刷新 Magpie 模型…"
		return
	}
	field.link, field.onLink = "刷新模型", v.refreshMagpieAsync
	switch {
	case g.Port != 0 && g.CompatibleURL() != field.value:
		field.inlineHint = "Magpie 端口已变更"
		field.link, field.onLink = "更新地址", fill
	case g.Port == 0:
		field.inlineHint = "未连接到本机 Magpie"
	case status.err != "" && len(g.Models) > 0:
		field.inlineHint = "刷新失败，已保留上次的模型列表"
	case status.err != "":
		field.inlineHint = "无法读取模型列表，可手动输入 ID"
	case len(g.Models) == 0:
		field.inlineHint = "请先在 Magpie 中添加模型"
	default:
		field.inlineHint = fmt.Sprintf("Magpie · %d 个模型", len(g.Models))
	}
}

func renderModelInput(p settingsPalette, field serviceEditorField, locked bool, change func(string)) {
	value := ui.NewSignal(field.value)
	box := ui.ComboboxBase(value)
	input := box.Input.AutoComplete(ui.AutoCompleteList).Placeholder("搜索或输入模型 ID")
	input.Label("编辑"+field.label).Style(style.PlaceholderColor(p.placeholder), style.Height(settingsFieldHeight), style.Width(style.Fill), style.Padding(6, 32, 6, 9), style.Radius(6), style.FontSize(13), style.Background(p.inputBg), style.BorderWidth(1), style.BorderColor(p.inputBorder), style.Focused(style.BorderColor(p.accent))).Disabled(locked)
	input.OnChange(func() { change(value.Peek()) })
	if len(field.models) > 1 && field.value == "" && !locked {
		input.AutoFocus()
		box.SetOpen(true)
	}
	arrow := ui.ButtonBase().Key("arrow").Label("展开模型列表").Disabled(locked).
		Style(style.Position(style.Absolute), style.Right(1), style.Top(1), style.Width(28), style.Height(settingsFieldHeight-2), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).KeepFocus()
	arrow.Children(func() {
		ui.Icon(shared.ChevronDown).Style(style.Width(12), style.Height(12), style.TextColor(p.muted))
	})
	arrow.OnClick(func() {
		input.Focus()
		box.SetOpen(!box.Open())
	})
	size := input.Size()
	box.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Style(style.Width(func() float32 { return size.Get().Width })), p.panel, p.border)
		ui.Dynamic(func() {
			query := ""
			if box.Filtering() {
				query = strings.ToLower(strings.TrimSpace(value.Get()))
			}
			matched := false
			ui.ScrollView().Style(style.MaxHeight(180), style.Width(style.Fill)).Children(func() {
				for _, model := range field.models {
					if query != "" && !strings.Contains(strings.ToLower(model), query) {
						continue
					}
					matched = true

					item := box.Item(model).Label(model).Style(style.Height(settingsFieldHeight), style.Width(style.Fill), style.Padding(0, 8), style.Radius(6), style.Cursor(style.CursorPointer), style.Checked(style.Background(p.hover))).OnClick(func() { change(model) })
					item.Children(func() {
						modelText := ui.Text(model).Style(style.FontSize(13), style.TextColor(p.fg), style.SingleLine(true), style.Ellipsis("…"))
						modelText.TooltipTruncated()
					})
				}
			})
			if !matched {
				ui.Text("没有匹配的模型，可直接使用输入的 ID").Style(style.Padding(6, 8), style.FontSize(12), style.TextColor(p.muted))
			}
		})
	})
}
