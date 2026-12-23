package settings

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/naming"
)

type copyFormatOption struct {
	style   string
	label   string
	example string
}

var settingsCopyFormats = []copyFormatOption{
	{style: naming.LowerCamel, label: "小驼峰", example: "userName"},
	{style: naming.UpperCamel, label: "大驼峰", example: "UserName"},
	{style: naming.Snake, label: "下划线", example: "user_name"},
	{style: naming.Constant, label: "常量", example: "USER_NAME"},
	{style: naming.Kebab, label: "短横线", example: "user-name"},
}

func (v *View) renderTextProcessing(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings
	v.mu.Unlock()

	renderSettingsHeading(c, p, "文本与复制", "", settingsPageTitleSize)

	renderSettingsSection(c, p, "翻译前处理", "只影响翻译，润色、总结和自定义模式使用原文", func() {
		renderSwitchRow(c, p, "自动拆分标识符", "英文输入自动识别 camelCase / snake_case / kebab-case 并拆词后翻译", "切换自动拆分标识符", cfg.Translation.Input.SplitIdentifiers, true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.SplitIdentifiers = on })
		})
		renderSwitchRow(c, p, "自动去除代码注释符号", "去掉 //、/* … */ 和 # 等注释符号，保留注释正文", "切换自动去除代码注释符号", cfg.Translation.Input.StripCommentMarkers, true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.StripCommentMarkers = on })
		})
		renderSwitchRow(c, p, "自动将换行符替换为空格", "将换行处合并为一个空格", "切换自动将换行符替换为空格", cfg.Translation.Input.FlattenNewlines, true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.FlattenNewlines = on })
		})
		renderSwitchRow(c, p, "自动去除 Markdown 格式", "去掉常见的标题、列表、链接和强调标记，保留文字", "切换自动去除 Markdown 格式", cfg.Translation.Input.StripMarkdown, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.StripMarkdown = on })
		})
	})

	renderSettingsSection(c, p, "命名与复制格式", "英语译文下方会显示已开启的复制格式", func() {
		for i, opt := range settingsCopyFormats {
			divider := i < len(settingsCopyFormats)-1

			ui.Column(c.Key(opt.style)).FillWidth().Children(func() {
				enabled := slices.Contains(cfg.Translation.CopyFormats, opt.style)
				toggle := func() {
					v.changeSetting(func(next *config.Settings) {
						formats := next.Translation.CopyFormats
						if enabled {
							formats = slices.DeleteFunc(formats, func(s string) bool { return s == opt.style })
						} else {
							formats = append(formats, opt.style)
						}
						next.Translation.CopyFormats = formats
					})
				}
				ui.Row(c).Cursor(ui.CursorPointer).OnClick(toggle).FillWidth().Padding(10, 16).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, opt.label).FontSize(13).FontWeight(500).TextColor(p.fg).Width(76)
					ui.Row(c).Padding(3, 9).Radius(6).Background(p.field).Children(func() {
						ui.Text(c, opt.example).Font("monospace").FontSize(11).TextColor(p.muted).SingleLine()
					})
					ui.Spacer(c)
					on := enabled
					ui.Switch(c, &on).Label("切换" + opt.label).OnClick(toggle)
				})
				if divider {
					ui.Box(c).FillWidth().Height(1).Background(p.border)
				}
			})
		}
	})
}
