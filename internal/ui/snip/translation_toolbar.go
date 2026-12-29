package snip

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	langWidth       float32 = 78
	viewWidth       float32 = 128
	directionWidth  float32 = 16
	languageGroup           = langWidth*2 + directionWidth
	outputGroup             = toolStride*6 + 2*separatorWidth
	previewBarWidth         = languageGroup + viewWidth + outputGroup + 2*separatorWidth + 2*rowInset
)

func translationBarSize(w float32) (float32, float32) {
	if w >= previewBarWidth+10 {
		return previewBarWidth, toolSize + 2*barPadding
	}
	if w >= languageGroup+viewWidth+separatorWidth+2*rowInset+10 {
		return languageGroup + viewWidth + separatorWidth + 2*rowInset, 2*toolSize + 2*barPadding
	}
	return outputGroup + 2*rowInset, 3*toolSize + 2*barPadding
}

var textCopy = toolButton{"复制文字", "复制文字", glyph("M4 8V5h16v3m-8-3v14m-4 0h8")}
var imageCopy = toolButton{"复制图片", shortcutHint("复制图片", "C"), glyph("M5 4H19Q21 4 21 6V18Q21 20 19 20H5Q3 20 3 18V6Q3 4 5 4ZM21 15L16 10L6 20M10 9A1.5 1.5 0 1 1 7 9A1.5 1.5 0 1 1 10 9")}
var openBubble = toolButton{"在气泡中打开", "在气泡中打开", glyph("M6 4H18Q21 4 21 7V15Q21 18 18 18H11L6 21V18Q3 18 3 15V7Q3 4 6 4ZM8 9H16M8 13H13")}

func (s *snipScreen) translationToolbar(r *snipRound, state previewState, c toolbarColors, bar ui.Rect,
	sep func(), button func(any, toolButton, bool, func()), click func(func()) func()) {
	t := r.editor.translation
	label := func(text string, ink style.Color) {
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(ink))
	}
	control := func(name string, width float32) ui.Element {
		return ui.ButtonBase().KeepFocus().Label(name).Style(style.Width(width), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(c.hover)), style.Disabled(style.Opacity(.55), style.Cursor(style.CursorDefault)))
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
		control(name, langWidth).Disabled(!state.recognized).Menu(func(m *ui.Menu) {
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
			ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				label(title, c.ink)
				ui.Icon(shared.ChevronDown).Style(style.Width(12), style.Height(12), style.TextColor(c.ink))
			})
		})
	}
	direction := func() {
		language(true)
		ui.Box().Style(style.Width(directionWidth), style.Align(style.Center)).Children(func() { label("→", c.ink) })
		language(false)
	}
	views := func() {
		ui.Row().Style(style.Width(viewWidth), style.Height(toolSize), style.Align(style.Center), style.Justify(style.Center), style.Gap(2)).Children(func() {
			if state.failed {
				if state.recognized {
					label("翻译失败", c.ink)
				} else {
					label("识别失败", c.ink)
				}
				control("重试", 52).OnClick(click(func() { s.startPreview(r) })).Children(func() { label("重试", c.accent) })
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
			for _, v := range []struct {
				mode previewMode
				name string
			}{{original, "原文"}, {translated, "译文"}, {comparison, "对照"}} {
				active := v.mode == state.mode
				b := control(v.name, 40).Role(ui.RoleToggleButton).Checked(active)
				ink := c.ink
				if active {
					b.Style(style.Background(c.active))
					ink = c.accent
				}
				b.OnClick(click(func() { t.clearHint(); t.mode = v.mode })).Children(func() { label(v.name, ink) })
			}
		})
	}
	outputs := func() {
		action := func(id string, b toolButton, enabled bool) { button(id, b, !enabled, func() { s.complete(r, id) }) }
		action("copyText", textCopy, state.ready)
		action("copy", imageCopy, state.ready)
		sep()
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
	row := func(draw func()) { ui.Row().Style(style.Height(toolSize), style.Align(style.Center)).Children(draw) }
	if bar.W == previewBarWidth {
		row(func() { direction(); sep(); views(); sep(); outputs() })
		return
	}
	if bar.W < languageGroup+viewWidth {
		row(direction)
		row(views)
	} else {
		row(func() { direction(); sep(); views() })
	}
	row(outputs)
}
