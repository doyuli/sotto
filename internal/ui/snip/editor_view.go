package snip

import (
	"fmt"
	"image"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func (r *snipRound) showBrush() bool {
	e := r.editor
	return e.tool == mosaic && e.hasCursor && e.cursor.In(e.box) && (e.drag == drawing || e.drag == idle && r.hovered && !e.hideTools)
}

func (s *snipScreen) cursorShape(r *snipRound) style.CursorShape {
	if s.blocked() {
		return style.CursorDefault
	}
	if r.pending != nil || r.editor == nil {
		return style.CursorCrosshair
	}
	if r.showBrush() {
		return style.CursorNone
	}
	return r.editor.pointer()
}

type toolbarState struct {
	preview             previewState
	anchor              ui.Rect
	active, palette     tool // The selected mark can have a different palette than the active tool.
	ink                 style.Color
	stroke              int
	editing, undo, redo bool
}

func (s *snipScreen) toolbarState(r *snipRound) toolbarState {
	e := r.editor
	if s.blocked() || e == nil || r.pending != nil || e.hideTools {
		return toolbarState{}
	}
	if t := e.translation; t != nil {
		return toolbarState{anchor: e.toolbarAnchor(), preview: t.state()}
	}
	changed := e.hasTextEdit()
	state := toolbarState{
		anchor: e.toolbarAnchor(), active: e.tool, editing: e.draft != nil,
		undo: len(e.undo) > 0 || changed, redo: len(e.redo) > 0 && !changed,
	}
	switch {
	case e.draft != nil:
		state.palette, state.ink, state.stroke = textTool, e.draft.ink, e.draft.width
	case e.selected >= 0:
		m := e.marks[e.selected]
		state.palette, state.ink, state.stroke = m.kind, m.ink, m.width
	case e.tool != selectTool:
		state.palette, state.ink, state.stroke = e.tool, style.Hex(inks[e.color]), e.strokeWidth(e.tool, e.size)
	}
	return state
}

func (s *snipScreen) editorControls(r *snipRound) {
	c := ui.Current()
	r.scan()
	type toolbarLayout struct {
		toolbarState
		size ui.Size
		dark bool
	}
	ui.DynamicOn(func() toolbarLayout { return toolbarLayout{r.tools.Get(), c.Size().Get(), c.Theme().Dark} }, func(l toolbarLayout) {
		if l.anchor.W > 0 && l.anchor.H > 0 {
			s.toolbar(r, l.toolbarState, l.size.Width, l.size.Height, l.dark)
		}
	})
	ui.DynamicOn(r.draft.Get, func(d *textDraft) {
		if d != nil {
			s.textInput(r, d)
		}
	})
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
	veil := style.Hex(design.SnipVeil)
	if rect.Empty() {
		p.Fill(b, veil, 0)
	} else {
		if e.translation != nil && !e.box.Empty() && !e.hideTools && (e.drag == idle || e.drag == pendingMove) {
			g := e.previewAt(b.W, b.H)
			if g.split {
				// Both scaled images include the marks. Dim the original frame once.
				p.Fill(b, veil, 0)
			} else {
				e.paintCrop(p, b, box, veil)
			}
			e.paintPreview(p, b, g, dark)
			return
		}
		e.paintCrop(p, b, box, veil)
		drawCropBorder(p, b, box, e.box.Empty())
		if !e.box.Empty() && !e.hideTools && e.drag != framing && e.drag != moving && e.drag != resizing {
			drawGrips(p, b, box)
		}
		if e.hideTools && e.drag == idle {
			return
		}
		label := fmt.Sprintf("%d × %d px", rect.Dx(), rect.Dy())
		layout := p.ShapeText(label, style.FontSize(design.SnipLabelSize), 0)
		lw := layout.Width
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
		drawSizeBadge(p, x, y, layout)
	}
	if e.hasCursor && (e.box.Empty() || e.drag == framing || e.drag == resizing) {
		e.loupe(p, b, f, toolbarTheme(dark))
	}
}

func (e *editor) paintCrop(p *ui.Painter, b, box ui.Rect, veil style.Color) {
	shadeOutside(p, b, box, veil)
	if e.box.Empty() || len(e.marks) == 0 {
		return
	}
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
	p.Shadow(panel, 13, 0, 3, 12, 0, style.Hex("#0c172b33"))
	p.Fill(panel, colors.panel, 13)
	p.Border(panel, colors.edge, 1, 13)
	grid := ui.Rect{X: x + loupeInset, Y: y + loupeInset, W: loupeColumns * loupeCell, H: loupeRows * loupeCell}
	p.Clip(grid, 8, func() {
		// Clamp samples individually so the target stays centered at display edges.
		light, dark := style.Hex("#ffffff50"), style.Hex("#18243422")
		white, ink := style.Hex("#ffffff"), style.Hex("#182434b3")
		hairline := 1 / p.Scale()
		for row := range loupeRows {
			for col := range loupeColumns {
				q := e.clamp(e.cursor.Add(image.Pt(col-loupeColumns/2, row-loupeRows/2)))
				r, g, bl, _ := f.image.At(q.X, q.Y).RGBA()
				cell := ui.Rect{X: grid.X + float32(col*loupeCell), Y: grid.Y + float32(row*loupeCell), W: loupeCell, H: loupeCell}
				p.Fill(cell, style.RGBA(uint8(r>>8), uint8(g>>8), uint8(bl>>8), 1), 0)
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
	p.Border(grid, style.Hex("#10182820"), 1, 8)
	drawLoupeTarget(p, grid.X+grid.W/2, grid.Y+grid.H/2)
	hex := e.colorAt(f)
	cy := grid.Y + grid.H + 17
	swatch := ui.Rect{X: x + 10, Y: cy - 7, W: 14, H: 14}
	p.Fill(swatch, style.Hex(hex), 4)
	p.Border(swatch, colors.edge, 1, 4)
	p.Text(p.ShapeText(hex, style.FontSize(12), 0), x+31, cy-8, colors.ink)
	key := ui.Rect{X: x + loupeWidth - 29, Y: cy - 9, W: 19, H: 18}
	p.Border(key, colors.edge, 1, 5)
	p.Text(p.ShapeText("C", style.FontSize(11), 0), key.X+5, cy-7, colors.ink)
}

func drawLoupeTarget(p *ui.Painter, x, y float32) {
	// Outline the sampled cell from outside so its color remains unobstructed.
	const half = loupeCell / 2
	white, black := style.Hex("#ffffff"), style.Hex("#111827")
	for i, c := range []style.Color{white, black} {
		r := float32(half + 2 - i)
		p.Border(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, c, 1, 0)
	}
}

// A dashed contour distinguishes an editable object from the crop handles.
func drawMarkSelection(p *ui.Painter, r ui.Rect) {
	var path ui.Path
	path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(r.X, r.Y+r.H).Close()
	p.StrokePath(&path, 1, style.Hex("#ffffffcc"))
	path.Dash(0, 4, 3)
	p.StrokePath(&path, 1, style.Hex(design.SelectionLight))
}
