package service

import (
	"cmp"
	"net/url"
	"strings"
)

type ServiceOptions struct {
	BaseURL string `json:"baseURL,omitempty"`
	Model   string `json:"model,omitempty"`
	Port    int    `json:"port,omitzero"`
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

// EffectiveOptions applies only the defaults and controls this provider owns.
func (d ServiceDefinition) EffectiveOptions(o ServiceOptions) ServiceOptions {
	var out ServiceOptions
	if d.Address.Resolve != nil {
		out.BaseURL = cmp.Or(strings.TrimSpace(o.BaseURL), d.Defaults.BaseURL)
	}
	if d.Model {
		out.Model = cmp.Or(strings.TrimSpace(o.Model), d.Defaults.Model)
	}
	if d.Port && o.Port >= 0 && o.Port <= 65535 {
		out.Port = o.Port
	}
	return out
}

func (d ServiceDefinition) Resettable() bool {
	return d.HasAccountSettings() || d.Port || d.Model
}

func (d ServiceDefinition) HasAccountSettings() bool {
	return len(d.Credentials) != 0 || d.Address.Resolve != nil
}
