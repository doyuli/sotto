package service

import (
	"cmp"
	"net/url"
	"strings"

	"sotto/internal/plugin"
)

type ServiceOptions struct {
	Plugin  plugin.Binding `json:"plugin,omitzero"`
	BaseURL string         `json:"baseURL,omitempty"`
	Model   string         `json:"model,omitempty"`
	Port    int            `json:"port,omitzero"`
}

type AddressField struct {
	Label, Placeholder, Help   string
	Required, AfterCredentials bool
	Resolve                    func(string) (*url.URL, error)
}

// Definitions are static and contain no runtime clients or user state.
// ID is the built-in ID. Repeatable providers also own an instance prefix.
type ServiceDefinition struct {
	ID, Provider, Name                                       string
	InstancePrefix, InstanceName, InstanceHelp, InstanceHint string
	Credentials                                              CredentialFields
	Console, Note, AddHint, Description                      string
	Address                                                  AddressField
	Defaults                                                 ServiceOptions
	Languages                                                *LanguageCodes
	Selects                                                  SelectFields // Fixed choices, independent of the free-form Model field.
	ModeFilter                                               func(model string) bool
	EnabledByDefault, Model, Port, Instructions, Modes       bool
}

func (d ServiceDefinition) ProviderID() string { return cmp.Or(d.Provider, d.ID) }

// CanTranslate rules out only known restrictions. A model may have no fixed language list.
func (d ServiceDefinition) CanTranslate(source, target string) bool {
	if d.Languages == nil {
		return true
	}
	_, _, ok := d.Languages.Resolve(source, target)
	return ok
}

// Stored rows retain unrelated options, including those of unknown providers.
func (d ServiceDefinition) NormalizeOptions(o *ServiceOptions) {
	d.copyOptions(o, o)
}

// Only options owned by this provider may reach a request.
func (d ServiceDefinition) EffectiveOptions(o ServiceOptions) ServiceOptions {
	var out ServiceOptions
	d.copyOptions(&out, &o)
	return out
}

func (d ServiceDefinition) copyOptions(dst, src *ServiceOptions) {
	if d.Provider == plugin.Provider {
		dst.Plugin = src.Plugin
	}
	if d.Address.Resolve != nil {
		dst.BaseURL = cmp.Or(strings.TrimSpace(src.BaseURL), d.Defaults.BaseURL)
	}
	if d.Model {
		dst.Model = cmp.Or(strings.TrimSpace(src.Model), d.Defaults.Model)
	}
	if len(d.Selects) != 0 {
		defaults := d.Defaults
		for _, field := range d.Selects {
			*field.Bind(dst) = field.Value(src, &defaults)
		}
	}
	if d.Port {
		dst.Port = src.Port
		if dst.Port < 0 || dst.Port > 65535 {
			dst.Port = 0
		}
	}
}

func (d ServiceDefinition) Resettable() bool {
	return d.Provider == plugin.Provider || d.HasAccountSettings() || d.Port || d.Model
}

func (d ServiceDefinition) HasAccountSettings() bool {
	return len(d.Credentials) != 0 || d.Address.Resolve != nil
}
