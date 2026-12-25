package snip

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func glyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="` + path + `" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" fill="none"/></svg>`))
}

type toolButton struct {
	label string
	icon  *ui.SVG
}

// Optical sizing on a 24-unit grid: dense shapes need more whitespace
// than open strokes when both are rendered in an 18 DIP icon slot.
var mosaicIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
	<rect x="4" y="4" width="16" height="16" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.5"/>
	<path fill="currentColor" d="M4 4H9.33V9.33H4ZM14.67 4H20V9.33H14.67ZM9.33 9.33H14.67V14.67H9.33ZM4 14.67H9.33V20H4ZM14.67 14.67H20V20H14.67Z"/>
</svg>`))

var drawingTools = [...]toolButton{
	selectTool: {"选择", glyph("M4.5 3.5 20 12 13 13.5 10 20.5Z")},
	rectangle:  {"矩形", glyph("M5.5 4.5H18.5Q20.5 4.5 20.5 6.5V17.5Q20.5 19.5 18.5 19.5H5.5Q3.5 19.5 3.5 17.5V6.5Q3.5 4.5 5.5 4.5Z")},
	ellipse:    {"椭圆", glyph("M21 12A9 8.5 0 1 1 3 12A9 8.5 0 1 1 21 12Z")},
	line:       {"直线", glyph("M4 20 20 4")},
	arrow:      {"箭头", glyph("M4.5 19.5 19.5 4.5M8.5 4.5H19.5V15.5")},
	pen:        {"画笔", glyph("M4.5 15 15 4.5Q17 2.5 19 4.5L19.5 5Q21.5 7 19.5 9L9 19.5 3.5 20.5ZM13 6.5 17.5 11")},
	textTool:   {"文字", glyph("M4 7V4H20V7M12 4V20M8 20H16")},
	mosaic:     {"马赛克", mosaicIcon},
	blur:       {"模糊", glyph("M12 3C10 6.5 5 10.5 5 14A7 7 0 0 0 19 14C19 10.5 14 6.5 12 3ZM9 14Q9 17 12 17")},
}
var commands = []struct {
	label, id string
	icon      *ui.SVG
}{
	{"撤销", "undo", glyph("M9.5 4.5 3 11 9.5 17.5M3 11H14Q21 11 21 19.5")},
	{"重做", "redo", glyph("M14.5 4.5 21 11 14.5 17.5M21 11H10Q3 11 3 19.5")},
	{"识字", "ocrText", glyph("M3.5 8V3.5H8M16 3.5H20.5V8M20.5 16V20.5H16M8 20.5H3.5V16M8 8.5H16M12 8.5V16")},
	{"翻译", "ocr", glyph("M3 6H14M8.5 3.5V6M12 6Q10.5 13 3.5 16M5.5 9Q7.5 13 10.5 14M12 20.5 16.5 9.5 21 20.5M13.5 17H19.5")},
	{"贴图", "pin", glyph("M14 3.5 20.5 10M15 4.5 8.5 10H5.5L4.5 11 13 19.5 14 18.5V15.5L19.5 9M9 15 3.5 20.5")},
	{"保存", "save", glyph("M12 3.5V14.5M7 9.5 12 14.5 17 9.5M3.5 15V18.5Q3.5 20.5 5.5 20.5H18.5Q20.5 20.5 20.5 18.5V15")},
	{"取消", "", glyph("M5 5 19 19M19 5 5 19")},
	{"复制", "copy", glyph("M10 8H18.5Q20.5 8 20.5 10V18.5Q20.5 20.5 18.5 20.5H10Q8 20.5 8 18.5V10Q8 8 10 8ZM4 15.5Q3.5 15 3.5 14V5.5Q3.5 3.5 5.5 3.5H14Q15 3.5 15.5 4")},
}

type toolbarColors struct{ panel, edge, ink, hover, active, accent ui.Color }

func toolbarTheme(dark bool) toolbarColors {
	if dark {
		return toolbarColors{ui.Hex(design.AppPanelDark), ui.Hex("#484b51"), ui.Hex(design.AppTextDark), ui.Hex(design.PillDark), ui.Hex("#273e59"), ui.Hex(design.AccentDark)}
	}
	return toolbarColors{ui.Hex(design.AppPanelLight), ui.Hex(design.BorderLight), ui.Hex("#333d4d"), ui.Hex("#eef1f5"), ui.Hex("#e2efff"), ui.Hex(design.SelectionLight)}
}

func toolHint(label string) string {
	mod := "Ctrl+"
	if runtime.GOOS == "darwin" {
		mod = "⌘"
	}
	switch label {
	case "选择":
		return "选择标注，拖动调整位置"
	case "矩形":
		return "矩形 · 按住 Shift 画正方形"
	case "椭圆":
		return "椭圆 · 按住 Shift 画正圆"
	case "直线", "箭头":
		return label + " · 按住 Shift 锁定角度"
	case "文字":
		return "文字 · 双击已有文字可修改"
	case "复制":
		return "复制图片 · Enter"
	case "取消":
		return "取消 · Esc"
	case "保存":
		return "保存 PNG · " + mod + "S"
	case "撤销":
		return "撤销 · " + mod + "Z"
	case "重做":
		return "重做 · " + mod + "Shift+Z"
	case "贴图":
		return "贴到屏幕并置顶"
	case "识字":
		return "提取选区文字"
	case "翻译":
		return "识别并翻译选区"
	}
	return label
}

// Keep the controls on the same side as tools change. When neither
// margin fits a palette, favor leaving the selected pixels unobstructed.
func toolbarPosition(box ui.Rect, h, height float32) (y float32, paletteAbove bool) {
	below := box.Y + box.H + 10
	top := box.Y - height - 10
	if below+height+43 <= h-6 {
		return below, false
	}
	if top >= 49 {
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

func toolbarHeight(w float32) float32 {
	if w < 610 {
		return 78
	}
	return 44
}

func (s *snipScreen) toolbar(c *ui.Context, r *snipRound, w, h float32) {
	e := r.editor
	colors := toolbarTheme(c.Theme().Dark)
	box := e.view.rect(e.box)
	compact := w < 610
	cell := min(float32(32), (w-32)/9)
	width := cell*17 + 47
	height := toolbarHeight(w)
	if compact {
		width = cell*9 + 14

	}
	kind := e.tool
	ink := ui.Hex(inks[e.color])
	stroke := e.strokeWidth(kind, e.size)
	if e.selected >= 0 {
		m := e.marks[e.selected]
		kind, ink, stroke = m.kind, m.ink, m.width
	}
	styles := kind != selectTool
	x := max(5, min(w-width-5, box.X+box.W-width))
	y, above := toolbarPosition(box, h, height)
	surface := func(key string, x, y, width, height float32) ui.Element {
		return ui.Column(c.Key(key)).Absolute().Left(x).Top(y).Size(width, height).Center().
			Background(colors.panel).Border(1, colors.edge).Radius(12).Shadow(0, 3, 12, 0, ui.Hex("#0c172b33"))
	}
	sep := func() { ui.Box(c).Size(1, 18).Margin(0, 5).Background(colors.edge) }
	button := func(label string, icon *ui.SVG, active, disabled bool, fn func()) {
		b := ui.ButtonBase(c.Key(label)).Label(label).Tooltip(toolHint(label)).KeepFocus().Disabled(disabled).Cursor(ui.CursorPointer).Size(cell, 31).Center().Radius(7).FocusRing(true)
		fg := colors.ink
		switch {
		case active:
			b.Background(colors.active)
			fg = colors.accent
		case b.Hovered() && !disabled:
			b.Background(colors.hover)
		}
		if disabled {
			b.Opacity(.43)
		} else if b.Pressed() {
			b.Opacity(.7)
		}
		b.OnClick(func() {
			if s.round == r && r.task.Valid() {
				fn()
				e.canvas.Focus(c)
			}
		}).Children(func() {
			ui.Icon(c, icon).Size(18, 18).TextColor(fg)
		})
	}
	tools := func() {
		for i, t := range drawingTools {
			button(t.label, t.icon, e.tool == tool(i), false, func() { e.tool = tool(i); e.selected = -1 })
		}
	}
	actions := func() {
		for i, a := range commands {
			if i == 2 || i == 6 {
				sep()
			}
			button(a.label, a.icon, false, a.id == "undo" && len(e.undo) == 0 || a.id == "redo" && len(e.redo) == 0, func() {
				switch a.id {
				case "undo", "redo":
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
			ui.Row(c).AlignItems(ui.Center).Children(tools)
			ui.Row(c).AlignItems(ui.Center).Children(actions)
		} else {
			ui.Row(c).AlignItems(ui.Center).Children(func() { tools(); sep(); actions() })
		}
	})
	if !styles {
		return
	}
	sy := y + height + 5
	if above {
		sy = y - 43
	}
	showInk := kind != mosaic && kind != blur
	sw := float32(94)
	if showInk {
		sw += float32(len(inks))*26 + 11
	}
	sx := max(x, min(x+width-sw, x+(float32(kind)+.5)*cell-sw/2+7))
	surface("style", sx, sy, sw, 38).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			option := func(label string, selected bool, d float32, ink ui.Color, fn func()) {
				b := ui.ButtonBase(c.Key(label)).Size(26, 26).KeepFocus().Label(label).Tooltip(label).Cursor(ui.CursorPointer).Center().Radius(7)
				if selected {
					b.Background(colors.active).Border(1, colors.accent)
				} else if b.Hovered() {
					b.Background(colors.hover)
				}
				b.OnClick(func() {
					if s.round == r && r.task.Valid() {
						fn()
						e.canvas.Focus(c)
					}
				}).Children(func() {
					dot := ui.Box(c).Size(d, d).Radius(d / 2).Background(ink)
					if d > 10 {
						dot.Border(1, ui.Hex("#80808050"))
					}
				})
			}
			if showInk {
				for i, name := range []string{"红色", "黄色", "绿色", "蓝色", "白色", "黑色"} {
					option(name, ink == ui.Hex(inks[i]), 14, ui.Hex(inks[i]), func() { s.restyle(r, i, -1) })
				}
				sep()
			}
			for i, name := range []string{"细", "中", "粗"} {
				option(name, stroke == e.strokeWidth(kind, i), float32(4+i*3), colors.ink, func() { s.restyle(r, -1, i) })
			}
		})
	})
}
