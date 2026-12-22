package config

import "slices"

const (
	SelectTranslate = "translate"
	SelectReplace   = "translateReplace"
	SelectSpeak     = "speak"
	SelectCopy      = "copy"
	SelectPaste     = "paste"
)

type SelectionAction struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

func defaultSelectionActions() []SelectionAction {
	return []SelectionAction{
		{SelectTranslate, true},
		{SelectReplace, true},
		{SelectSpeak, false},
		{SelectCopy, false},
		{SelectPaste, false},
	}
}

func (s SelectionSettings) Enabled(id string) bool {
	return slices.Contains(s.Actions, SelectionAction{ID: id, Enabled: true})
}

func (s SelectionSettings) Equal(other SelectionSettings) bool {
	return s.ShowButton == other.ShowButton && s.ProtectClipboard == other.ProtectClipboard &&
		slices.Equal(s.Actions, other.Actions)
}

func (s *SelectionSettings) normalize() {
	defaults := defaultSelectionActions()
	if len(s.Actions) == 0 {
		s.Actions = defaults
		return
	}
	// Keep unknown actions for a newer app, but never dispatch them here.
	index := make(map[string]int, len(defaults))
	out := make([]SelectionAction, 0, max(len(s.Actions), len(defaults)))
	for _, a := range s.Actions {
		if _, seen := index[a.ID]; seen || a.ID == "" {
			continue
		}
		index[a.ID] = len(out)
		out = append(out, a)
	}
	active := false
	for _, a := range defaults {
		if i, ok := index[a.ID]; ok {
			active = active || out[i].Enabled
			continue
		}
		index[a.ID] = len(out)
		out = append(out, SelectionAction{ID: a.ID})
	}
	if !active {
		out[index[SelectTranslate]].Enabled = true
	}
	s.Actions = out
}
