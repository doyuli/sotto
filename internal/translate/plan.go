package translate

import (
	"context"
	"errors"

	"sotto/internal/config"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/providers"
	plugins "sotto/internal/providers/plugin"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// Plan partitions a request in settings order before any credential lookup.
// Explicit runs keep their rejected row so it can explain the failure.
type Plan struct {
	request  Request
	Running  []Instance
	Manual   []string
	Skipped  []string
	rejected bool // The explicitly selected service cannot translate this pair.
}

func NewPlan(settings config.ServiceSettings, library *mdict.Library, req Request) Plan {
	return buildPlan(translators(settings, library), settings, req)
}

// Only the default dispatcher and connection probes opt in to installed plugins.
func translators(settings config.ServiceSettings, library *mdict.Library) []service.Translator {
	all := providers.Translations(library)
	for i := range settings {
		if settings[i].Provider == plugin.Provider {
			return append(all, plugins.Translator{})
		}
	}
	return all
}

func buildPlan(all []service.Translator, settings config.ServiceSettings, req Request) Plan {
	p := Plan{request: req}
	p.Running = instances(all, settings, func(item config.Service) bool {
		if !item.RunsFor(req.OnlyService) {
			if item.Enabled && req.OnlyService == "" {
				p.Manual = append(p.Manual, item.ID)
			}
			return false
		}
		if req.TranslationErr != nil || item.Prompt.Mode != config.Translate {
			return true
		}
		if item.Definition().CanTranslate(req.SourceLang, req.TargetLang) {
			return true
		}
		if req.OnlyService != "" {
			p.rejected = true
			return true
		}
		p.Skipped = append(p.Skipped, item.ID)
		return false
	})
	return p
}

func (p Plan) IDs() []string {
	var ids []string
	for _, i := range p.Running {
		ids = append(ids, i.ID)
	}
	return ids
}

func (p Plan) CredentialNames() []string {
	if p.rejected {
		return nil
	}
	return keys.ForServices(p.IDs()...)
}

func (p Plan) Run(ctx context.Context, cfg config.Settings, k KeyStore, emit func(Result)) {
	if ctx.Err() != nil {
		return
	}
	if p.rejected {
		emit(Result{Service: p.request.OnlyService, Err: UserMessage(service.ErrUnsupportedDirection), UnsupportedDirection: true})
		return
	}
	runInstances(ctx, p.Running, cfg, k, p.request, emit)
}

// NextMinimal selects a single candidate without inspecting later accounts' secrets.
// Only failures for services still in this plan explain an exhausted run.
func (p Plan) NextMinimal(settings config.ServiceSettings, tried map[string]error) (*Instance, error) {
	unsupported, incomplete := len(p.Skipped) > 0, false
	var discoveryErr error
	for _, candidate := range p.Running {
		item := settings.Find(candidate.ID)
		if item == nil || item.ID == "dictionary" || item.Prompt.Mode != config.Translate {
			continue
		}
		if item.ValidateEndpoint() != nil {
			incomplete = true
			continue
		}
		reason, attempted := tried[candidate.ID]
		if !attempted {
			return &candidate, nil
		}
		switch {
		case errors.Is(reason, service.ErrUnsupportedDirection):
			unsupported = true
		case errors.Is(reason, service.ErrNotConfigured):
			incomplete = true
		case reason != nil:
			discoveryErr = reason
		}
	}
	switch {
	case discoveryErr != nil:
		return nil, discoveryErr
	case incomplete:
		return nil, usermessage.New("没有可用的翻译服务，请检查服务配置")
	case unsupported:
		return nil, usermessage.New(NoSupportedDirection)
	default:
		return nil, nil
	}
}
