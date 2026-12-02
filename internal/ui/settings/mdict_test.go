package settings

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
)

func TestSettingsMDictImportsAndSavesPath(t *testing.T) {
	current := testSettingsConfig()
	current.Services.Order = []string{"google", "openai", "mdict"}
	chosen := filepath.Join(t.TempDir(), "oaldpex.mdx")
	var writes []ServiceChanges
	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			writes = append(writes, changes)
			applyServiceTestOptions(&current, name, changes)
			return ServiceSaveResult{}, nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
		ChooseMDict: func(context.Context) (string, error) { return chosen, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)

	tt := ui.NewTester(v.Render, 780, 660)
	tt.Frame()
	if !tt.HasText("请选择 .mdx 词典文件") {
		t.Fatalf("unconfigured MDict card should prompt for a file: %v", tt.Texts())
	}
	if _, found := tt.Find("启用MDict 离线词典"); found {
		t.Fatal("a keyless switch appeared before a dictionary was imported")
	}

	settingsClick(t, tt, "配置MDict 离线词典")
	settingsClick(t, tt, "选择 MDict 词典文件")
	waitForCondition(t, time.Second, func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.serviceDrafts["mdict"].path != nil
	}, "the picked dictionary path did not reach the draft")
	tt.Frame()
	settingsScrollClick(t, tt, "保存配置", 780, 660)
	waitSettingsIdle(t, v)

	if len(writes) != 1 || writes[0].Path == nil || *writes[0].Path != chosen {
		t.Fatalf("saved MDict changes = %+v, want path %q", writes, chosen)
	}
	if current.Services.MDict.Path != chosen {
		t.Fatalf("MDict path = %q, want %q", current.Services.MDict.Path, chosen)
	}
	tt.Frame()
	if _, found := tt.Find("启用MDict 离线词典"); !found {
		t.Fatalf("saved MDict path did not reveal the enable switch: %v", tt.Texts())
	}
}
