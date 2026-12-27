package app

import (
	"fmt"
	"slices"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/usermessage"
)

// A restore decision always covers the service and all its credential fields.
type serviceMerge struct {
	local           keys.Snapshot
	incoming        map[string]string
	confirmed       *serviceConflicts
	writes          map[string]string
	conflicts       []string
	pending         []string
	missingPlugin   int
	added, replaced int
}

func (m *serviceMerge) get(name string) string { return m.incoming[name] }

func (m *serviceMerge) take(id string, names []string, exists, same bool, local, incoming config.AccountStatus) bool {
	for _, k := range names {
		same = same && m.local.Get(k) == m.get(k)
	}
	// Only a complete account wins automatically. A missing plugin can
	// still have saved credentials worth keeping over an incomplete draft.
	localComplete, incomingComplete := local == config.AccountComplete, incoming == config.AccountComplete
	switch {
	case !exists:
		m.added++
	case same:
		return true
	case localComplete && !incomingComplete:
		return false
	case localComplete == incomingComplete:
		if m.confirmed == nil {
			m.conflicts = append(m.conflicts, id)
			return false
		}
		if !m.confirmed.replace {
			return false
		}
	}
	if exists {
		m.replaced++
	}
	// A missing field must also replace the old value, even for a detached ID.
	for _, k := range names {
		if m.local.Get(k) != m.get(k) {
			m.writes[k] = m.get(k)
		}
	}
	return true
}

func (m *serviceMerge) translations(local, incoming config.Settings) config.ServiceSettings {
	result := make(config.ServiceSettings, 0, len(incoming.Services))
	for _, s := range incoming.Services {
		old := local.Services.Find(s.ID)
		names := keys.ForTranslation(s)
		if old != nil && old.Plugin.Data().Secrets != s.Plugin.Data().Secrets {
			names = append(names, old.PluginKeys()...)
		}
		hasIncoming := slices.ContainsFunc(names, func(k string) bool { return m.get(k) != "" })
		account := config.TranslationDefinition(s.ID).HasAccountSettings()
		// A detached credential cannot supply a missing destination. Attaching
		// it to an empty template would make the next recovery point invalid.
		if account && s.Unconfigured() && (!hasIncoming || s.ValidateEndpoint() != nil) {
			if old != nil {
				s = *old
			}
			result = append(result, s)
			continue
		}
		status := s.AccountStatus(m.get)
		if status == config.AccountIncomplete && s.Supported() {
			s.Enabled = false
			s.HasAccount = true
		} else if hasIncoming && s.Unconfigured() {
			s.HasAccount = true
		}
		exists := old != nil && (!account || !old.Unconfigured() || slices.ContainsFunc(names, func(k string) bool { return m.local.Get(k) != "" }))
		var localStatus config.AccountStatus
		same := false
		if exists {
			localStatus = old.AccountStatus(m.local.Get)
			before := *old
			// Only an activation change on an otherwise identical account is automatic.
			before.Enabled = s.Enabled
			before.HasAccount = s.HasAccount
			same = before == s
		}
		if !m.take(s.ID, names, exists, same, localStatus, status) {
			s = *old
			status = localStatus
		}
		if status == config.AccountPluginMissing {
			m.missingPlugin++
		} else if status == config.AccountIncomplete && s.Supported() {
			m.pending = append(m.pending, s.DisplayName())
		}
		result = append(result, s)
	}
	for _, s := range local.Services {
		if incoming.Services.Find(s.ID) == nil {
			result = append(result, s)
		}
	}
	return result
}

// OCR and speech have one selected engine. Restore each account as a unit,
// then check the selected destination against the credentials that will remain.
type engineService[T any] interface {
	ServiceID() string
	Equal(T) bool
	SameEndpoint(T) bool
	PluginKeys() []string
	AccountStatus(func(string) string) config.AccountStatus
	Supported() bool
	DisplayName() string
}

type engineChoice struct {
	previous, requested string
	selected            bool
	fallback, label     string
}

func mergeEngineServices[T engineService[T]](m *serviceMerge, local, incoming []T, choice engineChoice, keysFor func(T) []string) (string, []T) {
	engine := choice.requested
	remaining := make(map[string]T, len(local))
	for _, s := range local {
		remaining[s.ServiceID()] = s
	}
	previous, wasOnline := remaining[choice.previous]
	var result []T
	for _, s := range incoming {
		id := s.ServiceID()
		old, exists := remaining[id]
		delete(remaining, id)
		status := s.AccountStatus(m.get)
		var localStatus config.AccountStatus
		names := keysFor(s)
		if exists {
			localStatus = old.AccountStatus(m.local.Get)
			for _, name := range old.PluginKeys() {
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
		if !m.take(id, names, exists, old.Equal(s), localStatus, status) {
			if engine == id && !old.SameEndpoint(s) {
				engine = choice.previous
				choice.selected = false
			}
			s, status = old, localStatus
		}
		if status == config.AccountPluginMissing {
			m.missingPlugin++
		} else if status == config.AccountIncomplete && s.Supported() {
			m.pending = append(m.pending, choice.label+" · "+s.DisplayName())
		}
		result = append(result, s)
	}
	for _, s := range local {
		if _, ok := remaining[s.ServiceID()]; ok {
			result = append(result, s)
		}
	}
	// A list-only restore cannot authorize sending images or text to a new endpoint.
	idx := slices.IndexFunc(result, func(s T) bool { return s.ServiceID() == engine })
	if idx < 0 {
		return engine, result
	}
	active := result[idx]
	get := func(name string) string {
		if v, ok := m.writes[name]; ok {
			return v
		}
		return m.local.Get(name)
	}
	if active.AccountStatus(get) != config.AccountComplete || (!choice.selected && (!wasOnline || !previous.SameEndpoint(active))) {
		engine = choice.fallback
	}
	return engine, result
}

func (m *serviceMerge) ocr(local, incoming config.OCRSettings, selected bool) config.OCRSettings {
	incoming.Engine, incoming.Services = mergeEngineServices(m, local.Services, incoming.Services, engineChoice{
		previous: local.Engine, requested: incoming.Engine, selected: selected,
		fallback: config.Default().OCR.Engine, label: "文字识别",
	}, keys.ForOCR)
	return incoming
}

func (m *serviceMerge) speech(local, incoming config.SpeechSettings, selected bool) config.SpeechSettings {
	incoming.Engine, incoming.Services = mergeEngineServices(m, local.Services, incoming.Services, engineChoice{
		previous: local.Engine, requested: incoming.Engine, selected: selected,
		fallback: config.SystemSpeech, label: "语音合成",
	}, keys.ForSpeech)
	return incoming
}

// Manual exports can omit the affected section and retry.
func backupReadError(cfg config.Settings, stored keys.Snapshot, err error) error {
	for _, s := range cfg.Services {
		if names := keys.ForTranslation(s); len(names) > 0 && stored.Err(names...) != nil {
			return usermessage.Explain(err, fmt.Sprintf("无法读取「%s」的凭证，请稍后重试，或取消勾选翻译服务", s.DisplayName()))
		}
	}
	for _, s := range cfg.OCR.Services {
		if names := keys.ForOCR(s); len(names) > 0 && stored.Err(names...) != nil {
			return usermessage.Explain(err, fmt.Sprintf("无法读取「%s」的凭证，请稍后重试，或取消勾选文字识别", s.DisplayName()))
		}
	}
	for _, s := range cfg.Speech.Services {
		if names := keys.ForSpeech(s); len(names) > 0 && stored.Err(names...) != nil {
			return usermessage.Explain(err, fmt.Sprintf("无法读取「%s」的凭证，请稍后重试，或取消勾选语音合成", s.DisplayName()))
		}
	}
	return usermessage.Explain(err, "无法读取系统凭证，请稍后重试")
}

func countIncompleteAccounts(cfg config.Settings, scope config.BackupScope, values map[string]string) int {
	get := func(name string) string { return values[name] }
	missing := 0
	if scope.Has(config.BackupServices) {
		for _, s := range cfg.Services {
			group := keys.ForTranslation(s)
			if s.Unconfigured() && !slices.ContainsFunc(group, func(k string) bool { return values[k] != "" }) {
				continue
			}
			if s.Supported() && !s.Complete(get) {
				missing++
			}
		}
	}
	if scope.Has(config.BackupOCR) {
		for _, s := range cfg.OCR.Services {
			if s.Supported() && !s.Complete(get) {
				missing++
			}
		}
	}
	if scope.Has(config.BackupSpeech) {
		for _, s := range cfg.Speech.Services {
			if s.Supported() && s.AccountStatus(get) != config.AccountComplete {
				missing++
			}
		}
	}
	return missing
}
