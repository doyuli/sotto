package service

import (
	"errors"
	"slices"
	"strings"
)

// Bind keeps the persisted options typed while the editor works with named changes.
// Choice labels are only for display, the provider receives the selected value.
type SelectField struct {
	Name, Label string
	Bind        func(*ServiceOptions) *string
	Choices     []Choice
}

type Choice struct {
	Value, Label string
}

type SelectFields []SelectField

func ModelSelect(models ...Choice) SelectField {
	return SelectField{
		Name: "model", Label: "模型",
		Bind:    func(o *ServiceOptions) *string { return &o.Model },
		Choices: models,
	}
}

func (fields SelectFields) Clone() SelectFields {
	out := slices.Clone(fields)
	for i := range out {
		out[i].Choices = slices.Clone(out[i].Choices)
	}
	return out
}

func (fields SelectFields) find(name string) (SelectField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return SelectField{}, false
}

// Value resolves stale or missing selections identically in the editor and requests.
func (f SelectField) Value(options, defaults *ServiceOptions) string {
	if options != nil {
		value := strings.TrimSpace(*f.Bind(options))
		if _, valid := f.Choice(value); valid {
			return value
		}
	}
	return *f.Bind(defaults)
}

func (f SelectField) Choice(value string) (Choice, bool) {
	for _, choice := range f.Choices {
		if choice.Value == value {
			return choice, true
		}
	}
	return Choice{}, false
}

// Preview and save must validate prompt modes against the same edited model.
// Apply only changed fields so a draft cannot overwrite newer unrelated settings.
func (d ServiceDefinition) ApplyOptionEdits(o *ServiceOptions, model *string, selections map[string]string) error {
	if model == nil && len(selections) == 0 {
		return nil
	}
	next := *o
	if model != nil {
		if !d.Model {
			return errors.New("该服务不支持修改模型")
		}
		next.Model = strings.TrimSpace(*model)
	}
	for name, value := range selections {
		field, found := d.Selects.find(name)
		if _, valid := field.Choice(value); !found || !valid {
			return errors.New("该服务不支持此选项")
		}
		*field.Bind(&next) = value
	}
	*o = next
	return nil
}
