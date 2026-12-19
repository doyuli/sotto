package translate

import (
	"context"
	"fmt"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/providers"
	"sotto/internal/providers/magpie"
	"sotto/internal/service"
)

// KeyStore reads service credentials, by the names in internal/keys.
type KeyStore interface {
	Get(name string) string
}

var ErrNotConfigured = service.ErrNotConfigured

// Instance pairs an installed row with the implementation of its declared provider.
// It never retains credentials or a settings snapshot.
type Instance struct {
	ID       string
	provider service.Translator
}

// Run restricts a single-result surface to the chosen row, even when
// other enabled rows share this protocol.
func (i Instance) Run(ctx context.Context, cfg config.Settings, k KeyStore, req Request, emit func(Result)) {
	req.OnlyService = i.ID
	RunWith(ctx, []service.Translator{i.provider}, cfg, k, req, emit)
}

// PrepareMagpie skips discovery for ordinary services. Minimal mode needs
// a working local gateway before committing to Magpie as its only result.
// Keep this result for the rest of the request, including all chunks.
func (i *Instance) PrepareMagpie(ctx context.Context, settings config.ServiceSettings) error {
	if m, ok := i.provider.(magpie.Provider); ok {
		resolved, err := m.Connect(ctx, settings.MagpieOptions())
		if err != nil {
			return err
		}
		i.provider = resolved
	}
	return nil
}

// Resolve by provider only after checking the instance owns that namespace.
func instances(all []service.Translator, services config.ServiceSettings, include func(config.Service) bool) []Instance {
	byProvider := make(map[string]service.Translator, len(all))
	for _, p := range all {
		d := p.Definition()
		byProvider[d.ProviderID()] = p
	}
	var out []Instance
	for _, s := range services {
		if p := byProvider[s.Provider]; p != nil && s.Supported() && include(s) {
			out = append(out, Instance{ID: s.ID, provider: p})
		}
	}
	return out
}

// Scope the snapshot once before streaming or splitting a request. A provider
// receives local field names and cannot look up a different account.
func connection(cfg config.Settings, id string, k KeyStore) service.Connection {
	s := cfg.Services.Find(id)
	d := s.Definition()
	prompt := cfg.Services.PromptFor(id)
	conn := service.Connection{InstanceID: id, Name: s.DisplayName(), Mode: prompt.Mode, Instructions: *prompt.ActiveText()}
	if prompt.Mode == config.Translate {
		conn.Instructions = cfg.TranslationInstructionsFor(id)
	}
	conn.ServiceOptions = d.EffectiveOptions(s.ServiceOptions)
	if k != nil {
		conn.Credentials = d.Credentials.Scope(func(field string) string { return k.Get(s.CredentialName(field)) })
	}
	return conn
}

func prepareConnection(cfg config.Settings, id string, k KeyStore) (service.Connection, error) {
	if err := credentialError(k, id); err != nil {
		return service.Connection{}, err
	}
	s := cfg.Services.Find(id)
	if s == nil || !s.Supported() {
		return service.Connection{}, ErrNotConfigured
	}
	if err := s.ValidateEndpoint(); err != nil {
		if s.BaseURL == "" {
			return service.Connection{}, ErrNotConfigured
		}
		return service.Connection{}, err
	}
	conn := connection(cfg, id, k)
	if !s.Definition().Credentials.Complete(conn.Credentials.Get) {
		return service.Connection{}, ErrNotConfigured
	}
	if err := s.ValidatePrompt(); err != nil {
		return service.Connection{}, err
	}
	return conn, nil
}

// Configured includes services the user can turn on with the current credentials.
func Configured(cfg config.Settings, k KeyStore) []string {
	out := []string{}
	for _, item := range cfg.Services {
		if available(item, k) {
			out = append(out, item.ID)
		}
	}
	return out
}

// EnabledProviders lists translation candidates for the minimal overlay in card order.
func EnabledProviders(settings config.ServiceSettings) []Instance {
	return instances(providers.Translations(nil), settings, func(s config.Service) bool {
		// Minimal mode has only one result. Skip incomplete relays before
		// touching their credentials and leave diagnostics to the bubble.
		return s.RunsFor("") && s.ID != "dictionary" && s.Prompt.Mode == config.Translate && s.ValidateEndpoint() == nil
	})
}

// Test runs a fixed translation probe, including for disabled services.
func Test(ctx context.Context, name string, cfg config.Settings, k KeyStore) error {
	targets := instances(providers.Translations(nil), cfg.Services, func(s config.Service) bool { return s.ID == name })
	if len(targets) == 0 {
		return fmt.Errorf("未知的翻译服务")
	}
	conn, err := prepareConnection(cfg, name, k)
	if err != nil {
		return err
	}
	probe := service.Request{Text: "Hello world", SourceLang: "en", TargetLang: "zh-HANS"}
	if name == "dictionary" {
		probe.Text = "hello"
	}
	provider := targets[0].provider
	if gateway, ok := provider.(magpie.Provider); ok {
		_, err = gateway.Stream(ctx, probe, conn, nil)
	} else {
		_, err = provider.Translate(ctx, probe, conn)
	}
	return err
}

// runTranslators matches configured entries to available implementations.
func runTranslators(all []service.Translator, services config.ServiceSettings, only string) []Instance {
	return instances(all, services, func(s config.Service) bool { return s.RunsFor(only) })
}

func credentialError(k KeyStore, service string) error {
	names := keys.ForServices(service)
	if reader, ok := k.(interface{ Err(...string) error }); ok && len(names) != 0 {
		return reader.Err(names...)
	}
	return nil
}

// Available uses the same account rules for settings, probes and requests.
func Available(id string, k KeyStore, cfg config.Settings) bool {
	item := cfg.Services.Find(id)
	return item != nil && available(*item, k)
}

func available(item config.Service, k KeyStore) bool {
	var get func(string) string
	if k != nil {
		get = k.Get
	}
	return item.Complete(get)
}
