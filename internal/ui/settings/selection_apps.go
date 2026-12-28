package settings

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/ui/shared"
)

// Use the same writer as the settings window so pending edits survive a toolbar exclusion.
func (v *View) DisableSelectionApp(app config.SelectionApp) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	next := v.settings.Clone()
	next.Selection.AppFilter.SetAppListed(app, next.Selection.AppFilter.Mode != config.FilterInclude)
	v.enqueueSaveLocked(next)
}

func selectionAppTooltip(label ui.Element, app config.SelectionApp) {
	if app.Name == app.ID {
		label.TooltipTruncated()
	} else {
		cut := label.Truncated()
		label.Tooltip(func() string {
			if cut.Get() {
				return app.Name + " · " + app.ID
			}
			return app.ID
		})
	}
}

func (v *View) renderAppFilter(p settingsPalette, s config.SelectionAppFilter) {
	renderSettingsSection(p, "应用过滤", "", func() {
		help := "仅影响自动划词，仍可使用快捷键翻译"
		if s.Mode == config.FilterInclude && len(s.Apps()) == 0 {
			help = "尚未添加应用，工具栏不会自动显示"
		}
		renderSettingRow(p, "生效范围", help, true, func() {
			renderSelect(p, s.Mode, []config.AppFilterMode{config.FilterExclude, config.FilterInclude}, func(mode config.AppFilterMode) string {
				if mode == config.FilterInclude {
					return "仅在指定应用中启用"
				}
				return "排除指定应用"
			}, selectOptions{label: "选择划词生效范围", popup: "划词生效范围", width: 176}, func(mode config.AppFilterMode) {
				v.changeSetting(func(next *config.Settings) { next.Selection.AppFilter.Mode = mode })
			})
		})
		ui.Row().Key("apps").Style(style.Width(style.Fill), style.Padding(12, 16), style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
			for _, app := range s.Apps() {
				ui.Row().Key(app.ID).Style(style.Height(28), style.Padding(0, 3, 0, 10), style.Gap(3), style.Align(style.Center), style.Radius(7), style.Background(p.control)).Children(func() {
					name := ui.Text(app.Name).Style(style.FontSize(13), style.TextColor(p.fg), style.SingleLine(true), style.MaxWidth(200), style.Ellipsis("…"))
					selectionAppTooltip(name, app)
					remove := ui.ButtonBase().Group().Style(style.Width(22), style.Height(22), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label("移除" + app.Name).Tooltip("移除" + app.Name)
					remove.Style(style.Hover(style.Background(p.pill)))
					remove.OnClick(func() {
						v.changeSetting(func(next *config.Settings) { next.Selection.AppFilter.SetAppListed(app, false) })
					}).Children(func() {
						ui.Icon(shared.CloseIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.muted), style.GroupHover(style.TextColor(p.fg)))
					})
				})
			}

			add := ui.ButtonBase().Key("add-app").Style(style.Height(28), style.Padding(0, 9), style.Radius(7), style.BorderWidth(1), style.BorderColor(p.btnBorder), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label("添加应用")

			add.Style(style.Hover(style.Background(p.btnHover)))
			add.OnClick(func() { v.loadSelectionApps(RunningApps) }).Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(shared.PlusIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.fg))

					ui.Text("添加应用").Style(style.FontSize(13), style.TextColor(p.fg))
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
	v.publish()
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
		v.notify()
	}()
}

func (v *View) renderAppPicker(p settingsPalette) {
	picker := setting(v, func() *appPicker { return v.picker })
	ui.DynamicOn(picker.Get, func(d *appPicker) {
		if d == nil {
			return
		}
		type results struct {
			apps     []config.SelectionApp
			selected map[string]bool
			busy     bool
			problem  string
		}
		choices := settingFunc(v, func() results { return results{slices.Clone(d.apps), maps.Clone(d.selected), d.busy, d.problem} }, func(a, b results) bool {
			return a.busy == b.busy && a.problem == b.problem && slices.Equal(a.apps, b.apps) && maps.Equal(a.selected, b.selected)
		})
		query := ui.NewSignal(d.query)
		scroll := ui.NewScrollState()
		ui.Watch(query.Get, func(value, _ string) {
			scroll.ScrollTo(0, 0)
			v.mu.Lock()
			d.query = value
			v.mu.Unlock()
		})
		filter := settingFunc(v, func() config.SelectionSettings { return v.settings.Selection.Clone() }, config.SelectionSettings.Equal)
		closePicker := func() {
			defer v.publish()
			v.mu.Lock()
			if v.picker == d {
				v.picker = nil
			}
			v.mu.Unlock()
		}

		renderServiceDialog("选择应用", false, closePicker, func(_ int, h func() float32) {
			settingsTitle(p, "添加应用", 16)

			settingsTextInput(query).Placeholder("搜索应用名称或标识").Style(style.Width(style.Fill)).Label("搜索应用").AutoFocus()
			ui.Dynamic(func() {
				data := choices.Get()
				apps, selected, busy, problem := data.apps, data.selected, data.busy, data.problem
				s := filter.Get().AppFilter
				term := strings.ToLower(strings.TrimSpace(query.Get()))
				count := 0
				ui.ScrollView().TrackScroll(scroll).Key("apps").Style(style.Width(style.Fill), style.Height(func() float32 { return min(260, max(72, h()-205)) })).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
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

							checked := ui.NewSignal(on)
							checkbox := ui.Checkbox(checked, app.Name).Key(id).Disabled(added || busy).Style(style.MinHeight(28))
							selectionAppTooltip(checkbox, app)
							checkbox.OnChange(func() {
								defer v.publish()
								v.mu.Lock()
								if v.picker == d && !d.busy {
									d.selected[id] = checked.Peek()
								}
								v.mu.Unlock()
							})
						}
						if !found {
							hint := "未找到应用，可从文件选择"
							if busy {
								hint = "正在读取应用…"
							}
							settingsDescription(hint, p.muted)
						}
					})
				})

				if problem != "" {
					ui.Text(problem).Style(style.FontSize(12), style.TextColor(p.error))
				}
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					p.button("从文件选择…", busy, func() { v.loadSelectionApps(AppFiles) })
					if count > 0 {
						settingsDescription(fmt.Sprintf("已选 %d 个应用", count), p.muted)
					}
					ui.Spacer()
					p.button("取消", false, closePicker)
					p.button("添加", count == 0 || busy, func() {
						defer v.publish()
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
		})
	})
}
