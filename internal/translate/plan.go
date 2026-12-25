package translate

import (
	"context"
	"errors"

	"sotto/internal/config"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/keys"
	"sotto/internal/providers"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// Plan partitions a request in settings order before any credential lookup.
// Explicit runs keep their rejected row so it can explain the failure.
type Plan struct {
	request    Request
	Running    []Instance
	Manual     []string
	Skipped    []string
	incomplete bool
}

func NewPlan(settings config.ServiceSettings, library *mdict.Library, req Request) Plan {
	return buildPlan(providers.Translations(library), settings, req)
}

func buildPlan(all []service.Translator, settings config.ServiceSettings, req Request) Plan {
	p := Plan{request: req}
	candidates := instances(all, settings, func(item config.Service) bool {
		if !item.Enabled {
			return false
		}
		if !item.RunsFor(req.OnlyService) {
			if req.OnlyService == "" && !req.TranslationOnly {
				p.Manual = append(p.Manual, item.ID)
			}
			return false
		}
		if req.TranslationOnly {
			if item.ID == "dictionary" || item.Prompt.Mode != config.Translate {
				return false
			}
			if item.ValidateEndpoint() != nil {
				p.incomplete = true
				return false
			}
		}
		return true
	})
	for _, i := range candidates {
		filter := i.provider.Definition().Direction
		if filter != nil && req.TranslationErr == nil && settings.PromptFor(i.ID).Mode == config.Translate {
			i.direction = filter(req.protocol(req.Text))
		}
		if i.direction == service.DirectionUnsupported && req.OnlyService == "" {
			p.Skipped = append(p.Skipped, i.ID)
			continue
		}
		p.Running = append(p.Running, i)
	}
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
	var ids []string
	for _, i := range p.Running {
		if i.direction != service.DirectionUnsupported {
			ids = append(ids, i.ID)
		}
	}
	return keys.ForServices(ids...)
}

func (p Plan) Run(ctx context.Context, cfg config.Settings, k KeyStore, emit func(Result)) {
	runInstances(ctx, p.Running, cfg, k, p.request, emit)
}

// Next selects a single candidate without inspecting later accounts' secrets.
// Only failures for services still in this plan explain an exhausted run.
func (p Plan) Next(tried map[string]error) (*Instance, error) {
	unsupported, incomplete := len(p.Skipped) > 0, p.incomplete
	var discoveryErr error
	for _, candidate := range p.Running {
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
