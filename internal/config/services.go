package config

import (
	"cmp"
	"crypto/rand"
	"net/url"
	"slices"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/providers"
	"sotto/internal/providers/openai"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type CredentialField = service.CredentialField
type CredentialFields = service.CredentialFields
type ServiceDefinition = service.ServiceDefinition

// The catalog retains metadata only. Clients and request state belong to a run.
var translationDefinitions = func() []ServiceDefinition {
	var defs []ServiceDefinition
	for _, impl := range providers.Translations(nil) {
		d := impl.Definition()
		d.Provider = d.ProviderID()
		defs = append(defs, d)
	}
	return defs
}()

func RepeatableServices() []ServiceDefinition {
	var defs []ServiceDefinition
	for _, d := range translationDefinitions {
		if d.InstancePrefix != "" {
			defs = append(defs, TranslationDefinition(d.ID))
		}
	}
	for _, p := range plugin.Installed("translate") {
		defs = append(defs, pluginDefinition(p))
	}
	return defs
}

func NewInstanceID(id string) string {
	d := translationDefinition(id)
	if d.InstancePrefix == "" {
		return ""
	}
	return d.InstancePrefix + rand.Text()
}

func IsServiceInstance(id string) bool {
	d := translationDefinition(id)
	return d.InstancePrefix != "" && id != d.ID
}

var builtinServiceOrder = func() []string {
	var ids []string
	for _, d := range translationDefinitions {
		ids = append(ids, d.ID)
	}
	return ids
}()

// TranslationDefinition binds credentials to the instance, not the provider.
func TranslationDefinition(id string) ServiceDefinition {
	return TranslationDefinitionAt(id, "")
}

// TranslationDefinitionAt resolves credential requirements for the draft destination.
func TranslationDefinitionAt(id, baseURL string) ServiceDefinition {
	d := translationDefinitionAt(id, baseURL)
	d.Credentials = d.Credentials.Bind(id)
	d.Selects = d.Selects.Clone()
	return d
}

func translationDefinitionAt(id, baseURL string) ServiceDefinition {
	d := translationDefinition(id)
	if baseURL != "" && d.Provider == compatibleProvider && openai.LocalEndpoint(strings.TrimSpace(baseURL)) {
		// The catalog is shared by local and remote instances.
		d.Credentials = slices.Clone(d.Credentials)
		for i, field := range d.Credentials {
			if field.Name == "key" {
				d.Credentials[i].Optional = true
				d.Credentials[i].Placeholder = "仅在本机服务需要认证时填写"
			}
		}
	}
	return d
}

// Only identity resolution understands legacy ID prefixes. Protocols and
// scheduling use the provider declared on the validated row.
func translationDefinition(id string) ServiceDefinition {
	for i := range translationDefinitions {
		entry := &translationDefinitions[i]
		if id == entry.ID {
			return *entry
		}
		prefix := entry.InstancePrefix
		if prefix == "" || id == prefix || !strings.HasPrefix(id, prefix) {
			continue
		}
		d := *entry
		d.Name = d.InstanceName
		d.Defaults.BaseURL = ""
		d.Address.Required = d.Address.Resolve != nil
		d.Address.Help = d.InstanceHelp
		return d
	}
	if p := plugin.Lookup(id); p != nil && p.Has("translate") {
		return pluginDefinition(p)
	}
	return ServiceDefinition{}
}

// Definition keeps provider-local field names for a validated instance.
// TranslationDefinition supplies the keyring names used by the settings editor.
func (s Service) Definition() ServiceDefinition {
	d := translationDefinitionAt(s.ID, s.BaseURL)
	if d.Provider != s.Provider {
		return ServiceDefinition{}
	}
	d.Credentials = slices.Clone(d.Credentials)
	d.Selects = d.Selects.Clone()
	return d
}

func (s Service) CredentialName(field string) string { return service.CredentialName(s.ID, field) }

func defaultService(id string) Service {
	d := translationDefinition(id)
	provider := d.Provider
	if provider == "" {
		provider = id
	}
	return Service{ID: id, Provider: provider, ServiceOptions: d.Defaults}
}

func (s Service) ResolveEndpoint() (*url.URL, error) {
	d := translationDefinition(s.ID)
	if d.Address.Resolve == nil {
		return nil, nil
	}
	raw := strings.TrimSpace(s.BaseURL)
	u, err := d.Address.Resolve(cmp.Or(raw, d.Defaults.BaseURL))
	if err == nil && d.Address.Required && raw == "" {
		return nil, usermessage.New("缺少服务地址")
	}
	return u, err
}

func (s Service) ValidateEndpoint() error {
	if s.Provider == plugin.Provider {
		p := s.Plugin.Package("translate")
		if p == nil || !s.Plugin.Valid(s.ID) {
			return errPlugin
		}
		return p.Validate(s.Plugin.Data().Values)
	}
	_, err := s.ResolveEndpoint()
	return err
}

// A portable record must carry its destination explicitly before normalization.
// An untouched built-in with a required address is only an empty template.
func (s Service) validatePortableOptions() error {
	if s.Provider == plugin.Provider {
		return nil
	}
	d := translationDefinition(s.ID)
	if d.Defaults.BaseURL != "" && strings.TrimSpace(s.BaseURL) == "" {
		return usermessage.New("缺少服务地址")
	}
	if d.Address.Required && s.Unconfigured() {
		return nil
	}
	return s.ValidateEndpoint()
}

// Preview only the host of a custom automatic destination, never the URL.
func (s Service) CustomHost() string {
	d := translationDefinition(s.ID)
	if d.Address.Resolve == nil || strings.TrimRight(strings.TrimSpace(s.BaseURL), "/") == d.Defaults.BaseURL {
		return ""
	}
	u, err := s.ResolveEndpoint()
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// AccountStatus is derived from the local catalog and an account's own
// credentials. A missing package cannot tell us which fields are required.
type AccountStatus uint8

const (
	AccountIncomplete AccountStatus = iota
	AccountComplete
	AccountPluginMissing
)

func (s Service) AccountStatus(get func(string) string) AccountStatus {
	if !s.Supported() {
		if s.Provider == plugin.Provider {
			return AccountPluginMissing
		}
		return AccountIncomplete
	}
	if s.ValidateEndpoint() != nil {
		return AccountIncomplete
	}
	return credentialStatus(s.ID, translationDefinitionAt(s.ID, s.BaseURL).Credentials, get)
}

func credentialStatus(id string, fields CredentialFields, get func(string) string) AccountStatus {
	value := func(field string) string {
		if get == nil {
			return ""
		}
		return get(service.CredentialName(id, field))
	}
	if fields.Complete(value) {
		return AccountComplete
	}
	return AccountIncomplete
}

// Complete checks the connection independently of activation and prompt mode.
func (s Service) Complete(get func(string) string) bool {
	return s.AccountStatus(get) == AccountComplete
}
