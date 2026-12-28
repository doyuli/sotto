package settings

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

// Choosing the first option used to require an extra click handler for an unknown saved value.
func TestSettingsUnknownSegmentChoosesFirstOnce(t *testing.T) {
	var choices []int
	tt := ui.NewTester(func() {
		renderSegments(settingsColors, "主题", ui.NewSignal(-1), false, []segmentOption{{label: "系统"}, {label: "浅色", disabled: true}, {label: "深色"}}, func(i int) { choices = append(choices, i) })
	}, 300, 80)
	defer tt.Close()
	if err := tt.Click("系统"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	settingsClick(t, tt, "浅色")
	if !slices.Equal(choices, []int{0, 2}) {
		t.Fatalf("choices=%v", choices)
	}
}

// An idle page needs no repeated frames or deferred reads to reflect controller state.
func TestSettingsPagesSettle(t *testing.T) {
	for _, page := range settingsNavItems {
		t.Run(string(page.id), func(t *testing.T) {
			v := NewView(page.id, config.Default(), Actions{})
			defer v.Dispose()
			drainSettingsTasks(v)
			tt := ui.NewTester(v.Render, 820, 560)
			defer tt.Close()
			tt.Frame()
			tt.Advance(2 * time.Second)
			tt.Frame()
			if d, ok := tt.NextTimer(); ok || tt.FrameRequested() {
				t.Fatalf("idle page requested frame=%t timer=%v", tt.FrameRequested(), d)
			}
			checkSettingsBindings(t, tt)
		})
	}
}

func checkSettingsBindings(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if issues := slices.Concat(tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites()); len(issues) != 0 {
		t.Errorf("unexpected reactive diagnostics: %v", issues)
	}
}

// Publishing a service list used to replace the focused input during composition.
func TestServiceEditorKeepsComposition(t *testing.T) {
	cfg := testSettingsConfig()
	v := NewView(TabServices, cfg, Actions{Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{Configured: []string{"openai"}}, nil }})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 900, 860)
	defer tt.Close()
	settingsClick(t, tt, "OpenAI")
	settingsClick(t, tt, "编辑连接")
	const base = "编辑Base URL"
	settingsClick(t, tt, base)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("http://localhost")
	tt.Type(":8787/v1")
	assertServiceFieldOptional(t, tt, "编辑API Key", true)
	if !tt.Focused(base) {
		t.Fatal("editing the endpoint lost focus")
	}
	const label = "编辑服务名称"
	settingsClick(t, tt, label)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Local ")
	tt.Compose("fanyi", 5)
	tt.SetDark(true)
	cfg.Services = cfg.Services.Reorder("openai", "google")
	v.ApplyExternalSettings(cfg)
	tt.Frame()
	tt.Type("翻译")
	if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || field.Value != "Local 翻译" || !tt.Focused(label) {
		t.Fatalf("composition lost after readback: %q", field.Value)
	}
	settingsClick(t, tt, "放弃更改")
	if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || field.Value != cfg.Services.Find("openai").Name {
		t.Fatalf("discarded name=%q", field.Value)
	}
	checkSettingsBindings(t, tt)
}

func TestServiceRowRetainsKeyboardFocus(t *testing.T) {
	// Reordering enabled services used to replace the list and lose the
	// keyboard target before Tab could reach its enable switch.
	cfg := testSettingsConfig()
	v := NewView(TabServices, cfg, Actions{Credentials: func(string) (CredentialStatus, error) {
		return CredentialStatus{Configured: []string{"openai"}}, nil
	}})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 900, 760)
	defer tt.Close()
	settingsClick(t, tt, "OpenAI")
	tt.Frame()
	if !tt.Focused("OpenAI") {
		t.Fatal("selection lost keyboard focus")
	}
	cfg.Services = cfg.Services.Reorder("openai", "google")
	v.ApplyExternalSettings(cfg)
	tt.Frame()
	if !tt.Focused("OpenAI") {
		t.Fatal("reordering the selected service lost focus")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("启用OpenAI") {
		t.Fatal("Tab did not reach the selected service's switch")
	}
	checkSettingsBindings(t, tt)
}

// A draft update used to cancel a click in progress on another page's button.
func TestSidebarKeepsPendingClick(t *testing.T) {
	v := NewView(TabGeneral, config.Default(), Actions{})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	defer tt.Close()
	r, ok := tt.Find("文本与复制")
	if !ok {
		t.Fatal("missing navigation button")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	v.editGlobalTranslationInstructions("Preserve acronyms")
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if !tt.Focused("文本与复制") || !tt.HasText("复制格式") || !tt.HasText("未保存") {
		t.Fatal("draft update interrupted navigation or lost the unsaved reminder")
	}
	checkSettingsBindings(t, tt)
}
