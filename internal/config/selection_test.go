package config

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSelectionToolbarCompatibility(t *testing.T) {
	// Older files have no actions. A sparse backup must instead overlay the local choices.
	want := []SelectionAction{{"translate", true}, {"translateReplace", true}, {"speak", false}, {"copy", false}, {"paste", false}}
	if cfg := Default(); cfg.Selection.ShowButton || !slices.Equal(cfg.Selection.Actions, want) {
		t.Fatal(cfg.Selection)
	}
	for _, raw := range []string{`{"selectionButton":true}`, `{"schemaVersion":2,"selection":{"showButton":true}}`} {
		cfg, _, err := decodeSettings([]byte(raw))
		if err != nil || !cfg.Selection.ShowButton || !slices.Equal(cfg.Selection.Actions, want) {
			t.Fatal(cfg.Selection, err)
		}
	}
	cfg := Default()
	cfg.Selection.Actions = []SelectionAction{{"copy", true}, {"future", true}, {"copy", false}, {"translate", false}}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !slices.Equal(got.Selection.Actions, []SelectionAction{{"copy", true}, {"future", true}, {"translate", false}, {"translateReplace", false}, {"speak", false}, {"paste", false}}) {
		t.Fatal(got.Selection, err)
	}
	data, err := decodeSections(backupVersion, []byte(`{"schemaVersion":2,"selection":{"showButton":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := data.Apply(got, BackupPreferences)
	if err != nil || !restored.Selection.ShowButton || !slices.Equal(restored.Selection.Actions, got.Selection.Actions) {
		t.Fatal(restored.Selection, err)
	}
}

func TestSelectionToolbarUnknownActions(t *testing.T) {
	// Newer actions and duplicate entries cannot be the only usable action.
	cfg := Default()
	cfg.Selection.Actions = []SelectionAction{
		{"future", true}, {"copy", false}, {"copy", true}, {"", true}, {"translate", false},
	}
	cfg.Selection.normalize()
	want := []SelectionAction{
		{"future", true}, {"copy", false}, {"translate", true},
		{"translateReplace", false}, {"speak", false}, {"paste", false},
	}
	if !slices.Equal(cfg.Selection.Actions, want) {
		t.Fatal(cfg.Selection.Actions)
	}
	next := cfg.Clone()
	next.Selection.normalize()
	if !next.Selection.Equal(cfg.Selection) {
		t.Fatal("normalization changed a valid configuration")
	}
	next.Selection.Actions[1].Enabled = true
	if cfg.Selection.Enabled(SelectCopy) || next.Selection.Equal(cfg.Selection) {
		t.Fatal("lost independent settings snapshot")
	}
}

func TestSelectionAppFilter(t *testing.T) {
	// Both scopes must survive a switch, including a toolbar exclusion in allow-only mode.
	cfg := Default()
	s := &cfg.Selection.AppFilter
	a := SelectionApp{"Editor.exe", "Editor"}
	s.SetAppListed(a, true)
	s.SetAppListed(SelectionApp{"EDITOR.EXE", "Other"}, true)
	if len(s.Apps()) != 1 || s.AllowsApp("editor.exe") || !s.AllowsApp("other-editor.exe") || !s.AllowsApp("") {
		t.Fatal(s)
	}
	s.Mode = FilterInclude
	if s.AllowsApp("") || s.AllowsApp(a.ID) {
		t.Fatal("empty allow list should deny all")
	}
	s.SetAppListed(a, true)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !got.Selection.Equal(cfg.Selection) {
		t.Fatal(got.Selection, err)
	}
	cloned := got.Clone()
	cloned.Selection.AppFilter.SetAppListed(a, false)
	if cloned.Selection.AppFilter.AllowsApp(a.ID) || !got.Selection.AppFilter.AllowsApp(a.ID) {
		t.Fatal("removal changed the saved snapshot")
	}
	cloned.Selection.AppFilter.Mode = FilterExclude
	if cloned.Selection.AppFilter.AllowsApp(a.ID) {
		t.Fatal("lost exclusions")
	}
}

func TestSelectionAppFilterBackup(t *testing.T) {
	// Restoring the active mode must also restore the inactive list.
	raw := []byte(`{"schemaVersion":2,"selection":{"appFilter":{
 "mode":"include",
 "include":[{"id":"editor.exe","name":"Editor"}],
 "exclude":[{"id":"chat.exe","name":"Chat"}]
 }}}`)
	backup, err := decodeSections(backupVersion, raw)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := backup.Apply(Default(), BackupPreferences)
	if err != nil {
		t.Fatal(err)
	}
	f := restored.Selection.AppFilter
	if f.Mode != FilterInclude || !f.AllowsApp("editor.exe") || f.AllowsApp("other.exe") {
		t.Fatal(f)
	}
	f.Mode = FilterExclude
	if f.AllowsApp("chat.exe") || !f.AllowsApp("other.exe") {
		t.Fatal(f)
	}
}

func TestSelectionFilterOverlay(t *testing.T) {
	// Missing fields in a backup preserve local lists. An explicit empty list clears one.
	cfg := Default()
	cfg.Selection.AppFilter = SelectionAppFilter{Mode: FilterInclude, Include: []SelectionApp{{"a", "A"}}, Exclude: []SelectionApp{{"b", "B"}}}
	data, err := decodeSections(backupVersion, []byte(`{"schemaVersion":2,"selection":{"appFilter":{"mode":"exclude","exclude":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := data.Apply(cfg, BackupPreferences)
	f := restored.Selection.AppFilter
	if err != nil || f.Mode != FilterExclude || len(f.Exclude) != 0 || !slices.Equal(f.Include, cfg.Selection.AppFilter.Include) || len(cfg.Selection.AppFilter.Exclude) != 1 {
		t.Fatal(f, err)
	}
}

func TestSelectionAppCaseFolding(t *testing.T) {
	// Lowercasing alone kept both forms of Greek sigma even though the filter matched both.
	first := SelectionApp{ID: "ΟΣ.exe", Name: "Editor"}
	other := SelectionApp{ID: "ος.EXE", Name: "Editor"}
	cfg := Default()
	cfg.Selection.AppFilter.Exclude = []SelectionApp{first, other}
	filter := Normalize(cfg).Selection.AppFilter
	if len(filter.Apps()) != 1 || filter.AllowsApp(other.ID) {
		t.Fatal(filter)
	}
	filter.SetAppListed(other, false)
	if !filter.AllowsApp(first.ID) {
		t.Fatal("removal left a matching executable")
	}
}
