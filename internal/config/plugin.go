package config

import (
	"crypto/rand"
	"slices"
	"strings"

	"sotto/internal/plugin"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// An explicit edit can change a plugin's settings while keeping its package
// and secret fields. Backup merges still compare the entire binding.
func sameCredentialBinding(a, b plugin.Binding) bool {
	left, right := a.Data(), b.Data()
	left.Values, right.Values = "", ""
	return left == right
}

func PluginCredentials(p *plugin.Package) CredentialFields {
	var fields CredentialFields
	for _, k := range p.SecretFields() {
		f := p.Settings[k]
		fields = append(fields, CredentialField{Name: k, Label: f.Label, Placeholder: f.Placeholder, Help: f.Description, Optional: !f.Required})
	}
	return fields
}

func pluginDefinition(p *plugin.Package) ServiceDefinition {
	prefix := p.Prefix()
	return ServiceDefinition{
		ID: prefix, Name: p.Name, Provider: plugin.Provider,
		InstanceName: p.Name, InstancePrefix: prefix, InstanceHint: "插件 · " + p.Version,
		Description: "插件 · " + p.Name + " " + p.Version, Credentials: PluginCredentials(p),
	}
}

func NewPluginOCR(p *plugin.Package) OCRService {
	s := OCRService{ID: "ocr-" + p.Prefix() + rand.Text(), Provider: plugin.Provider}
	s.Plugin = p.Bind("")
	return s
}

func (s Service) PluginMissing() bool { return s.Provider == plugin.Provider && !s.Supported() }

func pluginKeys(id string, b plugin.Binding) []string {
	var keys []string
	for _, k := range strings.Fields(b.Data().Secrets) {
		keys = append(keys, service.CredentialName(id, k))
	}
	return keys
}

func (s Service) PluginKeys() []string {
	if s.Provider == plugin.Provider && s.Plugin.Valid(s.ID) {
		return pluginKeys(s.ID, s.Plugin)
	}
	return nil
}

func (s OCRService) PluginKeys() []string {
	id, ok := strings.CutPrefix(s.ID, "ocr-")
	if ok && s.Provider == plugin.Provider && s.Plugin.Valid(id) {
		return pluginKeys(s.ID, s.Plugin)
	}
	return nil
}

func (cfg Settings) PluginInstallation(prefix string) plugin.Installation {
	for _, g := range cfg.Plugins {
		if g.Prefix() == prefix {
			return g
		}
	}
	return plugin.Installation{}
}

// Relink only after explicit confirmation, including for a restored account.
// Report keys absent from the new schema so the same transaction deletes them.
func (cfg *Settings) ChangePlugin(prefix string, p *plugin.Package, network string) map[string]string {
	cfg.Plugins = slices.DeleteFunc(cfg.Plugins, func(g plugin.Installation) bool { return g.Prefix() == prefix })
	if p != nil {
		cfg.Plugins = append(cfg.Plugins, plugin.Installation{Metadata: p.Metadata(), Network: network})
	}
	removed := map[string]string{}
	// Keep an unavailable capability's original binding intact. A later
	// version may bring it back with its own configuration and secrets.
	relink := func(id, capability string, b *plugin.Binding) bool {
		if p != nil && !p.Has(capability) {
			return false
		}
		for _, k := range pluginKeys(id, *b) {
			removed[k] = ""
		}
		if p == nil {
			return false
		}
		*b = p.Bind(b.Data().Values)
		for _, k := range pluginKeys(id, *b) {
			delete(removed, k)
		}
		return true
	}
	var hasTranslation, hasOCR, hasSpeech bool
	for i := range cfg.Services {
		s := &cfg.Services[i]
		if s.Provider != plugin.Provider || s.Plugin.Prefix() != prefix {
			continue
		}
		hasTranslation = true
		if !relink(s.ID, "translate", &s.Plugin) || p.Validate(s.Plugin.Data().Values) != nil {
			s.Enabled = false
		}
	}
	for i := range cfg.OCR.Services {
		s := &cfg.OCR.Services[i]
		if s.Provider != plugin.Provider || s.Plugin.Prefix() != prefix {
			continue
		}
		hasOCR = true
		linked := relink(s.ID, "ocr", &s.Plugin)
		if cfg.OCR.Engine == s.ID && (!linked || p.Validate(s.Plugin.Data().Values) != nil) {
			cfg.OCR.Engine = Default().OCR.Engine
		}
	}
	for i := range cfg.Speech.Services {
		s := &cfg.Speech.Services[i]
		if s.Provider != plugin.Provider || s.Plugin.Prefix() != prefix {
			continue
		}
		hasSpeech = true
		if linked := relink(s.ID, "tts", &s.Plugin); cfg.Speech.Engine == s.ID && (!linked || p.Validate(s.Plugin.Data().Values) != nil) {
			cfg.Speech.Engine = SystemSpeech
		}
	}
	if p == nil {
		cfg.Speech.Services = slices.DeleteFunc(cfg.Speech.Services, func(s SpeechService) bool { return s.Provider == plugin.Provider && s.Plugin.Prefix() == prefix })
		cfg.Services = slices.DeleteFunc(cfg.Services, func(s Service) bool { return s.Provider == plugin.Provider && s.Plugin.Prefix() == prefix })
		cfg.OCR.Services = slices.DeleteFunc(cfg.OCR.Services, func(s OCRService) bool { return s.Provider == plugin.Provider && s.Plugin.Prefix() == prefix })
	} else {
		if !hasTranslation && p.Has("translate") {
			cfg.Services = append(cfg.Services, Service{ID: prefix + rand.Text(), Provider: plugin.Provider, ServiceOptions: ServiceOptions{Plugin: p.Bind("")}})
		}
		if !hasSpeech && p.Has("tts") {
			cfg.Speech.Services = append(cfg.Speech.Services, NewPluginSpeech(p))
		}
		if !hasOCR && p.Has("ocr") {
			cfg.OCR.Services = append(cfg.OCR.Services, NewPluginOCR(p))
		}
	}
	return removed
}

var errPlugin = usermessage.New("插件未安装或已更改，请在插件页重新导入")

// Stored configuration can be decoded before the local catalog is available.
func (cfg *Settings) FallbackMissingOCR(portableSelection bool) {
	s, ok := cfg.OCR.Find(cfg.OCR.Engine)
	if !ok || s.Provider != plugin.Provider {
		return
	}
	// A portable selection cannot grant access to a network service. An
	// explicitly offline plugin can still handle an image without a grant URL.
	p := s.Plugin.Package("ocr")
	if p == nil || s.Validate() != nil || (portableSelection && len(p.Permissions.Network) > 0 && !p.NetworkAllowed()) {
		cfg.OCR.Engine = Default().OCR.Engine
	}
}

func (cfg *Settings) FallbackMissingSpeech(portable bool) {
	s, ok := cfg.Speech.Find(cfg.Speech.Engine)
	if !ok || s.Provider != plugin.Provider {
		return
	}
	p := s.Plugin.Package("tts")
	if p == nil || s.Validate() != nil || portable && len(p.Permissions.Network) > 0 && !p.NetworkAllowed() {
		cfg.Speech.Engine = SystemSpeech
	}
}
