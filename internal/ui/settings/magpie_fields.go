package settings

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/providers/magpie"
)

func (v *View) renderMagpieOptions(p settingsPalette, saved magpie.Options, status magpieStatus, locked bool) {
	port := setting(v, func() string { return draftValue(v.serviceDrafts["magpie"].port, magpiePortText(saved.Port)) })
	placeholder := "自动发现"
	if status.gateway.Port != 0 && status.requestedPort == saved.Port {
		placeholder += " · " + strconv.Itoa(status.gateway.Port)
	}

	renderServiceField(p, serviceEditorField{
		label: "端口", optional: true, placeholder: placeholder, text: port,
	}, locked, v.editMagpiePort)

	type selection struct {
		model  string
		edited bool
	}
	choice := setting(v, func() selection {
		d := v.serviceDrafts["magpie"]
		return selection{draftValue(d.model, saved.Model), d.port != nil}
	})
	ui.DynamicOn(choice.Get, func(current selection) {
		model, edited := current.model, current.edited
		models := status.gateway.Models
		// A pending port edit has no catalog until the new gateway is discovered.
		if edited || status.requestedPort != saved.Port {
			models = nil
		}
		autoModel := len(models) == 1
		if autoModel {
			models = append([]string{""}, models...)
		}
		ui.Column().Key("model").Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			hint := renderServiceFieldLabel(p, "模型", autoModel)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					renderSelect(p, model, models, func(id string) string {
						if id != "" {
							return id
						}
						if edited {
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

				p.button("刷新", locked || edited || status.cancel != nil, v.refreshMagpieAsync).Label("刷新 Magpie 模型")
			})
		})
	})
}

func (v *View) editMagpiePort(value string) {
	defer v.postReadback()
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
