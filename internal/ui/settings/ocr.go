package settings

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func (v *View) renderOCR(c *ui.Context, p settingsPalette, goos string) {
	renderSettingsHeading(c, p, "文字识别", "截图识字和截图翻译使用同一引擎，框选的图片只在本机识别", settingsPageTitleSize)
	renderSettingsSection(c, p, "识别引擎", "", func() {
		if goos == "darwin" {
			renderSettingRow(c, p, "Apple Vision", "使用 macOS 内置的文字识别功能", false, func() {
				ui.Text(c, "使用中").FontSize(12).TextColor(p.accentText)
			})
			return
		}
		v.mu.Lock()
		current := v.settings.OCR.Engine
		v.mu.Unlock()
		selected := current
		option := func(id, name, help string, divider bool) {
			choose := func() {
				if current != id {
					v.changeSetting(func(next *config.Settings) { next.OCR.Engine = id })
				}
			}
			row := renderSettingRow(c.Key(id), p, name, help, divider, func() {
				ui.Radio(c, &selected, id, "").Label("使用 " + name).Cursor(ui.CursorPointer).OnClick(choose)
			})
			row.Cursor(ui.CursorPointer).OnClick(choose)
		}
		ui.RadioGroup(c, func() {
			option(config.EnginePPOCR, "PP-OCR v6 Small（推荐）", "支持中文、英文、日文等多种语言，启动失败时自动使用 Windows OCR", true)
			option(config.EngineWinRT, "Windows OCR", "使用系统已安装的 OCR 语言包识别文字", false)
		}).FillWidth().Gap(0).Label("识别引擎")
	})
}
