package settings

import (
	"context"

	"sotto/internal/config"
	"sotto/internal/providers/magpie"
	"sotto/internal/service"
)

type magpieStatus struct {
	cancel        context.CancelFunc
	requestedPort int
	gateway       magpie.Gateway
	err           string
}

func (v *View) cancelMagpieLocked() {
	if v.magpie.cancel != nil {
		v.magpie.cancel()
		v.magpie.cancel = nil
	}
}

func (v *View) refreshMagpieAsync() {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refreshMagpieLocked()
}

// Magpie may have started since the settings window opened.
func (v *View) ensureMagpieLocked() {
	if v.magpie.gateway.Port == 0 || v.magpie.err != "" {
		v.refreshMagpieLocked()
	}
}

func (v *View) refreshMagpieLocked() {
	port := v.settings.Services.MagpieOptions().Port
	if v.disposed || !v.windowAttached || v.actions.DiscoverMagpie == nil ||
		(v.magpie.cancel != nil && v.magpie.requestedPort == port) {
		return
	}
	v.cancelMagpieLocked()
	if v.magpie.requestedPort != port {
		v.magpie = magpieStatus{requestedPort: port}
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.magpie.cancel = cancel

	go func() {
		defer cancel()
		gateway, err := v.actions.DiscoverMagpie(ctx, port)
		v.mu.Lock()
		if ctx.Err() != nil || v.disposed {
			v.mu.Unlock()
			return
		}
		// A transient catalog error on the same verified gateway should not
		// discard suggestions or interrupt an edit in the compatible form.
		if err != nil && gateway.Port != 0 && gateway.Port == v.magpie.gateway.Port {
			gateway = v.magpie.gateway
		}
		v.magpie = magpieStatus{requestedPort: port, gateway: gateway, err: service.UserMessage(err)}
		v.mu.Unlock()
		v.notify()
	}()
}

func (s magpieStatus) readiness(options magpie.Options) serviceReadiness {
	switch {
	case s.requestedPort != options.Port:
		return serviceReadiness{checking: true}
	case s.err != "":
		// Keep the repair form open during a retry.
		return serviceReadiness{problem: s.err}
	case s.cancel != nil && s.gateway.Port == 0:
		return serviceReadiness{checking: true}
	case s.gateway.Port == 0:
		return serviceReadiness{problem: "请先启动 Magpie"}
	}
	model, err := s.gateway.SelectModel(options.Model)
	if err != nil {
		return serviceReadiness{problem: err.Error()}
	}
	return serviceReadiness{ready: true, model: model, port: s.gateway.Port}
}

func hasMagpieSettings(services config.ServiceSettings) bool {
	return services.MagpieOptions() != (magpie.Options{}) || services.PromptFor("magpie") != (config.PromptSettings{})
}

func (v *View) needsMagpieSetupLocked() bool {
	// A failed refresh must leave the current editor and unsaved drafts reachable.
	_, dirty := v.serviceDrafts["magpie"]
	services := v.settings.Services
	return !dirty && v.selectedService != "magpie" && v.magpie.gateway.Port == 0 &&
		!services.IsEnabled("magpie") && !hasMagpieSettings(services)
}

type gatewayState struct {
	requested, port int
	reading         bool
	problem         string
	models          []string
}

func (v *View) gatewayLocked() gatewayState {
	m := v.magpie
	return gatewayState{m.requestedPort, m.gateway.Port, m.cancel != nil, m.err, m.gateway.Models}
}
