package app

import (
	"context"
	"path/filepath"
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
	cfg.FallbackMissingOCR()
}

func pluginNetwork(raw string) (string, error) {
	origins, err := plugin.Origins(raw)
	if err != nil {
		return "", usermessage.New("请输入 HTTPS 域名，或带协议和端口的本机、内网 IP 地址")
	}
	return strings.Join(origins, ", "), nil
}

// Editing a grant is not consent to link restored accounts to new code.
// Do not touch the archive, credentials or service membership here.
func (a *application) savePluginNetwork(p *plugin.Package, raw string) error {
	network, err := pluginNetwork(raw)
	if err != nil {
		return err
	}
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	prefix := p.Prefix()
	next := a.settings().Clone()
	for i, g := range next.PluginGrants {
		if g.Prefix != prefix || g.Digest != p.Digest || plugin.Lookup(prefix) != p {
			continue
		}
		if g.Network == network {
			return nil
		}
		next.PluginGrants[i].Network = network
		if s, ok := next.OCR.Find(next.OCR.Engine); ok && s.Provider == plugin.Provider && s.Plugin.Prefix() == prefix {
			next.OCR.Engine = config.Default().OCR.Engine
		}
		if err := a.saveSettings(next); err != nil {
			return err
		}
		plugin.Publish(prefix, p, network)
		return nil
	}
	return usermessage.New("插件已更改，请重新打开详情")
}

func (a *application) changePlugin(prefix string, p *plugin.Package, network string) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if a.cfgPath == "" {
		return errSettingsReadOnly
	}
	next := a.settings().Clone()
	dir := filepath.Join(filepath.Dir(a.cfgPath), "plugins")
	var old plugin.Grant
	for _, g := range next.PluginGrants {
		if g.Prefix == prefix {
			old = g
		}
	}
	if p != nil {
		if p.Prefix() != prefix {
			return usermessage.New("插件标识不匹配")
		}
		var err error
		network, err = pluginNetwork(network)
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
