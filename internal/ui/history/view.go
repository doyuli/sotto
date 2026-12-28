package historyview

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/history"
	"sotto/internal/langdetect"
	"sotto/internal/naming"
	"sotto/internal/ui/shared"
)

const searchLabel = "搜索原文或译文"
const DefaultWidth, DefaultHeight = 800, 520
const (
	railDividerWidth   float32 = 1
	detailPaddingX     float32 = 20
	providerMenuWidth  float32 = 132
	sourceLineHeight   float32 = 1.5
	sourcePreviewLines         = 5
	resultLongLines            = 10
	maxNamingTextBytes         = 120
	maxNamingWords             = 8
)

var groupLabels = [...]string{"今天", "近 3 天", "更早"}

var (
	searchIcon      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m20 20-4-4m2-5a7 7 0 1 1-14 0 7 7 0 0 1 14 0Z" stroke="currentColor" stroke-width="2" stroke-linecap="round" fill="none"/></svg>`))
	retranslateIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M20 9a8 8 0 1 0 .4 5.5M20 4v5h-5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	emptyIcon       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 48 48" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
  <path d="M32 17v-5a5 5 0 0 0-5-5H13a5 5 0 0 0-5 5v21a5 5 0 0 0 5 5h10M14 15h12M14 21h8"/>
  <circle cx="31" cy="28" r="8"/>
  <path d="m37 34 5 5"/>
</svg>`))
)

var singleLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

type palette struct {
	dark       bool
	panel      s.Color
	rail       s.Color
	field      s.Color
	control    s.Color
	pill       s.Color
	hover      s.Color
	selected   s.Color
	line       s.Color
	resultLine s.Color
	border     s.Color
	ink        s.Color
	muted      s.Color
	icon       s.Color
	iconStrong s.Color
	clearBg    s.Color
	clearFg    s.Color
	accent     s.Color
	accentText s.Color
	mark       s.Color
	selection  s.Color
	success    s.Color
	error      s.Color
	theme      *ui.Theme
}

func buildHistoryPalette(p palette, t *ui.Theme, accentText, scrollbar s.Color) palette {
	p.panel = shared.GrayscaleSurface(p.panel)
	p.rail = shared.GrayscaleSurface(p.rail)
	p.field = shared.GrayscaleSurface(p.field)
	p.control = shared.GrayscaleSurface(p.control)
	p.hover = shared.GrayscaleSurface(p.hover)
	p.selected = shared.GrayscaleSurface(p.selected)
	t.DisableAutoDimming = true
	t.Background = p.panel
	t.Surface = p.control
	t.SurfaceHover = p.hover
	t.SurfacePressed = p.pill
	t.Border = p.border
	t.Text = p.ink
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentText = accentText
	t.Selection = p.selection
	t.Scrollbar = scrollbar
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Danger = p.error
	p.theme = t
	return p
}

var lightHistoryPalette = buildHistoryPalette(palette{
	dark:       false,
	panel:      s.Hex(design.AppPanelLight),
	rail:       s.Hex("#f7f8fa"),
	field:      s.Hex("#f3f4f6"),
	control:    s.Hex("#f1f2f4"),
	pill:       s.Hex("#e7e9ed"),
	hover:      s.Hex("#eceef2"),
	selected:   s.Hex("#e8ebf1"),
	line:       s.Hex("#eceef2"),
	resultLine: s.Hex("#f2f3f6"),
	border:     s.Hex(design.BorderLight),
	ink:        s.Hex(design.AppTextLight),
	muted:      s.Hex("#5f5f5f"),
	icon:       s.Hex("#4b4b4b"),
	iconStrong: s.Hex(design.AppTextLight),
	clearBg:    s.Hex("#c9c9c9"),
	clearFg:    s.Hex("#4b4b4b"),
	accent:     s.Hex(design.AccentLight),
	accentText: s.Hex(design.AccentTextLight),
	mark:       s.Hex(design.AccentLight).Alpha(0.16),
	selection:  s.Hex(design.SelectionLight).Alpha(design.SelectionOpacityLight),
	success:    s.Hex(design.SuccessLight),
	error:      s.Hex(design.ErrorLight),
}, ui.LightTheme(), s.Hex(design.OnAccentLight), s.Hex(design.ScrollbarLight))

var darkHistoryPalette = buildHistoryPalette(palette{
	dark:       true,
	panel:      s.Hex(design.AppPanelDark),
	rail:       s.Hex("#1b1c1e"),
	field:      s.Hex("#28292c"),
	control:    s.Hex(design.ControlDark),
	pill:       s.Hex(design.PillDark),
	hover:      s.Hex("#26282b"),
	selected:   s.Hex("#2f3136"),
	line:       s.Hex(design.BorderDark),
	resultLine: s.Hex(design.BorderDark),
	border:     s.Hex("#36383e"),
	ink:        s.Hex(design.AppTextDark),
	muted:      s.Hex(design.MutedDark),
	icon:       s.Hex("#b9bcc0"),
	iconStrong: s.Hex(design.AppTextDark),
	clearBg:    s.Hex("#55575b"),
	clearFg:    s.Hex(design.AppTextDark),
	accent:     s.Hex(design.AccentDark),
	accentText: s.Hex(design.AccentTextDark),
	mark:       s.Hex(design.AccentDark).Alpha(0.25),
	selection:  s.Hex(design.SelectionDark).Alpha(design.SelectionOpacityDark),
	success:    s.Hex(design.SuccessDark),
	error:      s.Hex(design.ErrorDark),
}, ui.DarkTheme(), s.Hex(design.OnAccentDark), s.Hex(design.ScrollbarDark))

func (v *View) Render() {
	c := ui.Current()
	ui.OnCleanup(v.stopSearch)
	ui.Watch(v.session.Get, func(life, _ context.Context) {
		c.CloseToast("")
		if life == nil {
			return
		}
		// Day buckets use local calendar boundaries, even across DST.
		var cancel func()
		var schedule func()
		schedule = func() {
			now := v.now()
			tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
			cancel = c.After(tomorrow.Sub(now), func() { v.Refresh(); schedule() })
		}
		schedule()
		ui.OnCleanup(func() { cancel() })
	})
	ui.Watch(v.feedback.Get, func(f, _ *copyFeedback) {
		if f == nil {
			return
		}
		c.Toast(f.message)
		v.copiedKey.Set(f.key)
		ui.OnCleanup(c.After(1500*time.Millisecond, func() { v.copiedKey.Set("") }))
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !v.clearOpen.Peek() && !v.providerOpen.Peek() {
			v.Dismiss()
		}
	})
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyEnter} {
		ui.Shortcut(0, key, func() {
			if v.clearOpen.Peek() || v.providerOpen.Peek() || v.searchField.Focused() {
				return
			}
			switch key {
			case ui.KeyUp:
				v.move(-1)
			case ui.KeyDown:
				v.move(1)
			case ui.KeyEnter:
				v.copySelected()
			}
		})
	}
	appearance := ui.NewMemo(func() *palette {
		if c.Theme().Dark {
			return &darkHistoryPalette
		}
		return &lightHistoryPalette
	})
	size := c.Size()
	railW := ui.NewMemo(func() float32 { return max(180, min(210, size.Get().Width*.29)) })
	ui.Themed(func() *ui.Theme { return appearance.Get().theme }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return appearance.Get().panel })).Children(func() {
		ui.DynamicOn(appearance.Get, func(p *palette) { v.renderSearch(*p); rule(*p) })
		ui.Show(func() bool { return len(v.rows.Get()) > 0 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(railW), s.Height(s.Fill), s.Background(func() s.Color { return appearance.Get().rail })).Children(func() {
					v.renderRail(appearance)
				})
				ui.Box().Style(s.Width(railDividerWidth), s.Height(s.Fill), s.Background(func() s.Color { return appearance.Get().line }))
				ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).TrackScroll(v.detailScroll).Children(func() {
					ui.Dynamic(func() {
						detail := v.detail.Get()
						cfg := v.preferences.Get()
						v.renderDetail(*appearance.Get(), size.Get().Width-railW.Get()-railDividerWidth, cfg, detail)
					})
				})
			})
		}, func() {
			ui.Dynamic(func() { v.renderPlaceholder(*appearance.Get(), v.summary.Get()) })
		})
		ui.DynamicOn(appearance.Get, func(p *palette) {
			rule(*p)
			ui.DynamicOn(v.summary.Get, func(page pageSummary) { v.renderFooter(*p, page) })
			shared.ConfirmDialog(v.clearOpen, shared.ConfirmDialogOptions{
				Title:        "清空翻译历史？",
				Message:      "所有原文和译文都将删除，且无法恢复",
				CancelLabel:  "取消",
				ConfirmLabel: "确认清空",
				Colors: shared.ConfirmDialogColors{
					Panel:  p.panel,
					Border: p.border,
					Text:   p.ink,
					Muted:  p.muted,
				},
				OnConfirm: func() { v.delete(0) },
			})
		})
	})
}

func rule(p palette) {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.line))
}

func (v *View) renderSearch(p palette) {
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 10, 0, 14), s.Align(s.Center), s.Gap(8)).DragWindow().Children(func() {
		ui.Icon(searchIcon).Style(s.Width(15), s.Height(15), s.TextColor(p.muted))
		ui.TextInputBase(v.search).
			Placeholder(searchLabel).
			OnChange(func() { v.searchChanged(c) }).
			OnSubmit(v.copySelected).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 {
					return false
				}
				if strings.TrimSpace(k.Text()) != v.query {
					return k.Key == ui.KeyUp || k.Key == ui.KeyDown
				}
				switch k.Key {
				case ui.KeyUp:
					v.move(-1)
				case ui.KeyDown:
					v.move(1)
				default:
					return false
				}
				return true
			}).Key("history-search").Ref(&v.searchField).AutoFocus().
			Label(searchLabel).Style(s.PlaceholderColor(p.muted.Alpha(0.75)), s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.FontSize(14), s.TextColor(p.ink), s.CaretColor(p.accent), s.SelectionColor(p.selection)).FocusRing(false)

		ui.Show(func() bool { return v.search.Get() != "" }, func() {
			clearBtn := ui.ButtonBase().Key("clear-search").Label("清空搜索").Tooltip("清空搜索").
				Style(s.Cursor(s.CursorPointer), s.Width(18), s.Height(18), s.Radius(9), s.Background(p.clearBg), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(func() {
					v.search.Set("")
					v.searchChanged(c)
					v.searchField.Focus()
				})
			clearBtn.Group().Style(s.Hover(s.Background(p.icon))).Children(func() {
				ui.Icon(shared.CloseIcon).Style(s.Width(10), s.Height(10), s.TextColor(p.clearFg), s.GroupHover(s.TextColor(s.Hex("#ffffff"))))
			})
		})
		closeBtn := ui.ButtonBase().Key("close-history").Label("关闭翻译历史").Tooltip("关闭翻译历史 (Esc)").
			Style(s.Width(26), s.Height(26), s.Radius(design.IconButtonRadius), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).FocusRing(true).OnClick(v.Dismiss)
		closeBtn.Group().Style(s.Hover(s.Background(p.hover))).Children(func() {
			ui.Icon(shared.CloseIcon).Style(s.Width(15), s.Height(15), s.TextColor(p.muted), s.GroupHover(s.TextColor(p.ink)))
		})
	})
}

func (v *View) renderPlaceholder(p palette, page pageSummary) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16, 24), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		switch {
		case page.failed:
			ui.Text("无法读取翻译历史").Style(s.FontSize(14), s.TextColor(p.ink))
			ui.Button("重试").OnClick(func() { v.reset(false) })
		case !page.ready:
			ui.Text("正在读取…").Style(s.FontSize(13), s.TextColor(p.muted))
		default:
			title, hint := "还没有翻译记录", "开启记录后，翻译结果会保存在这里"
			if page.query != "" {
				title, hint = "没找到匹配的记录", "换个关键词，或试试更短的词"
			}
			ui.Box().Style(s.Width(56), s.Height(56), s.Radius(14), s.Background(p.field), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(emptyIcon).Style(s.Width(38), s.Height(38), s.TextColor(p.muted)).AccessHidden(true)
			})
			ui.Column().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.ink), s.TextAlign(s.Center))
				ui.Text(hint).Style(s.FontSize(13), s.LineHeight(1.55), s.TextColor(p.muted), s.TextAlign(s.Center))
			})
		}
	})
}

func (v *View) renderRail(appearance *ui.Memo[*palette]) {
	v.rail = ui.List(v.rows, railRow.key, func(row railRow, pos ui.ListRow) {
		if row.entry == nil {
			ui.Dynamic(func() { v.renderGroup(*appearance.Get(), row, pos.Index() == 0) })
			return
		}
		entry := row.entry
		selected := ui.NewMemo(func() bool { return v.activeID.Get() == entry.ID })
		button := ui.ButtonBase().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
			p := appearance.Get()
			if selected.Get() {
				return s.Background(p.selected)
			}
			return s.Hover(s.Background(p.hover))
		})).Label(entry.Text)
		button.OnClick(func() { v.selectEntry(entry.ID) }).OnShortcut(0, ui.KeyEnter, v.copySelected)
		button.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
				v.copy(entry.ID, history.Task{}, false)
			}
		})
		button.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				ui.Dynamic(func() {
					p := *appearance.Get()
					v.marked(p, singleLine.Replace(entry.Text)).Style(s.Width(s.Fill), s.MaxLines(2), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(400), s.LineHeight(1.38), s.TextColor(func() s.Color {
						if selected.Get() {
							return p.ink
						}
						return p.ink.Alpha(.88)
					}))
					if entry.Snippet != "" {
						spans := []ui.Span{{Text: taskTitle(v.preferences.Get().services, entry.SnippetTask) + " · "}}
						spans = append(spans, searchSpans(singleLine.Replace(entry.Snippet), v.query, p.mark, ui.Span{})...)
						ui.Spans(spans).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11.5), s.LineHeight(1.35), s.TextColor(p.muted))
					}
				})
			})
		})
	}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 6, 8, 6)).NearEnd(3).EndReached(func(int) {
		if v.canExtend() {
			v.loadPage()
		}
	})
	ui.OnCleanup(func() { v.rail = nil })
}

func (v *View) marked(p palette, text string) ui.Element {
	return ui.Spans(searchSpans(text, v.query, p.mark, ui.Span{}))
}

func asciiFold(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}

func firstFoldedMatch(text, query string) (int, int, bool) {
	if query == "" {
		return 0, 0, false
	}
	folded, word := strings.Map(asciiFold, text), strings.Map(asciiFold, query)
	offset := strings.Index(folded, word)
	if offset < 0 {
		return 0, 0, false
	}
	return offset, offset + len(word), true
}

func foldedContains(text, query string) bool {
	_, _, ok := firstFoldedMatch(text, query)
	return ok
}

func searchSpans(text, query string, mark s.Color, style ui.Span) []ui.Span {
	style.Text = text
	if query == "" {
		return []ui.Span{style}
	}
	// SQLite's ASCII fold preserves byte offsets. Limit spans on long
	// translations so a one-letter query cannot dominate layout.
	folded, word := strings.Map(asciiFold, text), strings.Map(asciiFold, query)
	var spans []ui.Span
	start := 0
	for range 128 {
		offset := strings.Index(folded[start:], word)
		if offset < 0 {
			break
		}
		match := start + offset
		if offset > 0 {
			style.Text = text[start:match]
			spans = append(spans, style)
		}
		start = match + len(query)
		highlight := style
		highlight.Text = text[match:start]
		highlight.Style = s.Of(style.Style, s.Background(mark), s.Radius(2))
		spans = append(spans, highlight)
	}
	if start < len(text) || len(spans) == 0 {
		style.Text = text[start:]
		spans = append(spans, style)
	}
	return spans
}

func (v *View) renderGroup(p palette, row railRow, first bool) {
	label := groupLabels[row.group]
	topMargin := float32(10)
	if first {
		topMargin = 3
	}
	content := func() {
		ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.muted.Alpha(0.85)))
		ui.Box().Style(s.Grow(1))
		if row.count != 0 {
			ui.Text(fmt.Sprint(row.count)).Style(s.FontSize(11.5), s.TextColor(p.muted.Alpha(0.75)))
		}
	}
	if row.group != 2 || row.searching {
		ui.Row().Style(s.Width(s.Fill), s.Padding(topMargin, 8, 4, 8), s.Align(s.Center)).Children(content)
		return
	}
	button := ui.ButtonBase().Style(s.Width(s.Fill), s.Justify(s.Start), s.Margin(topMargin-3, 0, 0, 0), s.Padding(4, 8), s.Radius(6), s.Cursor(s.CursorPointer)).Label(label).OnClick(v.toggleOlder)
	button.Style(s.Hover(s.Background(p.hover)))
	button.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			icon := ui.Icon(shared.ChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(p.muted.Alpha(0.85)))
			if !row.expanded {
				icon.Style(s.Rotate(-90))
			}
			content()
		})
	})
}

func (v *View) renderDetail(p palette, width float32, cfg preferences, detail detailContent) {
	ui.Column().Key(v.selected).Style(s.Width(s.Fill), s.Padding(16, detailPaddingX), s.Gap(8)).Children(func() {
		if detail.failed {
			ui.Text("无法读取这条译文").Style(s.FontSize(13), s.TextColor(p.muted))
			ui.Button("重新读取").OnClick(func() { v.loadDetail(v.selected) })
			return
		}
		entry := detail.entry
		if entry.ID == 0 {
			return
		}
		textW := max(1, width-2*detailPaddingX)
		measured := v.measureDetail(entry, textW)
		sourceExpanded := v.sourceExpanded
		if !v.sourceManual && measured.sourceMatchHidden {
			sourceExpanded = true
		}

		direction := shared.LanguageName(entry.SourceLang) + " → " + shared.LanguageName(entry.TargetLang)
		ui.Row().Style(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Text("原文 · "+direction).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
			v.renderSpeakButton(p, entry.ID, "source", "朗读原文", "朗读原文", entry.Text, func() string { return entry.SourceLang })
			v.renderCopyButton(p, "复制原文", "复制原文", "source", false, v.copySource)
		})
		expanded := ui.NewSignal(sourceExpanded)
		ui.DynamicOn(expanded.Get, func(sourceExpanded bool) {
			sourceText := v.marked(p, entry.Text).Style(s.Width(s.Fill), s.SelectionColor(p.selection), s.FontSize(config.DefaultBodyFontSize), s.FontWeight(600), s.LineHeight(sourceLineHeight), s.TextColor(p.ink)).Selectable()

			if measured.sourceOverflow && !sourceExpanded {
				sourceText.Style(s.MaxLines(sourcePreviewLines), s.Ellipsis("…"))
			}
			if measured.sourceOverflow {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					toggleLabel := "展开全文"
					if sourceExpanded {
						toggleLabel = "收起原文"
					}
					linkButton(p, toggleLabel, sourceExpanded, func() {
						v.sourceExpanded = !sourceExpanded
						v.sourceManual = true
						expanded.Set(!sourceExpanded)
					})
					ui.Textf("共 %d 字", utf8.RuneCountInString(entry.Text)).
						Style(s.FontSize(12), s.TextColor(p.muted.Alpha(0.8)))
				})
			}
		})
		translated := time.UnixMilli(entry.TranslatedMS).In(v.now().Location())
		ui.Text("最近更新 "+translated.Format("2006-01-02 15:04")).Style(s.FontSize(12), s.TextColor(p.muted))

		retry := detail.retry
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(28), s.Margin(6, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("译文").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.ink))
			ui.Textf("· %d 条", len(detail.results)).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Box().Style(s.Grow(1))
			v.renderProviders(p, entry, cfg.services, retry.pending)
		})
		v.renderRetryStatus(p, entry, retry, cfg.services)

		for _, result := range detail.results {
			v.renderResult(p, entry, result, cfg, false, measured.defaultCollapsed[taskKey(result.Task)])
		}
		if unsaved := retry.result.Text; unsaved != "" {
			result := history.Result{Task: retry.resultTask, Text: unsaved, Type: retry.result.Type}
			v.renderResult(p, entry, result, cfg, true, false)
		}
	})
}

func taskKey(task history.Task) string {
	return string(task.Mode) + ":" + task.Provider
}

func resultNoun(task history.Task) string {
	if task.Mode == config.Translate {
		return "译文"
	}
	return "结果"
}

func taskTitle(services config.ServiceSettings, task history.Task) string {
	name := shared.ServiceDisplayName(services, task.Provider)
	const shortIDLen = len("plugin-") + 8
	if name == task.Provider && strings.HasPrefix(name, "plugin-") && len(name) > shortIDLen {
		name = name[:shortIDLen]
	}
	return shared.ResultTitle(name, task.Mode)
}

func (v *View) renderResult(p palette, entry history.Entry, result history.Result, cfg preferences, unsaved, defaultCollapsed bool) {
	provider, text, resultType := result.Provider, result.Text, result.Type
	name := taskTitle(cfg.services, result.Task)
	key := taskKey(result.Task)
	noun := resultNoun(result.Task)
	title, speechName := name, name
	collapseKey, copyFeedbackKey, copyLabel := key, "provider:"+key, "复制 "+name+" "+noun
	if unsaved {
		title += " · 本次" + noun + "（未保存）"
		speechName += "（未保存）"
		collapseKey = "unsaved:" + key
		copyFeedbackKey, copyLabel = collapseKey, "复制未保存的"+noun
	}
	retry := v.retries[entry.ID]
	canRetry := v.providerEligible(cfg.services, provider) && (unsaved || retry.result.Text == "" || retry.resultTask != result.Task)
	rowKey := "result:" + collapseKey
	collapsed, manual := v.manualCollapse[collapseKey]
	if !manual {
		collapsed = defaultCollapsed
	}
	ui.Box().Key(rowKey+":rule").Style(s.Width(s.Fill), s.Height(1), s.Background(p.resultLine))
	folded := ui.NewSignal(collapsed)
	ui.Column().Key(rowKey).Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(24), s.Align(s.Center), s.Gap(2)).Children(func() {
			toggleBtn := ui.ButtonBase().Key("toggle").
				Label("折叠 "+title).
				Expanded(func() bool { return !folded.Get() }).
				Style(s.Grow(1), s.MinWidth(0), s.MinHeight(24), s.Justify(s.Start), s.Align(s.Center), s.Padding(0, 4, 0, 0), s.Radius(5), s.Cursor(s.CursorPointer)).
				OnClick(func() {
					v.manualCollapse[collapseKey] = !folded.Peek()
					folded.Set(v.manualCollapse[collapseKey])
				})
			toggleBtn.Group().Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(func() s.Color {
					if folded.Get() {
						return p.muted
					}
					return p.ink
				}), s.GroupHover(s.TextColor(p.ink)), s.SingleLine(true), s.Ellipsis("…"))
			})

			v.renderResultSpeakButton(p, entry, rowKey, speechName, result)
			if canRetry {
				action := "重译"
				if result.Mode != config.Translate {
					action = "重新生成"
				}
				iconButton(p, retranslateIcon, action+" "+title+" "+noun, action, retry.pending, func() { v.retry(entry, result.Task) })
			}
			v.renderCopyButton(p, copyLabel, "复制", copyFeedbackKey, false, func() {
				if !v.detailUsable() {
					return
				}
				if unsaved {
					v.copyCustom(entry.ID, history.Task{}, text, "已复制"+noun, copyFeedbackKey, false)
				} else {
					v.copy(entry.ID, result.Task, false)
				}
			})
		})

		ui.Show(func() bool { return !folded.Get() }, func() {
			v.renderResultText(p, resultType, text)
			if result.Mode == config.Translate && entry.TargetLang == "en" && resultType != history.ResultDictionary {
				v.renderNamingChips(p, entry, collapseKey, text, cfg.formats)
			}
		})
	})
}

func (v *View) renderNamingChips(p palette, entry history.Entry, cardKey, text string, formats []string) {
	if len(formats) == 0 || len(text) > maxNamingTextBytes || strings.ContainsAny(text, "\r\n") {
		return
	}
	words := naming.SplitWords(text)
	if len(words) == 0 || len(words) > maxNamingWords {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(4)).Children(func() {
		for _, style := range formats {
			val := naming.Format(words, style)
			if val == "" {
				continue
			}
			label := naming.Labels[style]
			tag := naming.ChipTag(style)
			chipKey := "chip:" + cardKey + ":" + style
			copied := ui.NewMemo(func() bool { return v.copiedKey.Get() == chipKey })
			tip := func() string {
				if copied.Get() {
					return "已复制 " + label
				}
				return label + "：" + val
			}
			chip := ui.ButtonBase().Key(style).
				Label(label+"："+val).
				Tooltip(tip).
				Style(s.Cursor(s.CursorPointer), s.MinWidth(24), s.Height(22), s.Padding(0, 6), s.Radius(6), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(func() {
					if v.detailUsable() {
						v.copyCustom(entry.ID, history.Task{}, val, "已复制 "+label, chipKey, false)
					}
				})
			chip.Group().Style(s.Dynamic(func() s.Attr {
				if copied.Get() {
					return s.Background(p.hover)
				}
				return s.Hover(s.Background(p.hover))
			})).Children(func() {
				ui.Text(tag).Style(s.Font("monospace"), s.FontSize(10), s.LetterSpacing(-.2), s.SingleLine(true), s.Dynamic(func() s.Attr {
					if copied.Get() {
						return s.TextColor(p.success)
					}
					return s.Of(s.TextColor(p.icon), s.GroupHover(s.TextColor(p.iconStrong)))
				}))
			})
		}
	})
}

func (v *View) renderResultSpeakButton(p palette, entry history.Entry, key, speechName string, result history.Result) {
	text := result.Text
	label, tip, lang := "朗读"+resultNoun(result.Task)+" · "+speechName, "朗读", entry.TargetLang
	if result.Type == history.ResultDictionary {
		text, _, _ = strings.Cut(text, "\n")
		label, tip, lang = "朗读单词 · "+speechName, "朗读词头", entry.SourceLang
		if lang == "" || lang == "auto" {
			lang = langdetect.SpeechLanguage(text, "")
		}
	}
	v.renderSpeakButton(p, entry.ID, key, label, tip, text, func() string { return shared.ResultLanguage(result.Mode, entry.SourceLang, lang, text) })
}

func (v *View) renderSpeakButton(p palette, id int64, key, label, tip, text string, lang func() string) {
	if v.actions.Speak != nil {
		ui.DynamicOn(func() speechState {
			active := v.speech.Get()
			if active.key == key {
				return active
			}
			return speechState{}
		}, func(active speechState) {
			icon, name, hint := shared.SpeakIcon, label, tip
			if active.key == key {
				icon, name, hint = shared.StopIcon, "停止"+label, "停止播放"
				if active.waiting {
					icon, hint = shared.WaitingIcon, "正在合成，点击取消"
				}
			}
			iconButton(p, icon, name, hint, false, func() { v.speak(id, key, text, lang()) })
		})
	}
}

func (v *View) renderCopyButton(p palette, label, tip, feedbackKey string, disabled bool, fn func()) {
	copied := ui.NewMemo(func() bool { return feedbackKey != "" && v.copiedKey.Get() == feedbackKey })
	button := ui.ButtonBase().Key(label).Label(label).Tooltip(func() string {
		if copied.Get() {
			return "已复制"
		}
		return tip
	}).Disabled(disabled).FocusRing(true).
		Style(s.Width(design.IconButtonSize), s.Height(design.IconButtonSize), s.Radius(design.IconButtonRadius), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.hover)), s.Disabled(s.Cursor(s.CursorDefault))).OnClick(fn)
	button.Group().Children(func() {
		ui.Icon(func() *ui.SVG {
			if copied.Get() {
				return shared.CheckIcon
			}
			return shared.CopyIcon
		}).Style(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), s.Dynamic(func() s.Attr {
			if disabled {
				return s.TextColor(p.muted.Alpha(.45))
			}
			if copied.Get() {
				return s.TextColor(p.success)
			}
			return s.Of(s.TextColor(p.icon), s.GroupHover(s.TextColor(p.iconStrong)))
		}))
	})
}

func (v *View) renderResultText(p palette, resultType history.ResultType, text string) {
	ui.Spans(resultSpans(resultType, text, v.query, p)).
		Style(s.Width(s.Fill), s.SelectionColor(p.selection), s.FontSize(config.DefaultBodyFontSize), s.LineHeight(1.6), s.TextColor(p.ink)).Selectable()
}

func (v *View) measureDetail(entry history.Entry, textW float32) detailMeasurement {
	m := v.detailMeasure
	if m.entryID == entry.ID && m.width == textW && m.query == v.query && m.resultCount == len(v.results) {
		return m
	}
	m = detailMeasurement{
		entryID:        entry.ID,
		width:          textW,
		query:          v.query,
		resultCount:    len(v.results),
		sourceOverflow: exceedsLines(entry.Text, textW, config.DefaultBodyFontSize, 600, sourcePreviewLines),
	}
	if m.sourceOverflow && v.query != "" {
		if _, end, ok := firstFoldedMatch(entry.Text, v.query); ok {
			// Treat matches reaching the ellipsis line as hidden so they expand cleanly.
			m.sourceMatchHidden = exceedsLines(entry.Text[:end], textW, config.DefaultBodyFontSize, 600, sourcePreviewLines-1)
		}
	}
	if len(v.results) > 1 && slices.ContainsFunc(v.results, func(r history.Result) bool {
		return exceedsLines(r.Text, textW, config.DefaultBodyFontSize, 400, resultLongLines)
	}) {
		// Recompute defaults with the layout; only explicit toggles persist across refreshes.
		m.defaultCollapsed = make(map[string]bool)
		for _, r := range v.results[1:] {
			if !foldedContains(r.Text, v.query) {
				m.defaultCollapsed[taskKey(r.Task)] = true
			}
		}
	}
	v.detailMeasure = m
	return m
}

func exceedsLines(text string, width, size float32, weight, maxLines int) bool {
	c := ui.Current()
	if text == "" || maxLines <= 0 {
		return false
	}
	if strings.Count(text, "\n") >= maxLines {
		return true
	}
	layout := c.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight)), s.MaxLines(maxLines+1)), width)
	return len(layout.Lines) > maxLines
}

func resultSpans(resultType history.ResultType, text, query string, p palette) []ui.Span {
	if resultType != history.ResultDictionary {
		return searchSpans(text, query, p.mark, ui.Span{})
	}
	word, definition, multiline := strings.Cut(text, "\n")
	if !multiline {
		return searchSpans(word, query, p.mark, ui.Span{Style: s.FontWeight(600)})
	}
	spans := searchSpans(word+"\n", query, p.mark, ui.Span{Style: s.FontWeight(600)})
	meta, rest, separate := strings.Cut(definition, "\n")
	muted := ui.Span{Style: s.Of(s.TextColor(p.muted), s.FontSize(13))}
	if !separate && (meta == history.LocalDictionaryLabel || strings.HasPrefix(meta, history.LocalDictionaryLabel+"：")) {
		return append(spans, searchSpans(meta, query, p.mark, muted)...)
	}
	unlabeled := strings.TrimPrefix(strings.TrimPrefix(meta, "英 "), "美 ")
	if separate && strings.HasPrefix(unlabeled, "/") && strings.HasSuffix(unlabeled, "/") {
		spans = append(spans, searchSpans(meta+"\n", query, p.mark, muted)...)
		definition = rest
	}
	return append(spans, searchSpans(definition, query, p.mark, ui.Span{})...)
}

func (v *View) renderProviders(p palette, entry history.Entry, services config.ServiceSettings, pending bool) {
	providers := services.ActiveIDs()
	if len(providers) == 0 {
		quietButton(p, "启用翻译源", "启用翻译源", v.actions.OpenServices == nil, v.actions.OpenServices)
		return
	}
	available := make([]history.Task, 0, len(providers))
	for _, provider := range providers {
		task := history.Task{Provider: provider, Mode: services.PromptFor(provider).Mode}
		if !v.hasResult(entry.ID, task) && v.providerEligible(services, provider) {
			available = append(available, task)
		}
	}
	if len(available) == 0 {
		return
	}
	menu := ui.MenuBase(v.providerOpen)
	hoverBg := p.hover
	if p.dark {
		hoverBg = p.selected
	}
	trigger := menu.Trigger.Label("换源翻译").Disabled(pending).Style(s.Width(providerMenuWidth), s.Padding(5, 10), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border), s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if v.providerOpen.Get() {
			return hoverBg
		}
		return p.field
	}), s.Hover(s.Background(hoverBg)), s.Disabled(s.Cursor(s.CursorDefault)))
	labelColor, iconColor := p.ink, p.muted
	if pending {
		labelColor, iconColor = p.muted.Alpha(0.45), p.muted.Alpha(0.45)
	}
	trigger.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("换源翻译").Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(labelColor))
			ui.Icon(shared.ChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(iconColor))
		})
	})
	menu.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Label("换源翻译选项").Style(s.Width(providerMenuWidth), s.Gap(2)), p.panel, p.border)
		for _, task := range available {
			name := taskTitle(services, task)
			item := menu.Item().Key(taskKey(task)).Style(s.Width(s.Fill), s.MinHeight(30), s.Padding(5, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.Focused(s.Background(hoverBg))).
				Label(name + " · 新增" + resultNoun(task)).OnClick(func() {
				if !v.hasResult(entry.ID, task) {
					v.retry(entry, task)
				}
			})

			item.Children(func() {
				ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(p.ink))
			})
		}
	})
}

func (v *View) renderRetryStatus(p palette, entry history.Entry, retry retryState, services config.ServiceSettings) {
	if retry.task.Provider == "" {
		return
	}
	name := taskTitle(services, retry.task)
	verb := "翻译"
	if retry.task.Mode != config.Translate {
		verb = "生成"
	}
	switch {
	case retry.err != nil || retry.pending && retry.lastErr != nil:
		title, color, err := name+" "+verb+"失败", p.error, retry.err
		if retry.pending {
			title, color, err = name+" 重试中…", p.ink, retry.lastErr
		}
		ui.Row().Key("retry-card").Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Radius(10), s.Align(s.Center), s.Background(p.field)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(err.Error()).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.muted))
			})
			if v.providerEligible(services, retry.task.Provider) {
				quietButton(p, "重试", "重试 "+name+" "+verb, retry.pending, func() { v.retry(entry, retry.task) })
			}
		})
	case retry.pending:
		ui.Text("正在用 "+name+" "+verb+"…").Key("retry-pending").Style(s.FontSize(12), s.TextColor(p.muted))
	case retry.result.Notice != "":
		ui.Text(retry.result.Notice).Key("retry-notice").Style(s.FontSize(12), s.TextColor(p.muted))
	default:
		ui.Text("已保存 "+name+" "+resultNoun(retry.task)).Key("retry-saved").Style(s.FontSize(12), s.TextColor(p.muted))
	}
}

func (v *View) renderFooter(p palette, page pageSummary) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12), s.MinHeight(34), s.Align(s.Center), s.Gap(8)).Children(func() {
		message := page.status
		hint := ""
		switch {
		case message != "":
		case page.failed && page.count != 0:
			message = "无法继续读取历史"
			quietButton(p, "重试", "重试加载历史", false, func() { v.reset(false) })
		case page.loading && page.count != 0:
			message = "正在加载更多…"
		case page.more && page.count != 0:
			if page.counted {
				message = fmt.Sprintf("已加载 %d / 共 %d 条", page.count, page.total)
			} else {
				message = fmt.Sprintf("已加载 %d+ 条", page.count)
			}
			hint = "↑↓ 切换 · Enter 复制"
		case page.ready && !page.failed && page.count != 0:
			message = fmt.Sprintf("%d 条记录", page.count)
			hint = "↑↓ 切换 · Enter 复制"
		}
		// 1 DIP bottom padding compensates for DirectWrite YaHei upper headroom on Windows.
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6), s.Padding(0, 0, 1, 0)).Children(func() {
			ui.Text(message).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"))
			if hint != "" {
				ui.Text("· "+hint).Style(s.FontSize(12), s.TextColor(p.muted.Alpha(0.75)), s.SingleLine(true), s.Ellipsis("…"))
			}
		})
		hasEntry := page.hasEntry
		if hasEntry {
			quietButton(p, "删除此条", "删除此条历史", page.deleting, func() { v.delete(v.entry.ID) })
		}
		showClear := page.failed || !page.ready || page.count != 0 || page.query != ""
		if showClear {
			if hasEntry {
				ui.Box().Style(s.Width(1), s.Height(12), s.Background(p.line))
			}
			quietButton(p, "清空历史", "清空历史", page.deleting || page.failed || !page.ready || page.count == 0, func() {
				v.clearOpen.Set(true)
			})
		}
	})
}

func linkButton(p palette, label string, expanded bool, fn func()) {
	button := ui.ButtonBase().Label(label).Expanded(expanded).Style(s.Padding(2, 2), s.Radius(4), s.Cursor(s.CursorPointer)).FocusRing(true).
		OnClick(fn)
	button.Group().Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(p.accentText), s.SingleLine(true), s.GroupHover(s.Underline(true)))
	})
}

func quietButton(p palette, text, label string, disabled bool, fn func()) {
	button := ui.ButtonBase().Key(label).Label(label).Disabled(disabled).Style(s.Radius(5), s.Height(24), s.Padding(0, 8), s.Cursor(s.CursorPointer)).OnClick(fn)
	color := s.Of(s.TextColor(p.muted), s.GroupHover(s.TextColor(p.ink)))
	if disabled {
		color = s.TextColor(p.muted.Alpha(.45))
		button.Style(s.Cursor(s.CursorDefault))
	} else {
		button.Style(s.Hover(s.Background(p.hover)))
	}
	button.Group()
	button.Children(func() {
		// 1 DIP bottom padding compensates for DirectWrite YaHei upper headroom on Windows.
		ui.Text(text).Style(s.FontSize(12), color, s.SingleLine(true), s.Padding(0, 0, 1, 0))
	})
}

func iconButton(p palette, icon *ui.SVG, label, tip string, disabled bool, fn func()) {
	button := ui.ButtonBase().Label(label).Tooltip(tip).Disabled(disabled).FocusRing(true).
		Style(s.Width(design.IconButtonSize), s.Height(design.IconButtonSize), s.Radius(design.IconButtonRadius), s.Cursor(s.CursorPointer)).OnClick(fn)
	color := s.Of(s.TextColor(p.icon), s.GroupHover(s.TextColor(p.iconStrong)))
	if disabled {
		color = s.TextColor(p.muted.Alpha(.45))
		button.Style(s.Cursor(s.CursorDefault))
	} else {
		button.Style(s.Hover(s.Background(p.hover)))
	}
	button.Group()
	button.Children(func() {
		ui.Icon(icon).Style(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), color)
	})
}
