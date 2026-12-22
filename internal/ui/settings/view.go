package settings

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

type Tab string

const (
	TabGeneral   Tab = "general"
	TabSelection Tab = "selection"
	TabBehavior  Tab = "behavior"
	TabServices  Tab = "services"
	TabOCR       Tab = "ocr"
	TabHotkeys   Tab = "hotkeys"
	TabText      Tab = "text"
)

type settingsNavItem struct {
	id    Tab
	label string
}

var settingsNavItems = []settingsNavItem{
	{id: TabGeneral, label: "通用"},
	{id: TabBehavior, label: "翻译行为"},
	{id: TabSelection, label: "划词辅助"},
	{id: TabServices, label: "翻译服务"},
	{id: TabOCR, label: "文字识别"},
	{id: TabHotkeys, label: "快捷键"},
	{id: TabText, label: "文本处理"},
}

const (
	settingsFieldHeight      = 30
	settingsContentPadding   = 24
	settingsPageGap          = 16
	settingsSectionGap       = 8
	settingsHeadingGap       = 4
	settingsPageTitleSize    = 18
	settingsSectionTitleSize = 16
)

func (v *View) Render(c *ui.Context) {
	v.render(c, runtime.GOOS)
}

func (v *View) render(c *ui.Context, goos string) {
	p := settingsPaletteForTheme(c.Theme())
	c.SetTheme(p.theme)

	v.mu.Lock()
	toastMsg := v.pendingToast
	v.pendingToast = ""
	active := v.activeTab
	backupBusy := v.backupCancel != nil
	v.mu.Unlock()

	if toastMsg != "" {
		c.Toast(toastMsg)
	}

	c.Root().Background(p.panel).Padding(0).Children(func() {
		ui.Row(c).Fill().Disabled(backupBusy).Children(func() {
			v.renderSidebar(c, p, active)
			ui.Box(c).Width(1).FillHeight().Background(p.border)
			if active == TabServices {
				v.renderServices(c, p)
			} else {
				// Keep the position on the window, even while another page replaces its scroll container.
				scroll := ui.Local(c.Root(), active, func() ui.ScrollState { return ui.ScrollState{} })
				ui.Scroll(c.Key(active)).TrackScroll(scroll).Grow(1).FillHeight().Children(func() {
					ui.Column(c).FillWidth().Padding(settingsContentPadding).Gap(settingsPageGap).Children(func() {
						switch active {
						case TabGeneral:
							v.renderGeneral(c, p)
						case TabSelection:
							v.renderSelection(c, p)
						case TabBehavior:
							v.renderBehavior(c, p)
						case TabOCR:
							v.renderOCR(c, p, goos)
						case TabHotkeys:
							v.renderHotkeys(c, p)
						case TabText:
							v.renderTextProcessing(c, p)
						}
					})
				})
			}
		})
		if active == TabOCR {
			v.renderOCRDialog(c, p)
		}
		if active == TabSelection {
			v.renderAppPicker(c, p)
		}
		v.renderHistoryConfirmation(c, p)
		v.renderAddServiceDialog(c, p)
		v.renderDeleteServiceConfirmation(c, p)
		v.renderBackupForm(c, p)
	})
}

func (v *View) renderSidebar(c *ui.Context, p settingsPalette, active Tab) {
	v.mu.Lock()
	globalDirty, servicesDirty := v.unsavedPagesLocked()
	v.mu.Unlock()
	ui.Column(c).Width(164).FillHeight().Background(p.sidebar).Padding(16, 12).Gap(4).Children(func() {
		for _, item := range settingsNavItems {
			isActive := item.id == active
			dirty := (item.id == TabBehavior && globalDirty) || (item.id == TabServices && servicesDirty)
			btn := ui.ButtonBase(c).
				Label(item.label).
				Cursor(ui.CursorPointer).
				FillWidth().
				Radius(7).
				Padding(8, 10)
			if isActive {
				btn.Background(p.selectedRow)
			} else if btn.Hovered() {
				btn.Background(p.rowHover)
			}
			if btn.Clicked() {
				v.SetActiveTab(item.id)
			}
			btn.Children(func() {
				color := p.muted
				weight := 400
				if isActive {
					color = p.accentText
					weight = 600
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					barColor := ui.Transparent
					if isActive {
						barColor = p.accent
					}
					ui.Box(c).Size(3, 14).Radius(999).Background(barColor)
					ui.Text(c, item.label).FontSize(13).FontWeight(weight).TextColor(color).SingleLine()
					if !isActive && dirty {
						ui.Spacer(c)
						ui.Text(c, "未保存").FontSize(11).TextColor(p.accentText).SingleLine()
					}
				})
			})
		}
	})
}
