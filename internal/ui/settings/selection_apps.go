package settings

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/ui/shared"
)

// Use the same writer as the settings window so pending edits survive a toolbar exclusion.
func (v *View) DisableSelectionApp(app config.SelectionApp) {
	v.changeSetting(func(next *config.Settings) {
		next.Selection.AppFilter.SetAppListed(app, next.Selection.AppFilter.Mode != config.FilterInclude)
	})
}

func selectionAppTooltip(label ui.Element, app config.SelectionApp) {
	if app.Name == app.ID {
		tooltipIfTruncated(label, app.ID)
	} else if label.Truncated() {
		label.Tooltip(app.Name + " · " + app.ID)
	} else {
		label.Tooltip(app.ID)
	}
}

func (v *View) renderAppFilter(c *ui.Context, p settingsPalette, s config.SelectionAppFilter) {
	renderSettingsSection(c, p, "应用过滤", "", func() {
		help := "仅影响自动划词，仍可使用快捷键翻译"
		if s.Mode == config.FilterInclude && len(s.Apps()) == 0 {
			help = "尚未添加应用，工具栏不会自动显示"
		}
		renderSettingRow(c, p, "生效范围", help, true, func() {
			renderSelect(c.Key("scope"), p, s.Mode, []config.AppFilterMode{config.FilterExclude, config.FilterInclude}, func(mode config.AppFilterMode) string {
				if mode == config.FilterInclude {
					return "仅在指定应用中启用"
				}
				return "排除指定应用"
			}, selectOptions{label: "选择划词生效范围", popup: "划词生效范围", width: 176}, func(mode config.AppFilterMode) {
				v.changeSetting(func(next *config.Settings) { next.Selection.AppFilter.Mode = mode })
			})
		})
		ui.Row(c.Key("apps")).FillWidth().Padding(12, 16).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			for _, app := range s.Apps() {
				key := c.Key(app.ID)
				ui.Row(key).Height(28).Padding(0, 3, 0, 10).Gap(3).AlignItems(ui.Center).Radius(7).Background(p.control).Children(func() {
					name := ui.Text(key, app.Name).FontSize(13).TextColor(p.fg).SingleLine().MaxWidth(200).Ellipsis("…")
					selectionAppTooltip(name, app)
					remove := ui.ButtonBase(key).Size(22, 22).Radius(5).Center().Label("移除" + app.Name).Tooltip("移除" + app.Name).Cursor(ui.CursorPointer)
					ink := p.muted
					if remove.Hovered() {
						remove.Background(p.pill)
						ink = p.fg
					}
					remove.OnClick(func() {
						v.changeSetting(func(next *config.Settings) { next.Selection.AppFilter.SetAppListed(app, false) })
					}).Children(func() { ui.Icon(key, shared.CloseIcon).Size(14, 14).TextColor(ink) })
				})
			}
			add := ui.ButtonBase(c.Key("add-app")).Height(28).Padding(0, 9).Radius(7).Border(1, p.btnBorder).Label("添加应用").Center().Cursor(ui.CursorPointer)
			if add.Hovered() {
				add.Background(p.btnHover)
			}
			add.OnClick(func() { v.loadSelectionApps(RunningApps) }).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, shared.PlusIcon).Size(14, 14).TextColor(p.fg)
					ui.Text(c, "添加应用").FontSize(13).TextColor(p.fg)
				})
			})
		})
	})
}

type SelectionAppSource uint8

const (
	RunningApps SelectionAppSource = iota
	AppFiles
)

type appPicker struct {
	apps     []config.SelectionApp
	selected map[string]bool
	query    string
	busy     bool
	problem  string
}

func (v *View) loadSelectionApps(source SelectionAppSource) {
	v.mu.Lock()
	if source == RunningApps {
		v.picker = &appPicker{selected: map[string]bool{}}
	}
	d := v.picker
	if d == nil || d.busy {
		v.mu.Unlock()
		return
	}
	d.busy = true
	d.problem = ""
	v.mu.Unlock()
	go func() {
		var apps []config.SelectionApp
		var err error
		if v.actions.SelectionApps != nil {
			apps, err = v.actions.SelectionApps(source)
		}
		v.mu.Lock()
		if v.disposed || v.picker != d {
			v.mu.Unlock()
			return
		}
		d.busy = false
		if err != nil {
			d.problem = "无法获取正在运行的应用，请从文件选择"
			if source == AppFiles {
				d.problem = "无法读取应用，请重新选择"
			}
		}
		for _, app := range apps {
			id := app.Key()
			if id == "" {
				continue
			}
			if _, ok := d.selected[id]; !ok {
				if app.Name == "" {
					app.Name = app.ID
				}
				d.apps = append(d.apps, app)
				d.selected[id] = false
			}
			if source == AppFiles {
				d.selected[id] = true
			}
		}
		slices.SortFunc(d.apps, func(a, b config.SelectionApp) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		v.mu.Unlock()
		v.invalidate()
	}()
}

func (v *View) renderAppPicker(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	d := v.picker
	if d == nil {
		v.mu.Unlock()
		return
	}
	apps, selected := slices.Clone(d.apps), maps.Clone(d.selected)
	busy, problem := d.busy, d.problem
	s := v.settings.Selection.AppFilter
	v.mu.Unlock()
	closePicker := func() {
		v.mu.Lock()
		if v.picker == d {
			v.picker = nil
		}
		v.mu.Unlock()
	}

	renderServiceDialog(c.Key("app-picker"), p, "选择应用", false, closePicker, func(_, h float32) {
		settingsTitle(c, p, "添加应用", 16)
		settingsTextInput(c.Key("search"), &d.query).FillWidth().Label("搜索应用").Placeholder("搜索应用名称或标识").AutoFocus()
		term := strings.ToLower(strings.TrimSpace(d.query))
		count := 0
		ui.Scroll(c.Key("apps")).FillWidth().Height(min(float32(260), max(float32(72), h-205))).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				found := false
				for _, app := range apps {
					id := app.Key()
					added := s.ListsApp(app.ID)
					on := added || selected[id]
					if on && !added {
						count++
					}
					if !strings.Contains(strings.ToLower(app.Name), term) && !strings.Contains(strings.ToLower(app.ID), term) {
						continue
					}
					found = true
					checkbox := ui.Checkbox(c.Key(id), &on, app.Name).Disabled(added || busy).MinHeight(28)
					selectionAppTooltip(checkbox, app)
					checkbox.OnClick(func() {
						v.mu.Lock()
						d.selected[id] = on
						v.mu.Unlock()
					})
				}
				if !found {
					hint := "未找到应用，可从文件选择"
					if busy {
						hint = "正在读取应用…"
					}
					settingsDescription(c, hint, p.muted)
				}
			})
		})
		if problem != "" {
			ui.Text(c, problem).FontSize(12).TextColor(p.error)
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			p.button(c, "从文件选择…", busy, func() { v.loadSelectionApps(AppFiles) })
			if count > 0 {
				settingsDescription(c, fmt.Sprintf("已选 %d 个应用", count), p.muted)
			}
			ui.Spacer(c)
			p.button(c, "取消", false, closePicker)
			p.button(c, "添加", count == 0 || busy, func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				if v.picker != d || d.busy {
					return
				}
				next := v.settings.Clone()
				for _, app := range d.apps {
					if d.selected[app.Key()] {
						next.Selection.AppFilter.SetAppListed(app, true)
					}
				}
				v.picker = nil
				v.enqueueSaveLocked(next)
			})
		})
	})
}
