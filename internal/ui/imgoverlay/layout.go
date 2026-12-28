package imgoverlay

import (
	"image"
	"math"

	"github.com/egoist/mygo"
)

const (
	shadowMargin    = 16
	toolbarGap      = 8
	toolbarHeight   = 36
	toolbarMinWidth = 436
	compareGap      = 2
	minZoomSide     = 72
	maxZoomSide     = 8192
	zoomStep        = 1.2
	handleHitRadius = 10
)

// panelLayout describes the window frame and the window-local rectangles of
// both the image surface and the floating toolbar.
type panelLayout struct {
	frame        mygo.Rectangle // global logical bounds of the native transparent window
	content      mygo.Rectangle // window-local image surface rect (single or side-by-side)
	bar          mygo.Rectangle // window-local toolbar rect
	paneWidth    int            // width of one image pane (equals content.Width when !compare)
	toolbarAbove bool
}

// computeLayout positions the image at its screen coordinates (expanding for
// side-by-side comparison within work when compare is true) and places the
// toolbar directly below or above it without clipping outside work.
func computeLayout(imgRect mygo.Rectangle, compare bool, work mygo.Rectangle) panelLayout {
	imgW := max(1, imgRect.Width)
	imgH := max(1, imgRect.Height)
	paneW := imgW
	contentW := imgW
	contentH := imgH

	if compare {
		contentW = imgW*2 + compareGap
		if work.Width > 0 {
			maxW := max(minZoomSide*2+compareGap, work.Width-24)
			if contentW > maxW {
				scale := float64(maxW-compareGap) / float64(imgW*2)
				paneW = max(1, int(math.Round(float64(imgW)*scale)))
				contentH = max(1, int(math.Round(float64(imgH)*scale)))
				contentW = paneW*2 + compareGap
			}
		}
	}

	contentX := imgRect.X
	contentY := imgRect.Y
	if compare && work.Width > 0 {
		// Keep expanded comparison inside the display work area.
		if contentX+contentW > work.X+work.Width-8 {
			contentX = max(work.X+8, work.X+work.Width-8-contentW)
		}
	}

	barW := max(contentW, toolbarMinWidth)
	if work.Width > 0 {
		barW = min(barW, max(toolbarMinWidth, work.Width-16))
	}

	// Center the toolbar under the image when wider than the image, clamped to work area.
	barX := contentX
	if barW > contentW {
		barX = contentX + (contentW-barW)/2
	} else {
		barW = min(barW, contentW)
	}
	if work.Width > 0 {
		if barX+barW > work.X+work.Width-6 {
			barX = work.X + work.Width - 6 - barW
		}
		if barX < work.X+6 {
			barX = work.X + 6
		}
	}

	toolbarAbove := false
	barY := contentY + contentH + toolbarGap
	if work.Height > 0 {
		belowFits := barY+toolbarHeight <= work.Y+work.Height-6
		aboveY := contentY - toolbarGap - toolbarHeight
		aboveFits := aboveY >= work.Y+6
		if !belowFits && aboveFits {
			toolbarAbove = true
			barY = aboveY
		}
	}

	minX := min(contentX, barX)
	minY := min(contentY, barY)
	maxX := max(contentX+contentW, barX+barW)
	maxY := max(contentY+contentH, barY+toolbarHeight)

	frame := mygo.Rectangle{
		X:      minX - shadowMargin,
		Y:      minY - shadowMargin,
		Width:  (maxX - minX) + 2*shadowMargin,
		Height: (maxY - minY) + 2*shadowMargin,
	}
	content := mygo.Rectangle{
		X:      contentX - frame.X,
		Y:      contentY - frame.Y,
		Width:  contentW,
		Height: contentH,
	}
	bar := mygo.Rectangle{
		X:      barX - frame.X,
		Y:      barY - frame.Y,
		Width:  barW,
		Height: toolbarHeight,
	}
	return panelLayout{
		frame:        frame,
		content:      content,
		bar:          bar,
		paneWidth:    paneW,
		toolbarAbove: toolbarAbove,
	}
}

func (l panelLayout) inputRegions() []mygo.Rectangle {
	// Include handle overhang around the image corners so resize handles are clickable.
	imgHit := mygo.Rectangle{
		X:      max(0, l.content.X-handleHitRadius),
		Y:      max(0, l.content.Y-handleHitRadius),
		Width:  l.content.Width + 2*handleHitRadius,
		Height: l.content.Height + 2*handleHitRadius,
	}
	return []mygo.Rectangle{imgHit, l.bar}
}

func zoomImageRect(b mygo.Rectangle, srcSize image.Point, x, y float32, factor float64) mygo.Rectangle {
	if srcSize.X <= 0 || srcSize.Y <= 0 {
		return b
	}
	current := float64(max(b.Width, b.Height))
	length := max(min(current, minZoomSide), min(maxZoomSide, current*factor))
	scale := length / float64(max(srcSize.X, srcSize.Y))
	w := max(1, int(math.Round(float64(srcSize.X)*scale)))
	h := max(1, int(math.Round(float64(srcSize.Y)*scale)))
	return anchoredImageRect(b, x, y, w, h)
}

func anchoredImageRect(b mygo.Rectangle, x, y float32, w, h int) mygo.Rectangle {
	if b.Width <= 0 || b.Height <= 0 {
		b.Width, b.Height = w, h
		return b
	}
	b.X += int(math.Round(float64(x) * (1 - float64(w)/float64(b.Width))))
	b.Y += int(math.Round(float64(y) * (1 - float64(h)/float64(b.Height))))
	b.Width, b.Height = w, h
	return b
}

type resizeCorner int

const (
	cornerNone resizeCorner = iota
	cornerNW
	cornerNE
	cornerSW
	cornerSE
)

// resizeImageRect scales start proportionally when dragging corner by (dx, dy)
// while anchoring the opposite corner.
func resizeImageRect(start mygo.Rectangle, srcSize image.Point, corner resizeCorner, dx, dy int) mygo.Rectangle {
	if corner == cornerNone || start.Width <= 0 || start.Height <= 0 {
		return start
	}
	aspect := float64(start.Width) / float64(start.Height)
	if srcSize.X > 0 && srcSize.Y > 0 {
		aspect = float64(srcSize.X) / float64(srcSize.Y)
	}

	var targetW, targetH float64
	switch corner {
	case cornerSE:
		targetW, targetH = float64(start.Width+dx), float64(start.Height+dy)
	case cornerSW:
		targetW, targetH = float64(start.Width-dx), float64(start.Height+dy)
	case cornerNE:
		targetW, targetH = float64(start.Width+dx), float64(start.Height-dy)
	case cornerNW:
		targetW, targetH = float64(start.Width-dx), float64(start.Height-dy)
	}

	// Pick the axis with the larger relative scale change.
	sx := targetW / float64(start.Width)
	sy := targetH / float64(start.Height)
	scale := sx
	if math.Abs(sy-1) > math.Abs(sx-1) {
		scale = sy
	}
	minScale := float64(min(minZoomSide, max(start.Width, start.Height))) / float64(max(start.Width, start.Height))
	maxScale := float64(maxZoomSide) / float64(max(start.Width, start.Height))
	scale = max(minScale, min(maxScale, scale))

	w := max(1, int(math.Round(float64(start.Width)*scale)))
	h := max(1, int(math.Round(float64(w)/aspect)))

	next := start
	next.Width, next.Height = w, h
	switch corner {
	case cornerSW:
		next.X = start.X + start.Width - w
	case cornerNE:
		next.Y = start.Y + start.Height - h
	case cornerNW:
		next.X = start.X + start.Width - w
		next.Y = start.Y + start.Height - h
	}
	return next
}
