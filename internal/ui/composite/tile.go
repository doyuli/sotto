// Package composite draws native UI layers over screenshot pixels.
package composite

import (
	"image"
	"image/draw"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tile paints onto a subimage of the zero-origin image backing background.
// Coordinates passed to paint are local to the tile.
//
// RenderDraw has an opaque background. Supply the exact source pixels at
// 1:1 for screenshots, so uncovered pixels never pick up the theme color.
func Tile(dst *image.RGBA, background *ui.Bitmap, paint func(*ui.Painter)) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	if dst.Opaque() {
		out := ui.RenderDraw(w, h, 1, func(p *ui.Painter, r ui.Rect) {
			src := ui.Rect{X: float32(dst.Rect.Min.X), Y: float32(dst.Rect.Min.Y), W: r.W, H: r.H}
			p.ImageRegion(background, src, r)
			paint(p)
		})
		draw.Draw(dst, dst.Rect, out, image.Point{}, draw.Src)
		return
	}
	// For a translucent source recover the premultiplied layer. Black
	// gives the ink, white adds just the uncovered fraction of each pixel.
	render := func(bg s.Color) *image.RGBA {
		return ui.RenderDraw(w, h, 1, func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, bg, 0)
			paint(p)
		})
	}
	ink, white := render(s.Hex("#000000")), render(s.Hex("#ffffff"))
	for i := 0; i < len(ink.Pix); i += 4 {
		ink.Pix[i+3] = 255 - (white.Pix[i] - ink.Pix[i])
	}
	draw.Draw(dst, dst.Rect, ink, image.Point{}, draw.Over)
}
