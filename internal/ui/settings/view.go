package settings

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Tab string

const (
	TabGeneral   Tab = "general"
	TabSelection Tab = "selection"
	TabBehavior  Tab = "behavior"
	TabServices  Tab = "services"
	TabOCR       Tab = "ocr"
	TabSpeech    Tab = "speech"
	TabPlugins   Tab = "plugins"
	TabHotkeys   Tab = "hotkeys"
	TabText      Tab = "text"

	DefaultTab = TabBehavior
)

type settingsNavItem struct {
	id           Tab
	label        string
	groupHeading string
}

var settingsNavItems = []settingsNavItem{
	{id: TabBehavior, label: "翻译偏好", groupHeading: "翻译"},
	{id: TabServices, label: "翻译服务"},
	{id: TabText, label: "文本与复制"},

	{id: TabSelection, label: "划词辅助", groupHeading: "取词与识别"},
	{id: TabOCR, label: "文字识别"},
	{id: TabSpeech, label: "语音合成"},

	{id: TabGeneral, label: "通用", groupHeading: "应用"},
	{id: TabPlugins, label: "插件"},
	{id: TabHotkeys, label: "快捷键"},
}

const (
	settingsContentPadding   = 24
	settingsPageGap          = 16
	settingsSectionGap       = 8
	settingsHeadingGap       = 4
	settingsPageTitleSize    = 18
	settingsSectionTitleSize = 16
)

func (v *View) Render() {
	v.render(runtime.GOOS)
}

func (v *View) render(goos string) {
	c := ui.Current()
	v.mount(c)
	active := setting(v, func() Tab { return v.activeTab })
	backupBusy := setting(v, func() bool { return v.backupCancel != nil })
	history := setting(v, func() *historyConfirmation { return v.historyPrompt })
	scrolls := make(map[Tab]*ui.ScrollState)
	for _, item := range settingsNavItems {
		scrolls[item.id] = ui.NewScrollState()
	}
	p := settingsColors
	c.Root().Style(s.Background(p.panel), s.Padding(0)).Children(func() {
		ui.Themed(currentSettingsTheme).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Disabled(backupBusy).Children(func() {
				v.renderSidebar(p, active)
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.border))
				ui.DynamicOn(active.Get, func(tab Tab) {
					if tab == TabServices {
						v.renderServices(p)
						return
					}
					ui.ScrollView().TrackScroll(scrolls[tab]).Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(settingsContentPadding), s.Gap(settingsPageGap)).Children(func() {
							switch tab {
							case TabGeneral:
								v.renderGeneral(p)
							case TabSelection:
								v.renderSelection(p)
							case TabBehavior:
								v.renderBehavior(p)
							case TabPlugins:
								v.renderPlugins(p)
							case TabSpeech:
								v.renderSpeech(p, goos)
							case TabOCR:
								v.renderOCR(p, goos)
							case TabHotkeys:
								v.renderHotkeys(p)
							case TabText:
								v.renderTextProcessing(p)
							}
						})
					})
				})
			})
			ui.Dynamic(func() {
				switch active.Get() {
				case TabPlugins:
					v.renderPluginDialog(p)
				case TabSpeech:
					v.renderSpeechDialog(p)
				case TabOCR:
					v.renderOCRDialog(p)
				case TabSelection:
					v.renderAppPicker(p)
				}
			})
			ui.Dynamic(func() {
				if history.Get() != nil {
					v.renderHistoryConfirmation(p)
				}
			})
			v.renderAddServiceDialog(p)
			v.renderDeleteServiceConfirmation(p)
			v.renderBackupForm(p)
		})
	})
}

func (v *View) renderSidebar(p settingsPalette, active *ui.Signal[Tab]) {
	selected := ui.NewSelector(active)
	type drafts struct{ behavior, services bool }
	dirty := setting(v, func() drafts {
		behavior, services := v.unsavedPagesLocked()
		return drafts{behavior, services}
	})
	ui.Column().Style(s.Width(164), s.Height(s.Fill), s.Background(p.sidebar), s.Padding(16, 12), s.Gap(3)).Children(func() {
		for i, item := range settingsNavItems {
			if item.groupHeading != "" {
				if i > 0 {
					ui.Box().Style(s.Height(8))
				}
				ui.Row().Style(s.Padding(4, 10)).Children(func() {
					ui.Text(item.groupHeading).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.muted))
				})
			}
			isActive := func() bool { return selected.Is(item.id) }
			ui.ButtonBase().Label(item.label).
				Style(s.Cursor(s.CursorPointer), s.Width(s.Fill), s.Radius(7), s.Padding(9, 9),
					s.Hover(s.Background(p.rowHover)),
					s.When(isActive, s.Background(p.selectedRow), s.Hover())).
				OnClick(func() { v.SetActiveTab(item.id) }).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
						ui.Box().Style(s.Width(3), s.Height(14), s.Radius(999), s.Background(s.Transparent),
							s.When(isActive, s.Background(p.accent)))
						ui.Text(item.label).Style(s.FontSize(13), s.FontWeight(400), s.TextColor(p.fg), s.SingleLine(true),
							s.When(isActive, s.FontWeight(600), s.TextColor(p.accentText)))
						if item.id == TabBehavior || item.id == TabServices {
							ui.Show(func() bool {
								d := dirty.Get()
								return !isActive() && (item.id == TabBehavior && d.behavior || item.id == TabServices && d.services)
							}, func() {
								ui.Spacer()
								ui.Text("未保存").Style(s.FontSize(11), s.TextColor(p.accentText), s.SingleLine(true))
							})
						}
					})
				})
		}
	})
}
