package snip

import (
	"fmt"
	"image"

	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func (s *snipScreen) editorView(c *ui.Context, r *snipRound) {
	e := r.editor
	w, h := c.Size()
	dark := c.Theme().Dark
	area := e.project(r)
	canvas := ui.Box(c.Key(r.task.ID())).Fill().Cursor(e.pointer()).Focusable().AutoFocus().Bind(&e.canvas).Label("截图编辑").
		HandleInput(func(ev ui.InputEvent) bool { return s.editInput(r, ev) })
	if s.blocked() {
		canvas.Cursor(ui.CursorDefault).Draw(func(p *ui.Painter, b ui.Rect) {
			if r.frame != nil {
				p.ImageRegion(r.frame.bitmap, ui.Rect{}, area, ui.ImageOptions{})
			}
			p.Fill(b, ui.Hex(design.SnipVeil), 0)
		})
		return
	}
	showBrush := e.tool == mosaic && e.hasCursor && e.cursor.In(e.box) && (e.drag == drawing || e.drag == idle && canvas.Hovered() && !e.hideTools)
	if showBrush {
		canvas.Cursor(ui.CursorNone)
	}
	canvas.Draw(func(p *ui.Painter, b ui.Rect) {
		if r.frame == nil {
			return
		}
		p.ImageRegion(r.frame.bitmap, ui.Rect{}, area, ui.ImageOptions{})
		e.paint(p, b, r.frame, dark)
		if showBrush {
			e.brushCursor(p)
		}
	})
	anchor := e.toolbarAnchor()
	if anchor.W <= 0 || anchor.H <= 0 {
		return
	}
	bar := s.toolbar(c, r, anchor, w, h)
	if e.draft != nil {
		e.textInput(c, bar)
	}
}

// Hold the toolbar at the last committed crop while the pointer is down.
// The first selection has no committed crop yet.
func (e *editor) toolbarAnchor() ui.Rect {
	if e.hideTools {
		return ui.Rect{}
	}
	switch e.drag {
	case framing, moving, resizing:
		return e.view.rect(e.original)
	default:
		return e.view.rect(e.box)
	}
}

func (e *editor) paint(p *ui.Painter, b ui.Rect, f *snapshotFrame, dark bool) {
	rect := e.box
	if rect.Empty() && e.drag == idle {
		rect = e.hover
	}
	box := e.view.rect(rect)
	veil := ui.Hex(design.SnipVeil)
	if rect.Empty() {
		p.Fill(b, veil, 0)
	} else {
		shadeOutside(p, b, box, veil)
		if !e.box.Empty() {
			p.Clip(box, 0, func() {
				for i, m := range e.marks {
					if e.draft != nil && i == e.selected {
						continue
					}
					m.paint(p, e.view, e.box, e.filters)
				}
				if e.selected >= 0 && e.draft == nil && !e.hideTools {
					e.drawSelection(p, e.marks[e.selected])
				}
			})
		}
		drawCropBorder(p, b, box, e.box.Empty())
		if !e.box.Empty() && (e.drag == idle || e.drag == drawing || e.drag == movingMark || e.drag == reshaping) && !e.hideTools {
			drawGrips(p, b, box)
		}
		if e.hideTools && e.drag == idle {
			return
		}
		label := fmt.Sprintf("%d × %d px", rect.Dx(), rect.Dy())
		lw, _ := p.MeasureText(0, ui.Span{Text: label, Size: design.SnipLabelSize})
		x, y := max(4, min(b.W-lw-20, box.X)), box.Y-31
		if anchor := e.toolbarAnchor(); anchor.W > 0 && anchor.H > 0 {
			height := toolbarHeight(b.W)
			barY, _ := toolbarPosition(anchor, b.H, height)
			if barY < box.Y && barY+height > y {
				y = box.Y + box.H + 7
			}
		}
		if y < 4 || y+24 > b.H-4 {
			// Use an outside margin before covering any of the user's pixels.
			y = box.Y + 7
			switch {
			case box.X >= lw+28:
				x = box.X - lw - 24
			case box.X+box.W+lw+28 <= b.W:
				x = box.X + box.W + 8
			default:
				x = min(x+7, b.W-lw-20)
			}
		}
		y = max(4, min(y, b.H-28))
		drawSizeBadge(p, x, y, lw, label)
	}
	if e.hasCursor && (e.box.Empty() || e.drag == framing || e.drag == resizing) {
		e.loupe(p, b, f, toolbarTheme(dark))
	}
}

const (
	loupeCell               = 10
	loupeColumns, loupeRows = 13, 11
	loupeInset              = 6
	loupeWidth              = loupeColumns*loupeCell + 2*loupeInset
	loupeHeight             = loupeRows*loupeCell + loupeInset + 34
)

func loupePosition(at, size, available float32) float32 {
	const gap, margin = 22, 10
	start := at + gap
	if start+size+margin > available {
		start = at - gap - size
	}
	return max(0, min(max(margin, start), available-size))
}

func (e *editor) loupe(p *ui.Painter, b ui.Rect, f *snapshotFrame, colors toolbarColors) {
	x, y := e.view.point(e.cursor)
	x, y = loupePosition(x, loupeWidth, b.W), loupePosition(y, loupeHeight, b.H)
	panel := ui.Rect{X: x, Y: y, W: loupeWidth, H: loupeHeight}
	p.Shadow(panel, 13, 0, 3, 12, 0, ui.Hex("#0c172b33"))
	p.Fill(panel, colors.panel, 13)
	p.Stroke(panel, colors.edge, 13, 1)
	grid := ui.Rect{X: x + loupeInset, Y: y + loupeInset, W: loupeColumns * loupeCell, H: loupeRows * loupeCell}
	p.Clip(grid, 8, func() {
		// Clamp samples individually so the target stays centered at display edges.
		light, dark := ui.Hex("#ffffff50"), ui.Hex("#18243422")
		white, ink := ui.Hex("#ffffff"), ui.Hex("#182434b3")
		hairline := 1 / p.Scale()
		for row := range loupeRows {
			for col := range loupeColumns {
				q := e.clamp(e.cursor.Add(image.Pt(col-loupeColumns/2, row-loupeRows/2)))
				r, g, bl, _ := f.image.At(q.X, q.Y).RGBA()
				cell := ui.Rect{X: grid.X + float32(col*loupeCell), Y: grid.Y + float32(row*loupeCell), W: loupeCell, H: loupeCell}
				p.Fill(cell, ui.RGBA(uint8(r>>8), uint8(g>>8), uint8(bl>>8), 1), 0)
				// Use local contrast so the grid survives both paper and dark text.
				line, guide := light, white
				if 3*r+6*g+bl > 10*186*257 {
					line, guide = dark, ink
				}
				if row > 0 {
					p.Fill(ui.Rect{X: cell.X, Y: cell.Y, W: cell.W, H: hairline}, line, 0)
				}
				if col > 0 {
					p.Fill(ui.Rect{X: cell.X, Y: cell.Y, W: hairline, H: cell.H}, line, 0)
				}
				// Each arm can land on a different side of a light/dark boundary.
				dx, dy := col-loupeColumns/2, row-loupeRows/2
				if dx*dx+dy*dy == 1 {
					arm := ui.Rect{X: cell.X + 2, Y: cell.Y + 4, W: 6, H: 2}
					if dx == 0 {
						arm = ui.Rect{X: cell.X + 4, Y: cell.Y + 2, W: 2, H: 6}
					}
					p.Fill(arm, guide, 0)
				}
			}
		}
	})
	p.Stroke(grid, ui.Hex("#10182820"), 8, 1)
	drawLoupeTarget(p, grid.X+grid.W/2, grid.Y+grid.H/2)
	hex := e.colorAt(f)
	cy := grid.Y + grid.H + 17
	swatch := ui.Rect{X: x + 10, Y: cy - 7, W: 14, H: 14}
	p.Fill(swatch, ui.Hex(hex), 4)
	p.Stroke(swatch, colors.edge, 4, 1)
	p.Text(x+31, cy-8, hex, 12, colors.ink)
	key := ui.Rect{X: x + loupeWidth - 29, Y: cy - 9, W: 19, H: 18}
	p.Stroke(key, colors.edge, 5, 1)
	p.Text(key.X+5, cy-7, "C", 11, colors.ink)
}

func drawLoupeTarget(p *ui.Painter, x, y float32) {
	// Outline the sampled cell from outside so its color remains unobstructed.
	const half = loupeCell / 2
	white, black := ui.Hex("#ffffff"), ui.Hex("#111827")
	for i, c := range []ui.Color{white, black} {
		r := float32(half + 2 - i)
		p.Stroke(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, c, 0, 1)
	}
}

// A dashed contour distinguishes an editable object from the crop handles.
func drawMarkSelection(p *ui.Painter, r ui.Rect) {
	var path ui.Path
	path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(r.X, r.Y+r.H).Close()
	p.StrokePath(&path, 1, ui.Hex("#ffffffcc"))
	path.Dash(0, 4, 3)
	p.StrokePath(&path, 1, ui.Hex(design.SelectionLight))
}
