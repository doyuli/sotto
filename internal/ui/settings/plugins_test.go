package settings

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
)

// Import must not grant network access before confirmation. Plugin options and
// secret edits must take different paths, even when submitted together.
func TestPluginManagement(t *testing.T) {
	pack := &plugin.Package{Digest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Manifest: plugin.Manifest{
		ID: "test.example", Name: "Example AI", Version: "1.0.0", Author: "Example", Capabilities: []string{"translate", "ocr"}, Settings: map[string]plugin.Field{
			"apiKey": {Type: "secret", Label: "API Key", Required: true},
			"model":  {Type: "text", Label: "模型名称", Default: ""},
			"stream": {Type: "boolean", Label: "流式输出", Default: false},
		}}}
	pack.Permissions.Network = []string{"api.example.com"}
	defer plugin.Close()
	cfg := config.Default()
	var saved ServiceChanges
	var networkEdit string
	v := NewView(TabPlugins, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		PickPlugin:  func(context.Context) (*plugin.Package, error) { return pack, nil },
		SavePluginNetwork: func(p *plugin.Package, network string) error {
			if p == pack {
				networkEdit = network
			}
			return nil
		},
		ChangePlugin: func(id string, p *plugin.Package, network string) error {
			cfg = cfg.Clone()
			cfg.ChangePlugin(id, p, network)
			plugin.Publish(id, p, network)
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
		SaveService: func(id string, changes ServiceChanges) (ServiceSaveResult, error) {
			saved = changes
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 920, 660)
	preview := func(name string) {
		if dir := os.Getenv("SOTTO_SETTINGS_PREVIEW"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			for _, dark := range []bool{true, false} {
				tt.SetDark(dark)
				tt.Frame()
				writeSettingsPreview(t, tt, filepath.Join(dir, fmt.Sprintf("plugins-%s-%v.png", name, dark)))
			}
		}
	}
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	tt.Frame()
	preview("empty")
	click("导入插件")
	preview("confirm")
	click("取消")
	if len(cfg.PluginGrants) != 0 {
		t.Fatal("canceled import granted access")
	}
	click("导入插件")
	click("安装")
	if len(cfg.PluginGrants) != 1 || cfg.PluginGrants[0].Network != "api.example.com" {
		t.Fatal("missing grant")
	}
	preview("list")
	// A grant edit used to run the whole installer, relinking old accounts.
	click("管理Example AI")
	preview("permissions")
	click("保存权限")
	if networkEdit != "api.example.com" {
		t.Fatal("network edit did not use the permission-only path")
	}
	click("翻译服务")
	click("Example AI")
	preview("fields")
	click("编辑模型名称")
	tt.Type("sample")
	click("切换流式输出")
	click("编辑API Key")
	tt.Type("private")
	click("保存配置")
	id := cfg.Services[len(cfg.Services)-1]
	if saved.PluginValues == nil || saved.PluginValues.Map()["model"] != "sample" || saved.PluginValues.Map()["stream"] != "true" || saved.Credentials[id.CredentialName("apiKey")] != "private" {
		t.Fatal("plugin values and credentials were not saved separately")
	}
	click("文字识别")
	click("编辑 Example AI")
	preview("ocr")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("插件")
	click("卸载Example AI")
	click("卸载")
	if len(cfg.PluginGrants) != 0 || cfg.Services.Find(id.ID) != nil || len(cfg.OCR.Services) != 0 {
		t.Fatal("uninstall left an active account")
	}
}
