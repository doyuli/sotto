package settings

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

// Text edits update the footer without replacing the editor. Only changes
// to which fields belong in the form require mounting a new set of fields.
type serviceFormState struct {
	testing                 bool
	saving, reading, magpie bool
	credentialError         string
	removed                 []string
	saved                   config.Service
	readiness               serviceReadiness
	stored                  []string
	selections              map[string]string
	gateway                 gatewayState
}

func (v *View) serviceForm(svc string) *ui.Signal[serviceFormState] {
	return snapshot(v, func() serviceFormState {
		d := v.serviceDrafts[svc]
		cfg := v.settings.Services
		state := serviceFormState{saving: v.serviceSaving[svc], testing: v.testStatuses[svc].testing, credentialError: v.credentialErrors[svc], reading: v.credentialReads[svc], magpie: d.magpie, selections: maps.Clone(d.selections), readiness: v.serviceReadinessLocked(svc)}
		if item := cfg.Find(svc); item != nil {
			state.saved = *item
			state.saved.Enabled = false
			state.saved.Manual = false
		}
		for _, field := range credentialFieldsFor(svc) {
			if slices.Contains(v.credentials.Stored, field.Name) {
				state.stored = append(state.stored, field.Name)
			}
		}
		if svc == "magpie" || cfg.Find(svc) == nil && config.IsOpenAICompatibleID(svc) {
			state.gateway = v.gatewayLocked()
		}
		for name, edit := range d.credentials {
			if edit.remove {
				state.removed = append(state.removed, name)
			}
		}
		slices.Sort(state.removed)
		return state
	})
}

type serviceActions struct {
	dirty, canSave, valid, connection, willDisable bool
	status                                         serviceTestStatus
}

func (v *View) serviceActions(svc string) *ui.Signal[serviceActions] {
	return setting(v, func() serviceActions {
		d, dirty := v.serviceDrafts[svc]
		_, canSave := v.serviceSaveStateLocked(svc, dirty)
		cfg := v.settings.Services
		base := ""
		if item := cfg.Find(svc); item != nil {
			base = item.BaseURL
		}
		def := config.TranslationDefinitionAt(svc, draftValue(d.baseURL, base))
		valid := true
		if def.Instructions {
			_, _, err := servicePrompt(svc, def, cfg, d)
			valid = err == nil
		}
		disable := cfg.IsEnabled(svc) && v.serviceReadinessLocked(svc).ready && slices.ContainsFunc(def.Credentials, func(field config.CredentialField) bool {
			edit := d.credentials[field.Name]
			return !field.Optional && (edit.remove || d.baseURL != nil && edit.value == "" && !slices.Contains(v.credentials.Stored, field.Name))
		})
		return serviceActions{dirty, canSave, valid, d.connectionChanged(), disable, v.testStatuses[svc]}
	})
}
