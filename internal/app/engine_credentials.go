package app

import (
	"slices"

	"sotto/internal/service"
	"sotto/internal/ui/settings"
	"sotto/internal/usermessage"
)

// Manual edits can reuse a key across destinations. Backup imports separately
// compare SameEndpoint before keeping an active selection.
type credentialAccount[T any] interface {
	ServiceID() string
	CredentialFields() service.CredentialFields
	CanReuseCredentials(T) bool
	Equal(T) bool
	Validate() error
}

// Read each account independently so a locked entry doesn't hide other engines.
// Only the status, never the credential values, reaches the settings view.
func engineCredentialStatus[T credentialAccount[T]](store credentialStore, accounts []T) map[string]settings.EngineCredentialStatus {
	statuses := make(map[string]settings.EngineCredentialStatus)
	for _, account := range accounts {
		fields := account.CredentialFields()
		if len(fields) == 0 {
			continue
		}
		id := account.ServiceID()
		bound := fields.Bind(id)
		names := make([]string, len(bound))
		for i, field := range bound {
			names[i] = field.Name
		}
		stored := store.Snapshot(names)
		var status settings.EngineCredentialStatus
		for i, key := range names {
			if stored.Get(key) != "" {
				status.Stored = append(status.Stored, fields[i].Name)
			}
		}
		if stored.Err() != nil {
			status.Issue = "暂时无法读取系统凭证，请稍后重试"
		} else if !bound.Complete(stored.Get) {
			status.Issue = "待配置，缺少服务凭证"
		}
		if status.Issue != "" || len(status.Stored) > 0 {
			statuses[id] = status
		}
	}
	return statuses
}

// Resolve only declared fields, and only read saved values for untouched keys.
// Callers hold configWriteMu until the account and keyring snapshots agree.
func accountCredentials[T credentialAccount[T]](store credentialStore, edit settings.EngineEdit[T], fields service.CredentialFields, reuse bool) (service.Credentials, error) {
	s := edit.Service
	if err := s.Validate(); err != nil {
		return nil, err
	}
	id := s.ServiceID()
	var missing []string
	creds := fields.Scope(func(field string) string {
		value, changed := edit.CredentialChange(field)
		if reuse && !changed {
			missing = append(missing, service.CredentialName(id, field))
		}
		return value
	})
	if len(missing) != 0 {
		stored := store.Snapshot(missing)
		if stored.Err() != nil {
			return nil, usermessage.New("无法读取系统凭证，请稍后重试")
		}
		for field, value := range creds {
			if value == "" && !edit.Cleared[field] {
				creds[field] = stored.Get(service.CredentialName(id, field))
			}
		}
	}
	if f, missing := fields.Missing(creds.Get); missing {
		return nil, usermessage.New("请填写" + f.Label)
	}
	return creds, nil
}

// Stage changes on the settings copy. The caller commits the account and keyring
// writes together, so a failed validation or write cannot change the selection.
func stageEngineEdit[T credentialAccount[T]](store credentialStore, services *[]T, selected *string, fallback string, edit settings.EngineEdit[T]) (map[string]string, error) {
	s := edit.Service
	id, fields := s.ServiceID(), s.CredentialFields()
	current := *services
	idx := slices.IndexFunc(current, func(item T) bool { return item.ServiceID() == id })
	reuse := idx >= 0 && current[idx].CanReuseCredentials(s)
	onlyRemoving := reuse && current[idx].Equal(s)
	writes := make(map[string]string)
	var required service.CredentialFields
	for _, field := range fields {
		value, changed := edit.CredentialChange(field.Name)
		// A new account must also remove detached optional keys with the same ID.
		if changed || !reuse {
			writes[service.CredentialName(id, field.Name)] = value
			onlyRemoving = onlyRemoving && value == ""
		}
		if !field.Optional && !(reuse && edit.Cleared[field.Name]) {
			required = append(required, field)
		}
	}
	// A restored account may lack a model, voice or another credential.
	// Revocation alone must not require repairing those settings first.
	if !onlyRemoving || len(writes) == 0 {
		if _, err := accountCredentials(store, edit, required, reuse); err != nil {
			return nil, err
		}
	}
	next := slices.Clone(current)
	if idx < 0 {
		next = append(next, s)
	} else {
		next[idx] = s
		if *selected == id && (!reuse || fields.ClearsRequired(edit.Cleared)) {
			*selected = fallback
		}
	}
	*services = next
	return writes, nil
}
