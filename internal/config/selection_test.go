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
