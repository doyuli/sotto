package settings

import (
	"fmt"
	"strings"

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

func renderModelInput(c *ui.Context, p settingsPalette, field serviceEditorField, locked bool, change func(string)) {
	box := ui.ComboboxBase(c, &field.value)
	input := box.Input.Label("编辑"+field.label).AutoComplete(ui.AutoCompleteList).
		Placeholder("搜索或输入模型 ID").PlaceholderColor(p.placeholder).
		Height(settingsFieldHeight).FillWidth().Padding(6, 32, 6, 9).Radius(6).FontSize(13).
		Background(p.inputBg).Border(1, p.inputBorder).Disabled(locked)
	if input.Focused() {
		input.Border(1, p.accent)
	}
	first := ui.Local(input, "first", func() bool { return true })
	if *first && len(field.models) > 1 && field.value == "" && !locked {
		input.Focus()
		box.SetOpen(true)
	}
	*first = false
	arrow := ui.ButtonBase(c.Key("arrow")).Label("展开模型列表").Disabled(locked).
		Absolute().Right(1).Top(1).Size(28, settingsFieldHeight-2).Center().KeepFocus().Cursor(ui.CursorPointer)
	arrow.Children(func() {
		ui.Icon(c, shared.ChevronDown).Size(12, 12).TextColor(p.muted)
	})
	if arrow.Clicked() {
		input.Focus()
		box.SetOpen(!box.Open())
	}
	box.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Width(input.Bounds().W), p.panel, p.border)
		query := ""
		if box.Filtering() {
			query = strings.ToLower(strings.TrimSpace(field.value))
		}
		matched := false
		ui.Scroll(c).MaxHeight(180).FillWidth().Children(func() {
			for _, model := range field.models {
				if query != "" && !strings.Contains(strings.ToLower(model), query) {
					continue
				}
				matched = true
				item := box.Item(model).Height(settingsFieldHeight).FillWidth().Padding(0, 8).Radius(6).Cursor(ui.CursorPointer)
				if item.Highlighted() {
					item.Background(p.hover)
				}
				item.Children(func() {
					modelText := ui.Text(c, model).FontSize(13).TextColor(p.fg).SingleLine().Ellipsis("…")
					tooltipIfTruncated(modelText, model)
				})
			}
		})
		if !matched {
			ui.Text(c, "没有匹配的模型，可直接使用输入的 ID").Padding(6, 8).FontSize(12).TextColor(p.muted)
		}
	})
	if selected, ok := box.Chosen(); ok && !locked {
		change(selected)
	} else if input.Changed() && !locked {
		change(field.value)
	}
}
