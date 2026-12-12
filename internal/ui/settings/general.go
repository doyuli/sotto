package settings

import (
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

var trayClickActionLabels = map[string]string{
	config.TrayActionPanel:    "翻译面板",
	config.TrayActionOcr:      "截图翻译",
	config.TrayActionHistory:  "翻译历史",
	config.TrayActionMenu:     "托盘菜单",
	config.TrayActionSettings: "设置",
}

func trayClickActionLabel(action string) string {
	if label, ok := trayClickActionLabels[action]; ok {
		return label
	}
	return trayClickActionLabels[config.TrayActionPanel]
}

func (v *View) renderGeneral(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings
	openAtLogin, savingOpenAtLogin := cfg.App.OpenAtLogin, v.savingOpenAtLogin
	loginStateKnown := v.actions.ReadOpenAtLogin == nil || v.openAtLogin != nil
	if v.openAtLogin != nil && !savingOpenAtLogin {
		openAtLogin = *v.openAtLogin
	}
	v.mu.Unlock()

	renderSettingsHeading(c, p, "通用", "", settingsPageTitleSize)

	renderSettingsSection(c, p, "应用", "", func() {
		renderSettingRow(c, p, "主题", "", true, func() {
			values := []string{config.ThemeSystem, config.ThemeLight, config.ThemeDark}
			selected := slices.Index(values, cfg.Appearance.Theme)
			options := []segmentOption{{label: "系统"}, {label: "浅色"}, {label: "深色"}}
			if index := renderSegments(c.Key("theme"), p, "主题", selected, false, options); index >= 0 {
				v.changeSetting(func(next *config.Settings) { next.Appearance.Theme = values[index] })
			}
		})
		renderSwitchRow(c, p, "开机自启", "登录后常驻托盘", "切换开机自启", openAtLogin, true, !loginStateKnown || savingOpenAtLogin, func(on bool) {
			v.mu.Lock()
			defer v.mu.Unlock()
			v.enqueueOpenAtLoginLocked(on)
		})
		renderSettingRow(c, p, "点击托盘图标", "左键点击托盘图标时执行，右键打开菜单", true, func() {
			renderSelect(c.Key("tray-click-action"), p, cfg.App.TrayClickAction, config.TrayClickActions, trayClickActionLabel, selectOptions{
				label: "选择点击托盘图标动作", popup: "点击托盘图标选项", width: 176,
			}, func(action string) {
				v.changeSetting(func(next *config.Settings) { next.App.TrayClickAction = action })
			})
		})

		renderSwitchRow(c, p, "自动检查更新", "", "切换自动检查更新", cfg.App.AutoUpdate, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.App.AutoUpdate = on })
		})
	})
	v.renderHistorySettings(c, p, cfg.History)
	v.renderBackupSettings(c, p)
	if version := mygo.App.Version(); version != "" {
		ui.Text(c, "Sotto v"+version).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(p.muted)
	}
}
