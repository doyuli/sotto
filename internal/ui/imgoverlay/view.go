package imgoverlay

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
)

func (p *panel) view(c *ui.Context) {
	c.Root().Background(ui.Transparent)

	if c.Shortcut(0, ui.KeyEscape) {
		p.win.Update(p.win.Close)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyC) {
		p.exportImage(false, c.Now())
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) {
		p.exportImage(true, c.Now())
	}

	content := p.layout.content
	cx, cy := float32(content.X), float32(content.Y)
	cw, ch := float32(content.Width), float32(content.Height)

	cursor := p.canvasCursor()

	// Expand the interactive canvas slightly so corner resize handles remain easy to grab.
	pad := float32(handleHitRadius)
	hitX := max(float32(0), cx-pad)
	hitY := max(float32(0), cy-pad)
	hitW := cw + (cx - hitX) + pad
	hitH := ch + (cy - hitY) + pad

	canvas := ui.Box(c.Key("canvas")).Absolute().Left(hitX).Top(hitY).Size(hitW, hitH).
		Focusable().AutoFocus().Cursor(cursor).Label("截图翻译结果").HandleInput(p.input)
	hovered := canvas.Hovered() || p.resizing != cornerNone

	canvas.Draw(func(painter *ui.Painter, _ ui.Rect) {
		imgRect := ui.Rect{X: cx, Y: cy, W: cw, H: ch}
		painter.Shadow(imgRect, 0, 0, 2, 10, 0, ui.Hex("#0c172b38"))
		painter.Shadow(imgRect, 0, 0, 1, 3, 0, ui.Hex("#0c172b22"))

		if p.compare && p.transBitmap != nil {
			pw := float32(p.layout.paneWidth)
			leftRect := ui.Rect{X: cx, Y: cy, W: pw, H: ch}
			rightRect := ui.Rect{X: cx + pw + compareGap, Y: cy, W: pw, H: ch}
			if p.origBitmap != nil {
				painter.ImageRegion(p.origBitmap, ui.Rect{}, leftRect, ui.ImageOptions{})
			}
			painter.ImageRegion(p.transBitmap, ui.Rect{}, rightRect, ui.ImageOptions{})
			divider := ui.Rect{X: cx + pw, Y: cy, W: compareGap, H: ch}
			painter.Fill(divider, ui.Hex("#2898ff"), 0)
		} else {
			bmp := p.transBitmap
			if bmp == nil || p.showOriginal {
				bmp = p.origBitmap
			}
			if bmp != nil {
				painter.ImageRegion(bmp, ui.Rect{}, imgRect, ui.ImageOptions{})
			}
		}

		borderColor := ui.Hex("#ffffffcc")
		if hovered || p.drag {
			borderColor = ui.Hex(design.SnipBorder)
		}
		painter.Stroke(imgRect, borderColor, 0, 1.5)

		// Draw crisp corner resize handles when hovered or resizing.
		if hovered || p.resizing != cornerNone {
			for _, pt := range [4][2]float32{
				{cx, cy},
				{cx + cw, cy},
				{cx, cy + ch},
				{cx + cw, cy + ch},
			} {
				dot := ui.Rect{X: pt[0] - 4, Y: pt[1] - 4, W: 8, H: 8}
				painter.Fill(dot, ui.Hex("#ffffff"), 4)
				painter.Stroke(dot, ui.Hex(design.SnipBorder), 4, 1.5)
			}
		}
	})

	// Subtle pane labels in side-by-side comparison mode.
	if p.compare && p.transBitmap != nil && ch >= 36 && p.layout.paneWidth >= 56 {
		pw := float32(p.layout.paneWidth)
		renderCornerBadge(c.Key("badge-orig"), cx+6, cy+6, "原图")
		renderCornerBadge(c.Key("badge-trans"), cx+pw+compareGap+6, cy+6, "译文")
	} else if p.showOriginal && p.transBitmap != nil && ch >= 36 && cw >= 56 {
		renderCornerBadge(c.Key("badge-peek"), cx+6, cy+6, "原图")
	}

	// Loading status pill while recognizing or translating. Once progressive
	// translation pixels appear, tuck the pill into the top-right corner so it
	// does not block reading.
	if p.phase == phaseRecognizing || p.phase == phaseTranslating {
		label := "正在识别文字…"
		if p.phase == phaseTranslating {
			label = "正在翻译…"
		}
		p.renderLoadingPill(c, cx, cy, cw, ch, label, p.phase == phaseTranslating && p.transBitmap != nil)
	}

	// Error banner over the image when recognition or translation fails.
	if p.phase == phaseError && p.errMsg != "" {
		p.renderErrorBanner(c, cx, cy, cw, ch)
	}

	// Transient zoom / copy feedback pill.
	if remaining := p.feedbackUntil.Sub(c.Now()); remaining > 0 {
		c.After(remaining)
		if cw >= 58 && ch >= 26 {
			ui.Column(c.Key("feedback")).Absolute().Left(cx).Top(cy).Size(cw, ch).Center().IgnoreInput(true).Children(func() {
				ui.Text(c, p.feedback).SingleLine().FontSize(12).TextColor(ui.Hex("#ffffff")).
					Background(ui.Hex("#142134e0")).Padding(4, 9).Radius(6)
			})
		}
	}

	p.renderToolbar(c)
}

func renderCornerBadge(c *ui.Context, x, y float32, text string) {
	ui.Row(c).Absolute().Left(x).Top(y).IgnoreInput(true).
		Background(ui.Hex("#142134cc")).Padding(2, 6).Radius(4).Children(func() {
		ui.Text(c, text).SingleLine().FontSize(11).TextColor(ui.Hex("#ffffff"))
	})
}

func (p *panel) renderLoadingPill(c *ui.Context, cx, cy, cw, ch float32, label string, corner bool) {
	reduceMotion := c.Preferences().ReduceMotion
	host := ui.Column(c.Key("loading")).Absolute().Left(cx).Top(cy).Size(cw, ch).IgnoreInput(true)
	if corner {
		host.Padding(8).AlignItems(ui.End).Justify(ui.Start)
	} else {
		host.Center()
	}
	host.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Background(ui.Hex("#142134e6")).Padding(6, 12).Radius(8).
			Shadow(0, 2, 8, 0, ui.Hex("#00000033")).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
				for i := range 3 {
					dot := ui.Box(c).Size(4, 4).Radius(2).Background(ui.Hex("#ffffff"))
					if !reduceMotion {
						phase := float32(i) * 0.25
						loop := dot.Loop("img-dot", 900*time.Millisecond, ui.Bounce(ui.EaseInOut))
						alpha := 0.35 + 0.65*float32((loop+phase)-float32(int(loop+phase)))
						dot.Opacity(alpha)
					} else {
						dot.Opacity(0.75)
					}
				}
			})
			ui.Text(c, label).SingleLine().FontSize(12).TextColor(ui.Hex("#ffffff"))
		})
	})
}

func (p *panel) renderErrorBanner(c *ui.Context, cx, cy, cw, ch float32) {
	maxW := max(float32(140), min(cw-16, 360))
	ui.Column(c.Key("error")).Absolute().Left(cx).Top(cy).Size(cw, ch).Center().IgnoreInput(true).Children(func() {
		ui.Row(c).MaxWidth(maxW).Background(ui.Hex("#2b1518eb")).Border(1, ui.Hex("#ff8a8a66")).
			Padding(7, 11).Radius(8).Shadow(0, 2, 8, 0, ui.Hex("#00000038")).Children(func() {
			ui.Text(c, p.errMsg).FontSize(12).TextColor(ui.Hex("#ffd4d4"))
		})
	})
}

func (p *panel) canvasCursor() ui.Cursor {
	corner := p.resizing
	if corner == cornerNone {
		corner = p.hoverCorner
	}
	switch corner {
	case cornerNW, cornerSE:
		return ui.CursorResizeNWSE
	case cornerNE, cornerSW:
		return ui.CursorResizeNESW
	}
	if p.drag {
		return ui.CursorGrabbing
	}
	return ui.CursorGrab
}

func (p *panel) hitCorner(winX, winY float32) resizeCorner {
	c := p.layout.content
	left, top := float32(c.X), float32(c.Y)
	right, bottom := left+float32(c.Width), top+float32(c.Height)
	near := func(ax, ay float32) bool {
		return math.Abs(float64(winX-ax)) <= handleHitRadius && math.Abs(float64(winY-ay)) <= handleHitRadius
	}
	switch {
	case near(left, top):
		return cornerNW
	case near(right, top):
		return cornerNE
	case near(left, bottom):
		return cornerSW
	case near(right, bottom):
		return cornerSE
	default:
		return cornerNone
	}
}

func (p *panel) input(ev ui.InputEvent) bool {
	if p.closed || p.original == nil {
		return false
	}
	// Convert element-local pointer coordinates into window-local coordinates.
	content := p.layout.content
	hitX := max(float32(0), float32(content.X)-handleHitRadius)
	hitY := max(float32(0), float32(content.Y)-handleHitRadius)
	winX, winY := hitX+ev.X, hitY+ev.Y

	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button == 1 {
			return true
		}
		if ev.Button != 0 {
			return false
		}
		if corner := p.hitCorner(winX, winY); corner != cornerNone && !p.compare {
			p.resizing = corner
			p.resizeStart = p.imgRect
			p.resizeDown = p.cursor()
			return true
		}
		if ev.Clicks == 2 {
			p.adjustZoom(winX-float32(content.X), winY-float32(content.Y), 0, ev.Time)
			return true
		}
		p.drag = true
		p.dragOrigin = p.imgRect
		p.dragDown = p.cursor()
		return true

	case ui.InputPointerMove:
		if p.resizing != cornerNone {
			q := p.cursor()
			next := resizeImageRect(p.resizeStart, p.original.Bounds().Size(), p.resizing, q.X-p.resizeDown.X, q.Y-p.resizeDown.Y)
			if next != p.imgRect {
				p.imgRect = next
				p.applyLayout()
			}
			return true
		}
		if p.drag {
			q := p.cursor()
			p.imgRect.X = p.dragOrigin.X + q.X - p.dragDown.X
			p.imgRect.Y = p.dragOrigin.Y + q.Y - p.dragDown.Y
			p.applyLayout()
			return true
		}
		corner := cornerNone
		if !p.compare {
			corner = p.hitCorner(winX, winY)
		}
		if corner != p.hoverCorner {
			p.hoverCorner = corner
			p.win.Invalidate()
		}
		return false

	case ui.InputPointerUp:
		wasResizing := p.resizing != cornerNone
		p.drag = false
		p.resizing = cornerNone
		if wasResizing && p.initial.X > 0 {
			pct := float64(max(p.imgRect.Width, p.imgRect.Height)) / float64(max(p.initial.X, p.initial.Y))
			p.showFeedback(fmt.Sprintf("%.0f%%", pct*100), ev.Time)
		}
		if ev.Button == 1 && !ev.Canceled && p.popup != nil {
			p.win.Update(p.popup)
		}
		return true

	case ui.InputScroll, ui.InputZoom:
		factor := math.Exp(-float64(ev.DY) * 0.004)
		if ev.Kind == ui.InputZoom {
			factor = float64(ev.Scale)
		}
		if factor > 0 {
			p.adjustZoom(winX-float32(content.X), winY-float32(content.Y), factor, ev.Time)
		}
		return true

	case ui.InputCommand:
		if ev.Text == "copy" {
			p.exportImage(false, ev.Time)
			return true
		}

	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeyEscape:
			p.win.Update(p.win.Close)
			return true
		case ui.KeySpace:
			if !p.compare && p.transBitmap != nil {
				p.showOriginal = !p.showOriginal
				p.win.Invalidate()
				return true
			}
		case ui.Key0, ui.KeyMinus, ui.KeyEqual:
			factor := 0.0
			if ev.Key == ui.KeyMinus {
				factor = 1 / zoomStep
			} else if ev.Key == ui.KeyEqual {
				factor = zoomStep
			}
			p.zoomCentered(factor, ev.Time)
			return true
		}
		if ev.Mods&(ui.Super|ui.Ctrl) != 0 && (ev.Key == ui.KeyC || ev.Key == ui.KeyS) {
			p.exportImage(ev.Key == ui.KeyS, ev.Time)
			return true
		}
	}
	return false
}
