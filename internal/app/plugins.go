package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/usermessage"
)

func (a *application) pickPlugin(ctx context.Context) (*plugin.Package, error) {
	parent := a.backupParent(ctx)
	if parent == nil {
		return nil, nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent, Title: "导入插件", ButtonLabel: "打开", Filters: []mygo.FileFilter{{Name: "Sotto 和 Bob 插件", Extensions: []string{"sottoplugin", "bobplugin"}}},
	})
	if err != nil || len(paths) == 0 || ctx.Err() != nil {
		return nil, err
	}
	return plugin.Read(paths[0], mygo.App.Version())
}

func loadPlugins(dir string, cfg *config.Settings) {
	for _, g := range cfg.PluginGrants {
		p, err := g.Load(filepath.Join(dir, "plugins"), mygo.App.Version())
		if err == nil {
			plugin.Publish(g.Prefix, p, g.Network)
		}
	}
	cfg.FallbackMissingOCR(false)
}

// Editing a grant is not consent to link restored accounts to new code.
// Do not touch the archive, credentials or service membership here.
func (a *application) savePluginNetwork(p *plugin.Package, edit plugin.NetworkEdit) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	prefix := p.Prefix()
	next := a.settings().Clone()
	for i, g := range next.PluginGrants {
		if g.Prefix != prefix || g.Digest != p.Digest || plugin.Lookup(prefix) != p {
			continue
		}
		network, err := edit.Merge(g.Network)
		if err != nil {
			return err
		}
		if network == g.Network {
			return nil
		}
		next.PluginGrants[i].Network = network
		return a.saveSettings(next)
	}
	return usermessage.New("插件已更改，请重新打开详情")
}

func (a *application) changePlugin(prefix string, p *plugin.Package, edit plugin.NetworkEdit) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if a.cfgPath == "" {
		return errSettingsReadOnly
	}
	next := a.settings().Clone()
	dir := filepath.Join(filepath.Dir(a.cfgPath), "plugins")
	old := next.PluginGrant(prefix)
	var network string
	if p != nil {
		if p.Prefix() != prefix {
			return usermessage.New("插件标识不匹配")
		}
		var err error
		network, err = edit.Merge(old.Network)
		if err != nil {
			return err
		}
		if err = p.Store(dir); err != nil {
			return usermessage.Explain(err, "无法保存插件文件")
		}
	}
	removed := next.ChangePlugin(prefix, p, network)
	if err := a.commitService(next, true, removed); err != nil {
		if p != nil && old.Digest != p.Digest {
			_ = (plugin.Grant{Digest: p.Digest, Bob: p.Bob}).Remove(dir)
		}
		return err
	}
	plugin.Publish(prefix, p, network)
	if old.Digest != "" && (p == nil || p.Digest != old.Digest) {
		if err := old.Remove(dir); err != nil {
			return usermessage.Explain(err, "设置已更新，但未能清理旧插件文件")
		}
	}
	return nil
}

// Merge all of an edit's endpoints in one transaction with its settings.
func addPluginOrigins(cfg *config.Settings, p *plugin.Package, origins ...string) error {
	if len(origins) == 0 {
		return nil
	}
	prefix := p.Prefix()
	for i, g := range cfg.PluginGrants {
		if g.Prefix == prefix && g.Digest == p.Digest {
			updated, err := g.WithOrigins(origins...)
			if err != nil {
				return err
			}
			// The caller may share the original slice with the live settings.
			if updated != g {
				cfg.PluginGrants = slices.Clone(cfg.PluginGrants)
				cfg.PluginGrants[i] = updated
			}
			return nil
		}
	}
	return usermessage.New("插件已更改，请重新打开详情")
}

func (a *application) askPluginNetwork(ctx context.Context, p *plugin.Package, origin string) (bool, error) {
	a.pluginDialogMu.Lock()
	defer a.pluginDialogMu.Unlock()
	if ctx.Err() != nil || a.isQuitting() {
		return false, context.Canceled
	}
	a.bubbles.SetPermissionDialog(true)
	defer a.bubbles.SetPermissionDialog(false)
	reply, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type: mygo.MessageQuestion, Title: "插件联网请求",
		Message: fmt.Sprintf("允许「%s」访问以下地址？", strings.Join(strings.Fields(p.Name), " ")),
		Detail:  origin + "\n\n插件可能发送原文、截图和当前服务的凭证，始终允许将对该插件的所有服务生效。",
		Buttons: []string{"拒绝", "允许一次", "始终允许"}, DefaultButton: 0, CancelButton: 0,
	})
	if err != nil {
		return false, usermessage.Explain(err, "无法显示插件联网请求")
	}
	if reply.Button != 2 {
		return reply.Button == 1, nil
	}
	return a.rememberPluginOrigin(ctx, p, origin)
}

func (a *application) rememberPluginOrigin(ctx context.Context, p *plugin.Package, origin string) (bool, error) {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if ctx.Err() != nil || plugin.Lookup(p.Prefix()) != p {
		return false, context.Canceled
	}
	next := a.settings()
	if err := addPluginOrigins(&next, p, origin); err != nil {
		return false, err
	}
	if err := a.saveSettings(next); err != nil {
		return false, usermessage.Explain(err, "无法保存插件联网权限")
	}
	return true, nil
}
