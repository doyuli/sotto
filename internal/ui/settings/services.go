package settings

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/keys"
	"sotto/internal/ui/shared"
)

type serviceListState struct {
	enabled, pending, disabled                                   []string
	selected, problem, removeLabel                               string
	loaded, reading, canDelete, missing, loadUsage, refreshMDict bool
}

func (v *View) renderServices(p settingsPalette) {
	list := snapshot(v, func() serviceListState {
		loaded := v.credentialsLoaded
		credErr := v.credentialErrors[""]
		readingCredentials := v.credentialReads[""]
		loading := !loaded && readingCredentials && credErr == ""
		cfg := v.settings

		var enabledNames, configuredDisabled, keylessDisabled, pending []string
		for _, svc := range cfg.Services.IDs() {
			item := cfg.Services.Find(svc)
			if item.Provider == "plugin" && (!item.Supported() || !item.Enabled && !v.serviceReadinessLocked(svc).ready) {
				pending = append(pending, svc)
				continue
			}
			if !cfg.Services.KnowsService(svc) {
				continue
			}
			if v.serviceOnLocked(svc) {
				enabledNames = append(enabledNames, svc)
				continue
			}
			// Keep available rows together so later enabled rows cannot push them down.
			if loading {
				continue
			}
			keyless := len(credentialFieldsFor(svc)) == 0
			if (!loaded && !keyless && !slices.Contains(v.credentials.Configured, svc)) || v.needsServiceSetupLocked(svc) {
				continue
			}
			if !keyless && !v.hasServiceCredentialsLocked(svc) && loaded {
				pending = append(pending, svc)
			} else if keyless && svc != "magpie" {
				keylessDisabled = append(keylessDisabled, svc)
			} else {
				configuredDisabled = append(configuredDisabled, svc)
			}
		}
		disabledNames := append(configuredDisabled, keylessDisabled...)

		var loadUsage, refreshMDict bool
		selected := v.selectedService
		inLeftList := slices.Contains(pending, selected) || slices.Contains(enabledNames, selected) || slices.Contains(disabledNames, selected)
		waitingForCredentials := !loaded && (loading || len(credentialFieldsFor(selected)) != 0)
		keepSelection := waitingForCredentials && cfg.Services.KnowsService(selected)
		if !inLeftList && !keepSelection {
			switch {
			case len(enabledNames) > 0:
				selected = enabledNames[0]
			case len(pending) > 0:
				selected = pending[0]
			case len(disabledNames) > 0:
				selected = disabledNames[0]
			default:
				selected = ""
			}
			v.selectedService = selected
			loadUsage = selected == "deepl" && slices.Contains(v.credentials.Stored, keys.DeeplKey) && cfg.Services.SupportsDeepLUsage()
			refreshMDict = selected == "dictionary"
		}

		canDelete := v.canDeleteServiceLocked(selected)
		label := "移除服务"
		if canDelete && selected != "" {
			label = "删除" + shared.ServiceDisplayName(cfg.Services, selected)
		}
		item := cfg.Services.Find(selected)
		return serviceListState{
			enabled: enabledNames, pending: pending, disabled: disabledNames,
			selected: selected, problem: credErr, loaded: loaded, reading: readingCredentials,
			canDelete: canDelete, removeLabel: label, missing: item != nil && item.PluginMissing(),
			loadUsage: loadUsage, refreshMDict: refreshMDict,
		}
	})
	ui.Watch(func() bool { return list.Get().loadUsage }, func(load, _ bool) {
		if load {
			v.loadDeeplUsageAsync()
		}
	})
	ui.Watch(func() bool { return list.Get().refreshMDict }, func(load, _ bool) {
		if load {
			v.RefreshMDictBooks()
		}
	})
	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Padding(settingsContentPadding), s.Gap(settingsPageGap)).Children(func() {
		type notice struct {
			problem string
			reading bool
		}
		ui.DynamicOn(func() notice {
			data := list.Get()
			return notice{data.problem, data.reading}
		}, func(n notice) {
			credErr, readingCredentials := n.problem, n.reading
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(settingsHeadingGap)).Children(func() {
					settingsTitle(p, "翻译服务", settingsPageTitleSize)
					message, color := "启用、排序和自动执行立即生效，其他修改请点击「保存配置」", p.muted
					if credErr != "" {
						message, color = credErr, p.error
					}
					subtitle := settingsDescription(message, color).Style(s.SingleLine(true), s.Ellipsis("…"))
					subtitle.TooltipTruncated()
				})
				if credErr != "" {
					p.button("重试", readingCredentials, v.RefreshCredentialsAsync)
				}
			})
		})
		ui.Row().Key("service-columns").Style(s.Grow(1), s.Width(s.Fill), s.Gap(14)).Children(func() {
			v.renderServicesMasterColumn(p, list)
			// A reorder or a failed enable toggle must leave the active editor mounted.
			type detail struct {
				id               string
				loading, missing bool
			}
			ui.DynamicOn(func() detail {
				data := list.Get()
				return detail{data.selected, data.selected == "" && !data.loaded && data.reading && data.problem == "", data.missing}
			}, func(d detail) {
				v.renderServicesDetailColumn(p, d.id, d.loading, d.missing)
			})
		})
	})
}

func (v *View) renderServicesMasterColumn(p settingsPalette, list *ui.Signal[serviceListState]) {
	c := ui.Current()
	focus := ui.NewSignal("")
	scroll := ui.NewScrollState()
	// On work areas narrower than the normal minimum, reserve room for
	// both the service name and the execution switch in the detail header.
	size := c.Size()
	listWidth := func() float32 { return min(224, max(172, size.Get().Width-448)) }

	ui.Column().Style(s.Width(listWidth), s.NoShrink(true), s.Height(s.Fill), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(design.CardRadius), s.Background(p.card), s.BorderWidth(1), s.BorderColor(p.border), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: p.cardShadow}), s.Overflow(s.Clip)).Children(func() {
			ui.ScrollView().TrackScroll(scroll).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(settingsSectionGap)).Children(func() {
					v.renderServiceGroups(p, focus, list)
				})
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center)).Children(func() {
			ui.Row().Key("master-actions").Style(s.Height(26), s.Radius(6), s.Background(p.btnFace), s.BorderWidth(1), s.BorderColor(p.btnBorder), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: p.btnShadow}), s.Overflow(s.Clip)).Children(func() {
				addBtn := ui.ButtonBase().Key("add-service").
					Label("添加服务").
					Tooltip("添加服务").
					Style(s.Width(30), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))

				addBtn.Style(s.Hover(s.Background(p.btnHover)))
				addBtn.OnClick(v.openAddService)
				addBtn.Children(func() {
					ui.Icon(shared.PlusIcon).Style(s.Width(12), s.Height(12), s.TextColor(p.fg))
				})

				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.divider))

				removeBtn := ui.ButtonBase().Key("remove-service").
					Label(func() string { return list.Get().removeLabel }).
					Tooltip("移除所选服务").
					Disabled(func() bool { return !list.Get().canDelete }).
					Style(s.Width(30), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))

				removeBtn.Style(s.When(func() bool { return list.Get().canDelete }, s.Hover(s.Background(p.btnHover))),
					ui.LiveOpacity(func() float32 {
						if list.Get().canDelete {
							return 1
						}
						return .35
					}))
				removeBtn.OnClick(func() { v.promptDeleteService(list.Peek().selected) })
				removeBtn.Children(func() {
					ui.Icon(shared.MinusIcon).Style(s.Width(12), s.Height(12), s.TextColor(p.fg))
				})
			})
		})
	})
}

func (v *View) renderServiceGroups(p settingsPalette, focus *ui.Signal[string], list *ui.Signal[serviceListState]) {
	// Moving switches between groups changes their focus bindings.
	// Within a group keep each row mounted through reorders and edits.
	type groups struct {
		enabled, pending, disabled []string
		loaded                     bool
	}
	ui.DynamicOnFunc(func() groups {
		data := list.Get()
		members := slices.Clone(data.enabled)
		slices.Sort(members)
		return groups{members, data.pending, data.disabled, data.loaded}
	}, func(g groups) {
		v.renderLeftEnabledGroup(p, focus, list)
		group := func(label string, names []string) {
			if len(names) == 0 {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.divider))
			v.renderLeftGroupHeader(p, label, len(names), "")
			ui.Column().Key(label).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, svc := range names {
					v.renderLeftServiceRow(p, focus, svc, nil)
				}
			})
		}
		group("待配置", g.pending)
		group("可启用", g.disabled)
	}, func(a, b groups) bool {
		return a.loaded == b.loaded && slices.Equal(a.enabled, b.enabled) && slices.Equal(a.pending, b.pending) && slices.Equal(a.disabled, b.disabled)
	})
}

func (v *View) renderLeftGroupHeader(p settingsPalette, title string, count int, hint string) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 6, 0, 6), s.Align(s.Center), s.Gap(6)).Children(func() {
		settingsTitle(p, title, settingsSectionTitleSize).Style(s.SingleLine(true))

		ui.Textf("· %d", count).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		if hint != "" && count > 0 {
			ui.Spacer()

			ui.Text(hint).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
		}
	})
}

func (v *View) renderLeftEnabledGroup(p settingsPalette, focus *ui.Signal[string], services *ui.Signal[serviceListState]) {
	displayEnabled, loaded := services.Peek().enabled, services.Peek().loaded
	title := "已启用"
	if !loaded {
		if len(displayEnabled) == 0 {
			return
		}
		title = "已确认启用"
	}
	v.renderLeftGroupHeader(p, title, len(displayEnabled), "拖动排序")
	if len(displayEnabled) == 0 {
		ui.Text("还没有启用的服务，可开启下方服务或点击左下角「+」添加").Style(s.Padding(6, 6), s.FontSize(12), s.LineHeight(1.45), s.TextColor(p.muted))
		return
	}
	// Reorder the keyed rows during the drag. The controller commits only
	// on a drop inside this group, after rechecking the enabled service set.
	order := ui.NewSignalFunc(displayEnabled, slices.Equal[[]string])
	ui.WatchFunc(func() []string { return services.Get().enabled }, func(ids, previous []string) {
		if previous != nil {
			v.mu.Lock()
			v.drag.clear()
			v.mu.Unlock()
			order.Set(ids)
		}
	}, slices.Equal[[]string])
	list := ui.Column().Style(s.Width(s.Fill), s.Gap(2))
	list.OnDrop(v.dropService)
	list.Children(func() {
		ui.For(order, func(id string) string { return id }, func(id string) {
			v.renderLeftServiceRow(p, focus, id, order)
		})
	})
	ui.OnCleanup(func() { v.mu.Lock(); v.drag.clear(); v.mu.Unlock() })
}

// Both settings lists drop onto a row. MoveItems inserts before an index,
// so crossing a lower row means inserting just past it.
func moveOntoRow[T any](items []T, from, to int) []T {
	if from < 0 || to < 0 || from == to {
		return items
	}
	if from < to {
		to++
	}
	return ui.MoveItems(items, []int{from}, to)
}

func (v *View) dropService(_ string, _ ui.Point) {
	v.mu.Lock()
	v.finishDragLocked()
	v.mu.Unlock()
	v.publish()
}

func (v *View) renderLeftServiceRow(p settingsPalette, focus *ui.Signal[string], svc string, order *ui.Signal[[]string]) {
	c := ui.Current()
	enabled := order != nil
	type badge struct {
		title, hint                        string
		mode                               config.PromptMode
		color                              s.Color
		busy, showSwitch, selected, plugin bool
	}
	info := setting(v, func() badge {
		item := v.settings.Services.Find(svc)
		if item == nil {
			return badge{}
		}
		credentialError := v.credentialErrors[svc] != "" || (v.credentialErrors[""] != "" &&
			len(credentialFieldsFor(svc)) > 0 && !v.hasServiceCredentialsLocked(svc))
		readiness := v.serviceReadinessLocked(svc)
		_, dirty := v.serviceDrafts[svc]
		busy := v.serviceSaving[svc]
		missingBook := svc == "dictionary" && slices.ContainsFunc(v.mdictBooks, func(book mdict.Book) bool { return book.Unavailable })
		subHint := ""
		subColor := p.muted
		switch {
		case busy:
			subHint = "正在保存…"
		case dirty:
			subHint, subColor = "有未保存的更改", p.accentText
		case credentialError:
			subHint, subColor = "凭证待确认", p.warning
		case readiness.problem != "":
			subHint = readiness.problem
		case !readiness.ready && !readiness.checking:
			subHint, subColor = "需补全凭证", p.warning
		case missingBook:
			subHint, subColor = "词典需定位", p.warning
		}

		showSwitch := !item.PluginMissing() && (enabled || (readiness.ready && !credentialError))
		return badge{title: item.DisplayName(), mode: v.settings.Services.PromptFor(svc).Mode, plugin: item.Provider == "plugin",
			selected: v.selectedService == svc, hint: subHint, color: subColor, busy: busy, showSwitch: showSwitch}
	})
	selected := ui.NewMemo(func() bool { return info.Get().selected })
	row := ui.ButtonBase().Label(func() string {
		b := info.Get()
		return shared.ResultTitle(b.title, b.mode)
	}).Style(
		s.Justify(s.Start), s.Width(s.Fill), s.MinHeight(34), s.Padding(5, 8), s.Radius(7), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Align(s.Center), s.Gap(7), s.Cursor(s.CursorPointer),
		s.When(selected, s.Background(p.selectedRow), s.BorderColor(p.selectedBorder), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: p.cardShadow})),
		s.When(func() bool { return !selected.Get() }, s.Hover(s.Background(p.rowHover))))
	row.OnClick(func() { v.selectService(svc) })
	if enabled {
		var displayOrder []string
		dragging := ui.NewSignal(false)
		row.Style(ui.Animate(&ui.Transition{Position: true, Animation: ui.Animation{Duration: design.StateTransition, Ease: ui.EaseOut}}), ui.LiveOpacity(func() float32 {
			if dragging.Get() {
				return .4
			}
			return 1
		}))
		row.Drag(svc).OnDragging(func(active bool) {
			dragging.Set(active)
			if active {
				displayOrder = order.Peek()
			} else {
				// OnDragging(false) precedes OnDrop. Only a cancelled drag still has a preview afterwards.
				c.Post(func() {
					v.mu.Lock()
					cancelled := v.drag.preview != nil
					v.drag.clear()
					v.mu.Unlock()
					if cancelled {
						order.Set(displayOrder)
					}
				})
			}
		})
		row.OnDrop(v.dropService).OnDragMove(func(source string, at ui.Point) {
			if source == svc {
				return
			}
			items := order.Peek()
			from, to := slices.Index(items, source), slices.Index(items, svc)
			if from < 0 || to < 0 {
				return
			}
			bounds := row.Bounds()
			y := at.Y
			localY := y - bounds.Y
			crossed := (from > to && localY <= bounds.H/2+2) || (from < to && localY >= bounds.H/2-2)
			v.mu.Lock()
			moved := y-v.drag.pointerY >= 1 || v.drag.pointerY-y >= 1
			if !crossed || v.drag.target == svc && !moved {
				v.mu.Unlock()
				return
			}
			next := moveOntoRow(items, from, to)
			v.drag = settingsDragState{preview: next, target: svc, pointerY: y}
			v.mu.Unlock()
			order.Set(next)
		})
	}
	row.Children(func() {
		if enabled {
			grip := ui.Row().
				Label(func() string { return "拖动" + info.Get().title }).
				Style(s.Width(19), s.Height(19), s.Radius(5), s.Background(p.badgeBg), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
				Tooltip("拖动排序")
			grip.Group().Style(s.Hover(s.Background(p.accentSoft)))
			grip.Children(func() {
				ui.Text(func() string { return strconv.Itoa(slices.Index(order.Get(), svc) + 1) }).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(p.badgeInk), s.GroupHover(s.TextColor(p.accentText)))
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return info.Get().title }).Style(s.MinWidth(0), s.FontSize(13), s.FontWeight(500), s.When(selected, s.FontWeight(600)), s.TextColor(p.fg), s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
				ui.Show(func() bool { return info.Get().plugin }, func() {
					ui.Text("  插件").Style(s.NoShrink(true), s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
				})
				ui.Show(func() bool { return info.Get().mode != config.Translate }, func() {
					ui.Text(func() string { return " · " + shared.PromptLabel(info.Get().mode) }).Style(s.NoShrink(true), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
				})
			})
			ui.Show(func() bool { return info.Get().hint != "" }, func() {
				ui.Text(func() string { return info.Get().hint }).Style(s.FontSize(11), s.TextColor(func() s.Color { return info.Get().color }), s.SingleLine(true), s.Ellipsis("…"))
			})
		})
		ui.Show(func() bool { return info.Get().showSwitch }, func() {
			v.mu.Lock()
			requested := v.focusService == svc
			if requested {
				v.focusService = ""
			}
			v.mu.Unlock()
			on := setting(v, func() bool { return v.serviceOnLocked(svc) })
			sw := ui.Switch(on, "").Label(func() string { return "启用" + info.Get().title }).Disabled(func() bool { return info.Get().busy })
			sw.FocusBind(focus, svc)
			if requested || focus.Peek() == svc {
				sw.AutoFocus()
			}
			sw.OnChange(func() {
				v.mu.Lock()
				defer v.unlockAndPublish()
				if on.Peek() && (v.credentialErrors[svc] != "" || !v.serviceReadinessLocked(svc).ready) {
					return
				}

				next := v.settings.Clone()
				if item := next.Services.Find(svc); item != nil {
					item.Enabled = on.Peek()
				}
				v.enqueueSaveLocked(next)
			})
		})
	})
}
