package app

import (
	"context"
	"slices"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/translate"
	"sotto/internal/usermessage"
)

func (a *application) changeMDict(ctx context.Context, remove string) ([]translate.MDictBook, error) {
	if err := ctx.Err(); err != nil {
		return a.mdict.Books(), err
	}
	if remove != "" {
		err := a.mdict.Remove(remove)
		return a.mdict.Books(), err
	}
	a.mu.Lock()
	parent := a.settingsWin
	a.mu.Unlock()
	if parent == nil {
		return a.mdict.Books(), nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  parent,
		Title:   "选择 MDX 词典",
		Filters: []mygo.FileFilter{{Name: "MDict", Extensions: []string{"mdx"}}},
	})
	if err != nil {
		return a.mdict.Books(), usermessage.Explain(err, "无法打开词典文件选择器")
	}
	if len(paths) == 0 {
		return a.mdict.Books(), nil
	}
	first := len(a.mdict.Books()) == 0
	if err := a.mdict.Add(ctx, paths[0]); err != nil {
		return a.mdict.Books(), usermessage.Explain(err, "无法读取 MDX 词典，请检查格式和编码")
	}
	if first {
		a.configWriteMu.Lock()
		defer a.configWriteMu.Unlock()
		cfg := a.settings()
		if !slices.Contains(cfg.Services.Enabled, "dictionary") {
			cfg.Services.Enabled = append(slices.Clone(cfg.Services.Enabled), "dictionary")
			if err := a.saveSettings(cfg); err != nil {
				return a.mdict.Books(), usermessage.Explain(err, "词典已导入，自动启用失败")
			}
		}
	}
	return a.mdict.Books(), nil
}

func (a *application) runServices(ctx context.Context, cfg config.Settings, credentials translate.KeyStore, request translate.Request, emit func(translate.Result)) {
	services := translate.DefaultTranslators()
	for i, service := range services {
		if _, ok := service.(translate.Dictionary); ok {
			services[i] = translate.Dictionary{MDict: a.mdict}
			break
		}
	}
	translate.RunWith(ctx, services, cfg, credentials, request, emit)
}
