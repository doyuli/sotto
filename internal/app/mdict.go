package app

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/egoist/mygo"

	"sotto/internal/usermessage"
)

func (a *application) importMDict(ctx context.Context, replaceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	parent := a.settingsWin
	a.mu.Unlock()
	if parent == nil {
		return nil
	}
	title := "选择 MDX 词典"
	if replaceID != "" {
		title = "重新定位 MDX 词典"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  parent,
		Title:   title,
		Filters: []mygo.FileFilter{{Name: "MDict", Extensions: []string{"mdx"}}},
	})
	if err != nil {
		return usermessage.Explain(err, "无法打开词典文件选择器")
	}
	if len(paths) == 0 {
		return nil
	}
	if replaceID != "" {
		err := a.mdict.Relocate(ctx, replaceID, paths[0])
		if errors.Is(err, os.ErrExist) {
			return usermessage.Explain(err, "所选文件已用于另一部词典")
		}
		return usermessage.Explain(err, "无法使用所选词典，请检查文件格式和读取权限")
	}
	first := !a.mdict.HasBooks()
	if err := a.mdict.Add(ctx, paths[0]); err != nil {
		return usermessage.Explain(err, "无法读取 MDX 词典，请检查格式和编码")
	}
	if first {
		a.configWriteMu.Lock()
		defer a.configWriteMu.Unlock()
		cfg := a.settings()
		if !slices.Contains(cfg.Services.Enabled, "dictionary") {
			cfg.Services.Enabled = append(slices.Clone(cfg.Services.Enabled), "dictionary")
			if err := a.saveSettings(cfg); err != nil {
				return usermessage.Explain(err, "词典已导入，自动启用失败")
			}
		}
	}
	return nil
}
