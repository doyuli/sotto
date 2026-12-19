package settings

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"sotto/internal/providers/magpie"
)

func (v *View) renderMagpieOptions(c *ui.Context, p settingsPalette, saved magpie.Options, draft serviceDraft, status magpieStatus, locked bool) {
	port := draftValue(draft.port, magpiePortText(saved.Port))
	placeholder := "自动发现"
	if status.gateway.Port != 0 && status.requestedPort == saved.Port {
		placeholder += " · " + strconv.Itoa(status.gateway.Port)
	}
	v.renderServiceField(c.Key("port"), p, "magpie", serviceEditorField{
		label: "端口", optional: true, placeholder: placeholder, value: port,
	}, locked, v.editMagpiePort)

	model := draftValue(draft.model, saved.Model)
	models := status.gateway.Models
	// A pending port edit has no catalog until the new gateway is discovered.
	if draft.port != nil || status.requestedPort != saved.Port {
		models = nil
	}
	autoModel := len(models) == 1
	if autoModel {
		models = append([]string{""}, models...)
	}
	ui.Column(c.Key("model")).FillWidth().Gap(5).Children(func() {
		hint := renderServiceFieldLabel(c, p, "模型", autoModel)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				renderSelect(c.Key("picker"), p, model, models, func(id string) string {
					if id != "" {
						return id
					}
					if draft.port != nil {
						return "保存端口后刷新模型"
					}
					if autoModel {
						return "自动 · " + models[1]
					}
					return "选择模型"
				}, selectOptions{
					label: "选择 Magpie 模型", popup: "Magpie 模型选项", width: 176,
					disabled: locked || len(models) == 0,
				}, func(id string) {
					v.editServiceModel("magpie", id)
				}).DescribedBy(hint)
			})
			p.button(c.Key("refresh"), "刷新", locked || draft.port != nil || status.cancel != nil, v.refreshMagpieAsync).Label("刷新 Magpie 模型")
		})
	})
}

func (v *View) editMagpiePort(value string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.canEditServiceLocked("magpie") {
		return
	}
	draft := v.serviceDrafts["magpie"]
	draft.port = changedOption(value, magpiePortText(v.settings.Services.MagpieOptions().Port))
	v.updateServiceDraftLocked("magpie", draft)
}

func magpiePortText(port int) string {
	if port == 0 {
		return ""
	}
	return strconv.Itoa(port)
}
