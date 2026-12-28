package settings

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
)

// Import must not grant network access before confirmation. Plugin options and
// secret edits must take different paths, even when submitted together.
func TestPluginManagement(t *testing.T) {
	pack := &plugin.Package{Digest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.example", Name: "Example AI", Version: "1.0.0", Author: "Example", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}}, Settings: map[string]plugin.Field{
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
		SavePluginNetwork: func(p *plugin.Package, network plugin.NetworkEdit) error {
			if p == pack {
				networkEdit = network.Value
			}
			return nil
		},
		ChangePlugin: func(id string, p *plugin.Package, network plugin.NetworkEdit) error {
			cfg = cfg.Clone()
			cfg.ChangePlugin(id, p, network.Value)
			plugin.Publish(id, p, network.Value)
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
	preview := func(name string) { previewPlugins(t, tt, name) }
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	tt.Frame()
	preview("empty")
	click("导入插件")
	preview("confirm")
	click("取消")
	if len(cfg.Plugins) != 0 {
		t.Fatal("canceled import granted access")
	}
	click("导入插件")
	click("安装")
	if len(cfg.Plugins) != 1 || cfg.Plugins[0].Network != "api.example.com" {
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
	tt.Type("discard")
	click("切换流式输出")
	click("放弃更改")
	if field, ok := tt.AccessByRole(ui.RoleTextField, "编辑模型名称"); !ok || field.Value != "" || tt.Checked("切换流式输出") {
		t.Fatal("discard left stale plugin fields")
	}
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
	click("管理Example AI")
	// Canceling uninstall must return to the draft without dropping the address edit.
	click("编辑允许访问的地址")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("*")
	if !tt.Focused("编辑允许访问的地址") || !tt.HasText("插件可向任意地址发送原文、截图和服务凭证，包括本机和内网地址") {
		t.Fatal("wildcard grant did not update the warning in place")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new.example.com")
	click("卸载Example AI")
	preview("uninstall")
	click("取消")
	click("保存权限")
	if !strings.Contains(networkEdit, "new") || len(cfg.Plugins) != 1 {
		t.Fatal("canceling uninstall lost the permissions draft or removed the plugin")
	}
	click("管理Example AI")
	click("卸载Example AI")
	click("卸载")
	if len(cfg.Plugins) != 0 || cfg.Services.Find(id.ID) != nil || len(cfg.OCR.Services) != 0 {
		t.Fatal("uninstall left an active account")
	}
}

// Hovering a fully visible plugin ID used to cover the description with a duplicate.
func TestPluginDetailTooltips(t *testing.T) {
	t.Cleanup(plugin.Close)
	pack := &plugin.Package{Digest: strings.Repeat("ab", 32), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "example.microsoft.translate", Name: "微软翻译", Version: "1.0.0",
		Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}, Description: strings.Repeat("翻译选中的文本。", 24),
	}}
	plugin.Publish(pack.Prefix(), pack, "")
	cfg := config.Default()
	cfg.ChangePlugin(pack.Prefix(), pack, "")
	v := NewView(TabPlugins, cfg, Actions{})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 636)
	settingsClick(t, tt, "管理"+pack.Name)
	assertSettingsTooltip(t, tt, "Sotto · "+pack.ID, "")
	assertSettingsTooltip(t, tt, pack.Description, pack.Description)
	assertSettingsTooltip(t, tt, pack.Digest[:16], pack.Digest)
}

func previewPlugins(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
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

// A restored account must only be relinked to its original plugin, even with
// other installed plugins in the list.
func TestPluginRestore(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	missing := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.reader", Name: "文档识别", Version: "1.2.1", Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}},
	}}
	cfg.ChangePlugin(missing.Prefix(), missing, "")
	cfg.Plugins = nil
	account := cfg.OCR.Services[0].ID
	installed := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.translation", Name: "双语翻译", Version: "2.4.0", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}},
	}}
	cfg.ChangePlugin(installed.Prefix(), installed, "api.example.com")
	plugin.Publish(installed.Prefix(), installed, "api.example.com")
	pick := installed
	v := NewView(TabPlugins, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		PickPlugin:  func(context.Context) (*plugin.Package, error) { return pick, nil },
		ChangePlugin: func(id string, p *plugin.Package, network plugin.NetworkEdit) error {
			cfg = cfg.Clone()
			cfg.ChangePlugin(id, p, network.Value)
			plugin.Publish(id, p, network.Value)
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	tt.Frame()
	previewPlugins(t, tt, "restore")
	click("移除配置文档识别")
	click("取消")
	click("重新导入文档识别")
	if !tt.HasText("不匹配，请选择原插件") || len(cfg.Plugins) != 1 {
		t.Fatal("unrelated plugin accepted for restore")
	}
	pick = missing
	click("重新导入文档识别")
	previewPlugins(t, tt, "relink")
	click("更新并关联")
	restored, ok := cfg.OCR.Find(account)
	if !ok || !restored.Supported() || len(cfg.Plugins) != 2 {
		t.Fatal("original OCR account was not restored")
	}
	previewPlugins(t, tt, "restored")
	click("管理文档识别")
	click("关闭详情与权限")
}

// Losing OCR on update used to put the working translator under missing
// plugins and offer to reinstall a package that could not restore OCR.
func TestPluginPartialRestore(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	both := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.dual", Name: "双语翻译", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}},
	}}
	text := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: both.Manifest}
	text.Version, text.Capabilities.OCR = "2", nil
	cfg.ChangePlugin(both.Prefix(), both, "")
	cfg.ChangePlugin(text.Prefix(), text, "https://api.example")
	plugin.Publish(text.Prefix(), text, "https://api.example")
	pick := text
	v := NewView(TabPlugins, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		PickPlugin:  func(context.Context) (*plugin.Package, error) { return pick, nil },
		ChangePlugin: func(prefix string, p *plugin.Package, edit plugin.NetworkEdit) error {
			cfg = cfg.Clone()
			cfg.ChangePlugin(prefix, p, edit.Value)
			plugin.Publish(prefix, p, edit.Value)
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	tt.Frame()
	previewPlugins(t, tt, "partial")
	click("重新导入双语翻译")
	if _, ok := tt.Find("更新并关联"); ok || !tt.HasText("不支持待恢复的服务") {
		t.Fatal("offered to replace the translator without restoring OCR")
	}
	click("管理双语翻译")
	click("关闭详情与权限")
	pick = both
	click("重新导入双语翻译")
	click("更新并关联")
	if _, ok := tt.Find("重新导入双语翻译"); ok || !cfg.OCR.Services[0].Supported() || cfg.PluginInstallation(both.Prefix()).Network != "https://api.example" {
		t.Fatal("relink did not restore OCR with the existing permission")
	}
}

// Toggling an OCR option must not force replacement of an existing key.
func TestPluginOCROptionalCredential(t *testing.T) {
	t.Cleanup(plugin.Close)
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.reader", Name: "文档识别", Version: "1.2.1", Capabilities: spec.Capabilities{OCR: &spec.OCRCapability{}},
		Settings: map[string]plugin.Field{
			"apiKey": {Type: "secret", Label: "API Key"},
			"detail": {Type: "boolean", Label: "详细结果", Default: false},
		},
	}}
	cfg := config.Default()
	cfg.ChangePlugin(pack.Prefix(), pack, "")
	plugin.Publish(pack.Prefix(), pack, "")
	var saved OCREdit
	v := NewView(TabOCR, cfg, Actions{SaveOCR: func(edit OCREdit) error { saved = edit; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	settingsClick(t, tt, "编辑 文档识别")
	settingsClick(t, tt, "切换详细结果")
	if tt.HasText("清除原值") || tt.HasText("重新填写") {
		t.Fatal("option change invalidated credentials")
	}
	settingsClick(t, tt, "保存配置")
	drainSettingsTasks(v)
	if saved.Service.Plugin.Data().Values.Map()["detail"] != "true" || len(saved.Credentials) != 0 {
		t.Fatal("unexpected option or credential edits")
	}
}

// Bob defaults used to preauthorize endpoints even though they were just
// service settings. Neither installing nor updating should grant them.
func TestPluginInstallNetwork(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceBob, ID: "test.local", Name: "Local", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}},
		Settings: map[string]plugin.Field{"url": {Type: "text", Default: "http://localhost:1188/translate"}},
	}}
	pick := pack
	var grants []string
	v := NewView(TabPlugins, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		PickPlugin:  func(context.Context) (*plugin.Package, error) { return pick, nil },
		ChangePlugin: func(prefix string, p *plugin.Package, network plugin.NetworkEdit) error {
			grants = append(grants, network.Value)
			cfg.ChangePlugin(prefix, p, network.Value)
			plugin.Publish(prefix, p, network.Value)
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	click("导入插件")
	previewPlugins(t, tt, "bob-install")
	if tt.HasText("允许访问以下地址") {
		t.Fatal("inferred a grant from Bob settings")
	}
	click("安装")
	click("导入插件")
	if tt.HasText("更新并关联") || len(grants) != 1 || pack.NetworkAllowed() {
		t.Fatal("duplicate import offered to relink or changed a permission")
	}
	pick = &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: pack.Manifest}
	click("导入插件")
	if !tt.HasText("版本号相同，文件指纹已改变") || len(grants) != 1 {
		t.Fatal("same-version replacement did not warn before linking credentials")
	}
	previewPlugins(t, tt, "same-version")
	click("更新并关联")
	if len(grants) != 2 || grants[0] != "" || grants[1] != "" {
		t.Fatal("unexpected preauthorization", grants)
	}
}

// Declining a suggested host must leave no grant. A subsequent explicit
// wildcard edit goes through the permission-only action.
func TestPluginWildcardEditor(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "example", Name: "Demo", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	pack.Permissions.Network = []string{"api.example"}
	v := NewView(TabPlugins, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		PickPlugin:  func(context.Context) (*plugin.Package, error) { return pack, nil },
		ChangePlugin: func(prefix string, p *plugin.Package, network plugin.NetworkEdit) error {
			cfg.ChangePlugin(prefix, p, network.Value)
			plugin.Publish(prefix, p, network.Value)
			return nil
		},
		SavePluginNetwork: func(p *plugin.Package, edit plugin.NetworkEdit) error {
			network, err := edit.Merge(cfg.Plugins[0].Network)
			if err != nil {
				return err
			}
			cfg.Plugins[0].Network = network
			plugin.Publish(p.Prefix(), p, network)
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	click("导入插件")
	click("切换安装时授权")
	click("安装")
	if pack.NetworkAllowed() {
		t.Fatal("declined suggestion granted access")
	}
	click("管理Demo")
	click("编辑允许访问的地址")
	tt.Type("api.example, *.example.com")
	tt.Frame()
	previewPlugins(t, tt, "subdomain")
	// A system theme change or resize must not interrupt the current grant edit.
	tt.SetDark(true)
	tt.Resize(780, 550)
	tt.Frame()
	tt.Type(", *")
	tt.Frame()
	if pack.NetworkAllowed() {
		t.Fatal("wildcard applied before saving")
	}
	previewPlugins(t, tt, "wildcard")
	click("保存权限")
	if cfg.PluginInstallation(pack.Prefix()).Network != "*, https://*.example.com, https://api.example" || !pack.NetworkAllowed() {
		t.Fatal("wildcard not saved")
	}
	previewPlugins(t, tt, "wildcard-list")
}

// The settings controller used to cancel every connection test, even if the
// user had only added an address while the probe was in flight.
func TestPluginNetworkKeepsProbe(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "test", Name: "Probe", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	cfg.ChangePlugin(pack.Prefix(), pack, "")
	plugin.Publish(pack.Prefix(), pack, "")
	other := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "other", Name: "Other", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	cfg.ChangePlugin(other.Prefix(), other, "")
	plugin.Publish(other.Prefix(), other, "")
	replacement := &plugin.Package{Digest: strings.Repeat("c", 64), Manifest: other.Manifest}
	started := make(chan context.Context, 1)
	var saved string
	var updated bool
	v := NewView(TabServices, cfg, Actions{
		TestService: func(ctx context.Context, _ string) string {
			started <- ctx
			<-ctx.Done()
			return ""
		},
		SavePluginNetwork: func(_ *plugin.Package, network plugin.NetworkEdit) error { saved = network.Value; return nil },
		PickPlugin:        func(context.Context) (*plugin.Package, error) { return replacement, nil },
		ChangePlugin: func(prefix string, _ *plugin.Package, _ plugin.NetworkEdit) error {
			updated = prefix == other.Prefix()
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 920, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	click("Probe")
	click("测试连接")
	ctx := <-started
	// A stalled connection test used to lock the service form until timeout.
	click("取消测试")
	if ctx.Err() != context.Canceled {
		t.Fatal("probe is still running")
	}
	click("测试连接")
	ctx = <-started
	click("插件")
	click("管理Probe")
	click("编辑允许访问的地址")
	tt.Type("https://api.example/v1")
	click("保存权限")
	if saved != "https://api.example/v1" || ctx.Err() != nil {
		t.Fatal("permission edit interrupted the probe", saved, ctx.Err())
	}
	click("导入插件")
	click("更新并关联")
	if !updated || ctx.Err() != nil {
		t.Fatal("another plugin's update interrupted the probe", ctx.Err())
	}
}

// A changed archive used to discard all custom addresses upon confirmation.
func TestPluginUpdateNetwork(t *testing.T) {
	t.Cleanup(plugin.Close)
	cfg := config.Default()
	old := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "test", Name: "Test", Version: "1", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	next := &plugin.Package{Digest: strings.Repeat("b", 64), Manifest: old.Manifest}
	next.Version = "2"
	next.Permissions.Network = []string{"another.example"}
	cfg.ChangePlugin(old.Prefix(), old, "https://custom.example")
	plugin.Publish(old.Prefix(), old, "https://custom.example")
	var saved string
	v := NewView(TabPlugins, cfg, Actions{
		PickPlugin: func(context.Context) (*plugin.Package, error) { return next, nil },
		ChangePlugin: func(_ string, _ *plugin.Package, network plugin.NetworkEdit) error {
			saved = network.Value
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 920, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label); drainSettingsTasks(v); tt.Frame() }
	click("导入插件")
	previewPlugins(t, tt, "update")
	if saved != "" {
		t.Fatal("updated before confirmation")
	}
	click("更新并关联")
	if saved != "https://custom.example" {
		t.Fatal(saved)
	}
}

// Full-width plugin rows used to push built-in services out of the picker.
func TestPluginCatalogTiles(t *testing.T) {
	t.Cleanup(plugin.Close)
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.catalog", Name: "微软翻译", Version: "1.0.0",
		Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}, OCR: &spec.OCRCapability{}},
		Settings:     map[string]plugin.Field{"region": {Type: "text", Label: "服务区域", Default: ""}},
	}}
	plugin.Publish(pack.Prefix(), pack, "")
	cfg := config.Default()
	cfg.ChangePlugin(pack.Prefix(), pack, "")
	for _, tc := range []struct {
		tab               Tab
		open, tile, other string
	}{
		{TabServices, "添加服务", "添加 微软翻译", "添加 OpenAI 兼容"},
		{TabOCR, "添加在线识别服务", "添加 微软翻译", "添加 OpenAI 兼容视觉模型"},
	} {
		t.Run(string(tc.tab), func(t *testing.T) {
			v := NewView(tc.tab, cfg, Actions{
				Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 820, 636)
			settingsClick(t, tt, tc.open)
			previewPlugins(t, tt, string(tc.tab)+"-catalog")
			tile, found := tt.Find(tc.tile)
			other, ok := tt.Find(tc.other)
			if !found || !ok || tile.Y != other.Y || tile.X == other.X {
				t.Fatalf("expected adjacent custom services, got %v and %v", tile, other)
			}
			// Keeping three columns on small displays cut off even the standard provider names.
			tt.Resize(510, 560)
			tt.Frame()
			narrow, ok := tt.Find(tc.tile)
			if !ok || narrow.W < tile.W {
				t.Fatalf("expected the tile to reflow on a small display, got %v", narrow)
			}
			tt.ClickAt(ui.Point{X: narrow.X + narrow.W - 10, Y: narrow.Y + narrow.H/2})
			if _, ok := tt.Find("编辑服务区域"); !ok {
				t.Fatal("clicking the tile padding did not open the plugin form")
			}
		})
	}
}

// Opening a plugin used to stage an empty edit, and discarding it disabled
// creation even when the plugin needed no input.
func TestAddPluginWithDefaults(t *testing.T) {
	for _, withOption := range []bool{false, true} {
		t.Run(fmt.Sprintf("option=%t", withOption), func(t *testing.T) {
			t.Cleanup(plugin.Close)
			pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
				Source: plugin.SourceSotto, ID: "test.defaults", Name: "微软翻译", Version: "1.0.0",
				Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}},
			}}
			if withOption {
				// Plugin names can already include the service suffix.
				pack.Name = "微软翻译服务"
				pack.Settings = map[string]plugin.Field{"stream": {Type: "boolean", Label: "流式输出", Default: false}}
			}
			plugin.Publish(pack.Prefix(), pack, "")
			cfg := config.Default()
			cfg.ChangePlugin(pack.Prefix(), pack, "")
			var saved ServiceChanges
			v := NewView(TabServices, cfg, Actions{
				Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
				SaveService: func(id string, changes ServiceChanges) (ServiceSaveResult, error) {
					saved = changes
					return ServiceSaveResult{}, nil
				},
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 820, 636)
			settingsClick(t, tt, "添加服务")
			settingsClick(t, tt, "添加 "+pack.Name)
			if !withOption {
				previewPlugins(t, tt, "add-defaults")
			}
			settingsClick(t, tt, "取消添加")
			settingsClick(t, tt, "添加 "+pack.Name)
			if withOption {
				settingsClick(t, tt, "切换流式输出")
				settingsClick(t, tt, "切换流式输出")
			} else {
				settingsClick(t, tt, "编辑服务名称")
				tt.Type("临时名称")
				settingsClick(t, tt, "放弃更改")
			}
			if _, ok := tt.Find("取消添加"); !ok {
				t.Fatal("restoring defaults left a pending edit")
			}
			settingsClick(t, tt, "保存配置")
			waitSettingsIdle(t, v)
			if !saved.Create || saved.PluginDigest != pack.Digest || saved.Name != nil || saved.PluginValues != nil {
				t.Fatalf("expected creation with plugin defaults, got %+v", saved)
			}
		})
	}
}
