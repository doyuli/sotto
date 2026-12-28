package settings

import (
	"slices"

	s "github.com/egoist/mygo/style"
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

func (v *View) renderTextProcessing(p settingsPalette) {
	renderSettingsHeading(p, "文本与复制", "", settingsPageTitleSize)

	renderSettingsSection(p, "翻译前处理", "只影响翻译，润色、总结和自定义模式使用原文", func() {
		renderSwitchRow(p, "自动拆分标识符", "英文输入自动识别 camelCase / snake_case / kebab-case 并拆词后翻译", "切换自动拆分标识符", setting(v, func() bool { return v.settings.Translation.Input.SplitIdentifiers }), true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.SplitIdentifiers = on })
		})
		renderSwitchRow(p, "自动去除代码注释符号", "去掉 //、/* … */ 和 # 等注释符号，保留注释正文", "切换自动去除代码注释符号", setting(v, func() bool { return v.settings.Translation.Input.StripCommentMarkers }), true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.StripCommentMarkers = on })
		})
		renderSwitchRow(p, "自动将换行符替换为空格", "将换行处合并为一个空格", "切换自动将换行符替换为空格", setting(v, func() bool { return v.settings.Translation.Input.FlattenNewlines }), true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.FlattenNewlines = on })
		})
		renderSwitchRow(p, "自动去除 Markdown 格式", "去掉常见的标题、列表、链接和强调标记，保留文字", "切换自动去除 Markdown 格式", setting(v, func() bool { return v.settings.Translation.Input.StripMarkdown }), false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Input.StripMarkdown = on })
		})
	})
	renderSettingsSection(p, "命名与复制格式", "英语译文下方会显示已开启的复制格式", func() {
		for i, opt := range settingsCopyFormats {
			divider := i < len(settingsCopyFormats)-1

			ui.Column().Key(opt.style).Style(s.Width(s.Fill)).Children(func() {
				enabled := setting(v, func() bool { return slices.Contains(v.settings.Translation.CopyFormats, opt.style) })
				toggle := func() {
					v.changeSetting(func(next *config.Settings) {
						formats := next.Translation.CopyFormats
						if slices.Contains(formats, opt.style) {
							formats = slices.DeleteFunc(formats, func(s string) bool { return s == opt.style })
						} else {
							formats = append(formats, opt.style)
						}
						next.Translation.CopyFormats = formats
					})
				}
				ui.Row().Style(s.Cursor(s.CursorPointer), s.Width(s.Fill), s.Padding(10, 16), s.Align(s.Center), s.Gap(12)).OnClick(toggle).Children(func() {
					ui.Text(opt.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg), s.Width(76))

					ui.Row().Style(s.Padding(3, 9), s.Radius(6), s.Background(p.field)).Children(func() {
						ui.Text(opt.example).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
					})
					ui.Spacer()

					ui.Switch(enabled, "").Label("切换" + opt.label).OnChange(toggle)
				})
				if divider {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border))
				}
			})
		}
	})
}
