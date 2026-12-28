package settings

import (
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

func (v *View) renderGeneral(p settingsPalette) {
	type loginState struct{ open, known, saving bool }
	login := setting(v, func() loginState {
		open := v.settings.App.OpenAtLogin
		if v.openAtLogin != nil && !v.savingOpenAtLogin {
			open = *v.openAtLogin
		}
		return loginState{open, v.actions.ReadOpenAtLogin == nil || v.openAtLogin != nil, v.savingOpenAtLogin}
	})
	tray := setting(v, func() string { return v.settings.App.TrayClickAction })
	autoUpdate := setting(v, func() bool { return v.settings.App.AutoUpdate })
	renderSettingsHeading(p, "通用", "", settingsPageTitleSize)

	renderSettingsSection(p, "应用", "", func() {
		renderSettingRow(p, "主题", "", true, func() {
			values := []string{config.ThemeSystem, config.ThemeLight, config.ThemeDark}
			selected := setting(v, func() int { return slices.Index(values, v.settings.Appearance.Theme) })
			options := []segmentOption{{label: "系统"}, {label: "浅色"}, {label: "深色"}}

			renderSegments(p, "主题", selected, false, options, func(index int) {
				v.changeSetting(func(next *config.Settings) { next.Appearance.Theme = values[index] })
			})
		})
		ui.DynamicOn(login.Get, func(cfg loginState) {
			renderSwitchRow(p, "开机自启", "登录后常驻托盘", "切换开机自启", ui.NewSignal(cfg.open), true, !cfg.known || cfg.saving, func(on bool) {
				v.mu.Lock()
				defer v.unlockAndPublish()
				v.enqueueOpenAtLoginLocked(on)
			})
		})
		renderSettingRow(p, "点击托盘图标", "左键点击托盘图标时执行，右键打开菜单", true, func() {
			renderBoundSelect(p, tray, config.TrayClickActions, trayClickActionLabel, selectOptions{
				label: "选择点击托盘图标动作", popup: "点击托盘图标选项", width: 176,
			}, func(action string) {
				v.changeSetting(func(next *config.Settings) { next.App.TrayClickAction = action })
			})
		})

		renderSwitchRow(p, "自动检查更新", "", "切换自动检查更新", autoUpdate, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.App.AutoUpdate = on })
		})
	})
	type historyState struct {
		cfg  config.HistorySettings
		busy bool
	}
	history := setting(v, func() historyState { return historyState{v.settings.History, v.historyBusy} })
	ui.DynamicOn(history.Get, func(h historyState) { v.renderHistorySettings(p, h.cfg) })
	v.renderBackupSettings(p)
	if version := mygo.App.Version(); version != "" {
		ui.Text("Sotto v"+version).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(12), s.TextColor(p.muted))
	}
}
