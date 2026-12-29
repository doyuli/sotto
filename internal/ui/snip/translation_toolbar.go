package snip

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
	"sotto/internal/languages"
	"sotto/internal/ui/shared"
)

// Streamed layouts only repaint the canvas. Rebuild toolbar controls when
// the available actions change, without dismissing menus on every token.
type previewState struct {
	enabled, busy, recognized, ready, failed bool
	source, target                           string
	mode                                     previewMode
}

func (t *imagePreview) state() previewState {
	if t.delay != nil {
		return previewState{enabled: true, busy: true, source: t.source, target: t.target}
	}
	return previewState{
		enabled: true, busy: t.busy, recognized: len(t.Regions) > 0, ready: t.ready(), failed: t.failure != "",
		source: t.source, target: t.targetLanguage(), mode: t.mode,
	}
}

const (
	langWidth            float32 = 74
	languageGap          float32 = 2
	previewControlHeight float32 = 24
	viewButtonWidth      float32 = 42
	viewInset            float32 = 1
	viewDivider          float32 = 1
	viewWidth                    = 3*viewButtonWidth + 2*viewInset + 2*viewDivider
	groupGap             float32 = 10
	previewInset         float32 = 6
	previewRowHeight     float32 = 30
	languageGroup                = langWidth*2 + design.IconButtonSize + 2*languageGap
	outputGroup                  = toolStride*6 + separatorWidth
	previewControlsWidth         = languageGroup + groupGap + viewWidth
	previewBarWidth              = previewControlsWidth + groupGap + outputGroup + 2*previewInset
)

func translationBarSize(w float32) (float32, float32) {
	width, rows := previewBarWidth, float32(1)
	if w < width+10 {
		width, rows = previewControlsWidth+2*previewInset, 2
	}
	if w < width+10 {
		width, rows = outputGroup+2*previewInset, 3
	}
	return width, rows*previewRowHeight + (rows-1)*groupGap + 2*previewInset
}

var languageArrow = glyph("M5 12h14m-7-7 7 7-7 7")
var textCopy = toolButton{"复制文字", "复制文字", glyph("M4 8V5h16v3m-8-3v14m-4 0h8")}
var imageCopy = toolButton{"复制图片", shortcutHint("复制图片", "C"), glyph("M5 4H19Q21 4 21 6V18Q21 20 19 20H5Q3 20 3 18V6Q3 4 5 4ZM21 15L16 10L6 20M10 9A1.5 1.5 0 1 1 7 9A1.5 1.5 0 1 1 10 9")}
var openBubble = toolButton{"在气泡中打开", "在气泡中打开", glyph("M6 4H18Q21 4 21 7V15Q21 18 18 18H11L6 21V18Q3 18 3 15V7Q3 4 6 4ZM8 9H16M8 13H13")}

func (s *snipScreen) translationToolbar(r *snipRound, state previewState, c toolbarColors, bar ui.Rect,
	sep func(), button func(any, toolButton, bool, func()), click func(func()) func()) {
	t := r.editor.translation
	muted := c.ink.Alpha(.72)
	label := func(text string, ink style.Color) {
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(ink))
	}
	control := func(name string, width float32) ui.Element {
		return ui.ButtonBase().KeepFocus().Label(name).Style(style.Width(width), style.Height(previewControlHeight), style.Radius(design.IconButtonRadius), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Pressed(style.Opacity(.7)), style.Disabled(style.Opacity(.55), style.Cursor(style.CursorDefault)))
	}
	language := func(source bool) {
		name, auto, code := "目标语言", "自动互译", state.target
		if source {
			name, auto, code = "源语言", "自动检测", state.source
		}
		title := languages.Names[code]
		if code == "zh-HANS" {
			title = "简体中文"
		}
		if title == "" {
			title = auto
		}
		if !source && code == "" {
			title = "翻译偏好"
		}
		trigger := ui.ButtonBase().KeepFocus().Label(name).Value(title).Disabled(!state.recognized).
			Style(style.Cursor(style.CursorPointer), style.Height(previewControlHeight), style.NoShrink(true), style.Radius(design.IconButtonRadius),
				style.Padding(0, 5), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(c.hover)),
				style.Disabled(style.Cursor(style.CursorDefault), style.Opacity(.5)))
		trigger.Menu(func(m *ui.Menu) {
			option := func(value, text string) {
				m.Item(text).Radio(value == code).OnClick(click(func() {
					if value == code || len(t.Regions) == 0 {
						return
					}
					if source {
						t.source = value
					} else {
						t.target = value
					}
					s.startPreview(r)
				}))
			}
			if source {
				option("", auto)
			} else {
				option("auto", auto)
			}
			for _, v := range languages.List {
				option(v, languages.Names[v])
			}
		}).Children(func() {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				if code == "" || code == "auto" || !state.recognized {
					ui.Text(title).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(muted))
				} else {
					label(title, c.ink)
				}
				ui.Icon(shared.ChevronDown).Style(style.Width(11), style.Height(11), style.TextColor(muted))
			})
		})
	}
	direction := func() {
		ui.Row().Style(style.Width(languageGroup), style.Gap(languageGap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			language(true)
			ui.Box().Style(style.Width(design.IconButtonSize), style.Align(style.Center)).Children(func() {
				ui.Icon(languageArrow).Style(style.Width(12), style.Height(12), style.TextColor(muted.Alpha(.45)))
			})
			language(false)
		})
	}
	views := func() {
		group := ui.Row().Style(style.Width(viewWidth), style.Align(style.Center), style.Justify(style.Center))
		if state.busy || state.failed {
			group.Style(style.Gap(6))
		} else {
			group.Style(style.Height(previewControlHeight+2*viewInset), style.Background(c.hover.Alpha(.65)), style.Radius(design.IconButtonRadius+viewInset))
		}
		group.Children(func() {
			if state.failed {
				if state.recognized {
					label("翻译失败", c.ink)
				} else {
					label("识别失败", c.ink)
				}
				control("重试", 52).Style(style.Background(c.active), style.Hover(style.Background(c.hover))).OnClick(click(func() { s.startPreview(r) })).Children(func() { label("重试", c.accent) })
				return
			}
			if state.busy {
				ui.Box().Style(style.Width(6), style.Height(6), style.Margin(0, 4), style.Radius(3), style.Background(c.accent))
				if state.recognized {
					label("翻译中", c.ink)
				} else {
					label("识别中", c.ink)
				}
				return
			}
			modes := []struct {
				mode previewMode
				name string
			}{{original, "原文"}, {translated, "译文"}, {comparison, "对照"}}
			for i, v := range modes {
				active := v.mode == state.mode
				// Keep the button positions fixed when the selection replaces a divider.
				if i > 0 {
					edge := c.edge
					if active || modes[i-1].mode == state.mode {
						edge = style.Transparent
					}
					ui.Box().Style(style.Width(viewDivider), style.Height(11), style.Background(edge))
				}
				b := control(v.name, viewButtonWidth).Role(ui.RoleToggleButton).Checked(active)
				if active {
					b.Style(style.Background(c.active.Mix(c.accent, .06)))
				} else {
					b.Style(style.Hover(style.Background(c.edge.Alpha(.65))))
				}
				b.OnClick(click(func() { t.clearHint(); t.mode = v.mode })).Children(func() {
					if active {
						label(v.name, c.accent)
					} else {
						ui.Text(v.name).Style(style.FontSize(12), style.TextColor(c.ink.Alpha(.8)))
					}
				})
			}
		})
	}
	outputs := func() {
		action := func(id string, b toolButton, enabled bool) { button(id, b, !enabled, func() { s.complete(r, id) }) }
		action("copyText", textCopy, state.ready)
		action("copy", imageCopy, state.ready)
		action("bubble", openBubble, state.recognized)
		for _, a := range commands {
			switch a.id {
			case "save", "pin":
				action(a.id, a.button, state.ready)
			case "cancel":
				sep()
				action("", a.button, true)
			}
		}
	}
	row := func(draw func()) {
		ui.Row().Style(style.Height(previewRowHeight), style.Align(style.Center)).Children(draw)
	}
	gap := func() { ui.Box().Style(style.Width(groupGap)) }
	controls := func() { direction(); gap(); views() }
	if bar.W == previewBarWidth {
		row(func() { controls(); gap(); outputs() })
		return
	}
	if bar.W < previewControlsWidth {
		row(direction)
		row(views)
	} else {
		row(controls)
	}
	row(outputs)
}
