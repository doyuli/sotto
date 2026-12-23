package config

import (
	"slices"
	"strings"
	"unicode"
)

type AppFilterMode string

const (
	FilterExclude AppFilterMode = "exclude"
	FilterInclude AppFilterMode = "include"
)

type SelectionAppFilter struct {
	Mode    AppFilterMode  `json:"mode"`
	Include []SelectionApp `json:"include"`
	Exclude []SelectionApp `json:"exclude"`
}

type SelectionApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Key uses the first rune in each EqualFold cycle so map keys agree with
// runtime matching even for executable names containing e.g. Greek sigma.
func (a SelectionApp) Key() string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, a.ID)
}

func (s SelectionSettings) Clone() SelectionSettings {
	s.Actions = slices.Clone(s.Actions)
	s.AppFilter.Include = slices.Clone(s.AppFilter.Include)
	s.AppFilter.Exclude = slices.Clone(s.AppFilter.Exclude)
	return s
}

func (s SelectionAppFilter) Apps() []SelectionApp {
	if s.Mode == FilterInclude {
		return s.Include
	}
	return s.Exclude
}

func (s SelectionAppFilter) ListsApp(id string) bool {
	return id != "" && slices.ContainsFunc(s.Apps(), func(a SelectionApp) bool { return strings.EqualFold(a.ID, id) })
}

func (s SelectionAppFilter) AllowsApp(id string) bool {
	return s.ListsApp(id) == (s.Mode == FilterInclude)
}

func (s *SelectionAppFilter) SetAppListed(app SelectionApp, listed bool) {
	if app.ID == "" || s.ListsApp(app.ID) == listed {
		return
	}
	list := &s.Exclude
	if s.Mode == FilterInclude {
		list = &s.Include
	}
	if listed {
		*list = append(*list, app)
	} else {
		*list = slices.DeleteFunc(*list, func(a SelectionApp) bool { return strings.EqualFold(a.ID, app.ID) })
	}
}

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
		slices.Equal(s.Actions, other.Actions) && s.AppFilter.Mode == other.AppFilter.Mode &&
		slices.Equal(s.AppFilter.Include, other.AppFilter.Include) && slices.Equal(s.AppFilter.Exclude, other.AppFilter.Exclude)
}

func (s *SelectionSettings) normalize() {
	if s.AppFilter.Mode != FilterInclude {
		s.AppFilter.Mode = FilterExclude
	}
	s.AppFilter.Include = normalizeSelectionApps(s.AppFilter.Include)
	s.AppFilter.Exclude = normalizeSelectionApps(s.AppFilter.Exclude)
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

// Imported preferences may contain duplicate identifiers with different casing.
func normalizeSelectionApps(apps []SelectionApp) []SelectionApp {
	if len(apps) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(apps))
	out := make([]SelectionApp, 0, len(apps))
	for _, app := range apps {
		app.ID = strings.TrimSpace(app.ID)
		key := app.Key()
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if strings.TrimSpace(app.Name) == "" {
			app.Name = app.ID
		}
		out = append(out, app)
	}
	return out
}
