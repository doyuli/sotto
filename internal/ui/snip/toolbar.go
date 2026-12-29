package snip

import (
	"runtime"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func glyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="` + path + `" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" fill="none"/></svg>`))
}

type toolButton struct {
	label, hint string
	icon        *ui.SVG
}

// Optical sizing on a 24-unit grid: dense shapes need more whitespace
// than open strokes when both are rendered in an 18 DIP icon slot.
var mosaicIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
	<rect x="4" y="4" width="16" height="16" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5"/>
	<path fill="currentColor" d="M4 4H9.33V9.33H4ZM14.67 4H20V9.33H14.67ZM9.33 9.33H14.67V14.67H9.33ZM4 14.67H9.33V20H4ZM14.67 14.67H20V20H14.67Z"/>
</svg>`))

type drawingTool struct {
	id     tool
	button toolButton
}

// Selection is the default when no drawing tool is active.
var drawingTools = []drawingTool{
	{rectangle, toolButton{"矩形", "矩形 · 拖动控制点调整大小，按住 Shift 画正方形", glyph("M5.5 4.5H18.5Q20.5 4.5 20.5 6.5V17.5Q20.5 19.5 18.5 19.5H5.5Q3.5 19.5 3.5 17.5V6.5Q3.5 4.5 5.5 4.5Z")}},
	{ellipse, toolButton{"椭圆", "椭圆 · 拖动控制点调整大小，按住 Shift 画正圆", glyph("M21 12A9 8.5 0 1 1 3 12A9 8.5 0 1 1 21 12Z")}},
	{line, toolButton{"直线", "直线 · 拖动端点调整，按住 Shift 锁定角度", glyph("M4 20 20 4")}},
	{arrow, toolButton{"箭头", "箭头 · 拖动端点调整，按住 Shift 锁定角度", glyph("M4.5 19.5 19.5 4.5M8.5 4.5H19.5V15.5")}},
	{pen, toolButton{"画笔", "画笔 · 按住拖动绘制", glyph("M4.5 15 15 4.5Q17 2.5 19 4.5L19.5 5Q21.5 7 19.5 9L9 19.5 3.5 20.5ZM13 6.5 17.5 11")}},
	{textTool, toolButton{"文字", "文字 · 拖动调整位置，双击编辑", glyph("M4 7V4H20V7M12 4V20M8 20H16")}},
	{mosaic, toolButton{"马赛克", "马赛克 · 单击点涂，按住拖动涂抹", mosaicIcon}},
}

func shortcutHint(label, key string) string {
	if runtime.GOOS == "darwin" {
		return label + " · ⌘" + key
	}
	return label + " · Ctrl+" + key
}

var commands = []struct {
	id     string
	button toolButton
}{
	{"undo", toolButton{"撤销", shortcutHint("撤销", "Z"), glyph("M9.5 4.5 3 11 9.5 17.5M3 11H14Q21 11 21 19.5")}},
	{"redo", toolButton{"重做", shortcutHint("重做", "Shift+Z"), glyph("M14.5 4.5 21 11 14.5 17.5M21 11H10Q3 11 3 19.5")}},
	{"ocrText", toolButton{"识字", "提取选区文字", glyph("M3.5 8V3.5H8M16 3.5H20.5V8M20.5 16V20.5H16M8 20.5H3.5V16M8 8.5H16M12 8.5V16")}},
	{"ocr", toolButton{"翻译", "识别并翻译选区", glyph("M3 6H14M8.5 3.5V6M12 6Q10.5 13 3.5 16M5.5 9Q7.5 13 10.5 14M12 20.5 16.5 9.5 21 20.5M13.5 17H19.5")}},
	{"imageTranslate", toolButton{"图片翻译", "在截图原位置显示译文", glyph("M10 4H5Q3 4 3 6V18Q3 20 5 20H11M3 16L8 11L11 14M13 20L17 10L21 20M14.5 17H19.5M7 8H8M14 4H21M17.5 4V7")}},
	{"pin", toolButton{"贴图", "贴到屏幕并置顶", glyph("M14 3.5 20.5 10M15 4.5 8.5 10H5.5L4.5 11 13 19.5 14 18.5V15.5L19.5 9M9 15 3.5 20.5")}},
	{"save", toolButton{"保存", shortcutHint("保存 PNG", "S"), glyph("M12 3.5V14.5M7 9.5 12 14.5 17 9.5M3.5 15V18.5Q3.5 20.5 5.5 20.5H18.5Q20.5 20.5 20.5 18.5V15")}},
	{"cancel", toolButton{"取消", "取消 · Esc", glyph("M5 5 19 19M19 5 5 19")}},
	{"copy", toolButton{"复制", "复制图片 · Enter", glyph("M10 8H18.5Q20.5 8 20.5 10V18.5Q20.5 20.5 18.5 20.5H10Q8 20.5 8 18.5V10Q8 8 10 8ZM4 15.5Q3.5 15 3.5 14V5.5Q3.5 3.5 5.5 3.5H14Q15 3.5 15.5 4")}},
}

type toolbarColors struct{ panel, edge, ink, hover, active, accent style.Color }

func toolbarTheme(dark bool) toolbarColors {
	if dark {
		return toolbarColors{style.Hex(design.AppPanelDark), style.Hex("#484b51"), style.Hex(design.AppTextDark), style.Hex(design.PillDark), style.Hex("#273e59"), style.Hex(design.AccentDark)}
	}
	return toolbarColors{style.Hex(design.AppPanelLight), style.Hex(design.BorderLight), style.Hex("#333d4d"), style.Hex("#eef1f5"), style.Hex("#e2efff"), style.Hex(design.SelectionLight)}
}

const (
	toolSize        float32 = 28
	toolMargin      float32 = 2
	toolStride              = toolSize + 2*toolMargin
	styleSize       float32 = 24
	barPadding      float32 = 4
	rowInset                = barPadding - toolMargin
	separatorMargin float32 = 4
	separatorWidth          = 1 + 2*separatorMargin
	paletteHeight           = styleSize + 2*barPadding
	paletteGap              = 5
	paletteSpace            = paletteHeight + paletteGap
)

// Keep the controls on the same side as tools change. When neither
// margin fits a palette, favor leaving the selected pixels unobstructed.
func toolbarPosition(box ui.Rect, h, height float32) (y float32, paletteAbove bool) {
	below := box.Y + box.H + 10
	top := box.Y - height - 10
	if below+height+paletteSpace <= h-6 {
		return below, false
	}
	if top >= 6+paletteSpace {
		return top, true
	}
	if below+height <= h-6 {
		return below, true
	}
	if top >= 6 {
		return top, false
	}
	return max(6, h-height-8), true
}

func toolbarWidth() float32 {
	return toolStride*float32(len(drawingTools)+len(commands)) + 3*separatorWidth + 2*rowInset
}

func toolbarHeight(w float32) float32 {
	if w < toolbarWidth()+10 {
		return 2*toolSize + 2*barPadding
	}
	return toolSize + 2*barPadding
}

func toolbarBounds(box ui.Rect, w, h float32) (ui.Rect, float32, bool) {
	width, cell := toolbarWidth(), toolStride
	compact := w < width+10
	height := toolbarHeight(w)
	if compact {
		available := w - 10 - 2*rowInset
		cell = min(cell, available/float32(len(drawingTools)), (available-2*separatorWidth)/float32(len(commands)))
		width = max(cell*float32(len(drawingTools)), cell*float32(len(commands))+2*separatorWidth) + 2*rowInset
	}
	x := max(5, min(w-width-5, box.X+box.W-width))
	y, above := toolbarPosition(box, h, height)
	return ui.Rect{X: x, Y: y, W: width, H: height}, cell, above
}

func (s *snipScreen) toolbar(r *snipRound, state toolbarState, w, h float32, dark bool) {
	e := r.editor
	colors := toolbarTheme(dark)
	bar, cell, above := toolbarBounds(state.anchor, w, h)
	iconSize := float32(18)
	if v := state.preview; v.enabled {
		bar = previewGeometry(state.anchor, w, h, v.mode == comparison && v.ready).bar
		cell, iconSize = toolStride, 16
		if !dark {
			colors.accent = style.Hex(design.AccentTextLight)
		}
	}
	x, y, width, height := bar.X, bar.Y, bar.W, bar.H
	compact := w < toolbarWidth()+10
	kind, ink, stroke := state.palette, state.ink, state.stroke
	surface := func(key string, x, y, width, height float32) ui.Element {
		return ui.Column().Key(key).Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(width), style.Height(height), style.Align(style.Center), style.Justify(style.Center), style.Background(colors.panel), style.BorderWidth(1), style.BorderColor(colors.edge), style.Radius(10), style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 12, Spread: 0, Color: style.Hex("#0c172b33")})).
			IgnoreInput(r.dragging)
	}
	sep := func() {
		ui.Box().Style(style.Width(1), style.Height(18), style.Margin(0, separatorMargin), style.Background(colors.edge))
	}
	onClick := func(fn func()) func() {
		return func() {
			if !s.live(r) || s.blocked() || e.drag != idle {
				return
			}
			fn()
			s.finishInput(r)
			if e.draft == nil && !r.selection.submitted {
				r.canvas.Focus()
			}
		}
	}
	button := func(key any, item toolButton, disabled bool, fn func()) {
		b := ui.ButtonBase().Key(key).Label(item.label).Tooltip(item.hint).KeepFocus().Disabled(disabled).Style(style.Cursor(style.CursorPointer), style.Width(cell-2*toolMargin), style.Height(toolSize), style.Margin(0, toolMargin), style.Align(style.Center), style.Justify(style.Center), style.Radius(6)).FocusRing(true)
		id, isTool := key.(tool)
		active := isTool && id == state.active
		if isTool {
			b.Role(ui.RoleToggleButton).Checked(active)
		}
		fg := colors.ink
		if active {
			b.Style(style.Background(colors.active))
			fg = colors.accent
		} else if !disabled {
			b.Style(style.Hover(style.Background(colors.hover)))
		}
		if disabled {
			b.Style(style.Opacity(.43))
		} else {
			b.Style(style.Pressed(style.Opacity(.7)))
		}
		b.OnClick(onClick(fn)).Children(func() {
			ui.Icon(item.icon).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(fg))
		})
	}
	if state.preview.enabled {
		surface("translation", x, y, width, height).Style(style.Gap(groupGap)).Children(func() {
			s.translationToolbar(r, state.preview, colors, bar, sep, button, onClick)
		})
		return
	}
	tools := func() {
		for _, item := range drawingTools {
			id, t := item.id, item.button
			if id == textTool && state.editing {
				t.hint = "文字 · Enter 确认，Shift+Enter 换行"
			}
			if id == state.active {
				t.hint += "，再次点击退出"
			}
			button(id, t, false, func() {
				e.toggleTool(id)
				s.refreshEffects(r)
			})
		}
	}
	actions := func() {
		for _, a := range commands {
			if a.id == "ocrText" || a.id == "cancel" {
				sep()
			}
			disabled := a.id == "undo" && !state.undo ||
				a.id == "redo" && !state.redo
			button(a.id, a.button, disabled, func() {
				switch a.id {
				case "cancel":
					s.complete(r, "")
				case "undo", "redo":
					e.commitText()
					e.history(a.id == "redo")
					s.refreshEffects(r)
				default:
					s.complete(r, a.id)
				}
			})
		}
	}
	surface("tools", x, y, width, height).Children(func() {
		if compact {
			ui.Row().Style(style.Align(style.Center)).Children(tools)
			ui.Row().Style(style.Align(style.Center)).Children(actions)
		} else {
			ui.Row().Style(style.Align(style.Center)).Children(func() { tools(); sep(); actions() })
		}
	})
	if kind == selectTool {
		return
	}
	sy := y + height + paletteGap
	if above {
		sy = y - paletteSpace
	}
	showInk := kind != mosaic
	sw := 3*styleSize + 2*barPadding
	if showInk {
		sw += float32(len(inks))*styleSize + separatorWidth
	}
	toolStart := x + (width-cell*float32(len(drawingTools)))/2
	if !compact {
		toolStart = x + rowInset
	}
	slot := slices.IndexFunc(drawingTools, func(t drawingTool) bool { return t.id == kind })
	sx := max(x, min(x+width-sw, toolStart+(float32(slot)+.5)*cell-sw/2))
	surface("style", sx, sy, sw, paletteHeight).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			option := func(key any, label string, selected bool, fn, content func()) {
				b := ui.ButtonBase().Key(key).Style(style.Width(styleSize), style.Height(styleSize), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center), style.Radius(6)).KeepFocus().Label(label).Tooltip(label)
				if selected {
					b.Style(style.Background(colors.active), style.BorderWidth(1), style.BorderColor(colors.accent))
				} else {
					b.Style(style.Hover(style.Background(colors.hover)))
				}
				b.OnClick(onClick(fn)).Children(content)
			}
			if showInk {
				for i, name := range []string{"红色", "黄色", "绿色", "蓝色", "白色", "黑色"} {
					color := style.Hex(inks[i])
					option(inks[i], name, ink == color, func() { s.restyle(r, i, -1) }, func() {
						ui.Box().Style(style.Width(14), style.Height(14), style.Radius(7), style.Background(color), style.BorderWidth(1), style.BorderColor(style.Hex("#80808050")))
					})
				}
				sep()
			}
			for i, name := range []string{"细", "中", "粗"} {
				if kind == textTool {
					name = strconv.Itoa(textSizes[i])
				}
				option(i, name, stroke == e.strokeWidth(kind, i), func() { s.restyle(r, -1, i) }, func() {
					if kind == textTool {
						ui.Text(name).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(colors.ink))
						return
					}
					d := float32(4 + i*3)
					ui.Box().Style(style.Width(d), style.Height(d), style.Radius(d/2), style.Background(colors.ink))
				})
			}
		})
	})
}
