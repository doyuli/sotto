package bubble

import (
	"math"

	"github.com/egoist/mygo"
)

const (
	bubbleWidth     = 480
	bubbleMargin    = 12
	bubbleGap       = 16
	bubbleMinHeight = 96
	bubbleMaxHeight = 760
)

func bubbleOpeningHeight(trigger, text string, status TaskStatus) int {
	if text != "" {
		return 240
	}
	// Empty OCR and selection panels can still need room for status and recovery.
	if trigger == "input" && status.Phase == "" && status.Message == "" {
		return 112
	}
	return 200
}

type placementKind uint8

const (
	besidePoint placementKind = iota
	inputDefault
	screenCenter
	remembered
)

// The opening placement also constrains the reading viewport after the first result.
type bubblePlacement struct {
	displayID   int64
	work        mygo.Rectangle
	point       mygo.Point
	kind        placementKind
	above, left bool
}

func newBubblePlacement(display mygo.Display, point mygo.Point, kind placementKind, width int) bubblePlacement {
	work := display.WorkArea
	p := bubblePlacement{displayID: display.ID, work: work, point: point, kind: kind}
	if kind == besidePoint {
		below := work.Y + work.Height - bubbleMargin - point.Y - bubbleGap
		above := point.Y - bubbleGap - work.Y - bubbleMargin
		p.above = below < min(480, bubbleHeightLimit(work)) && above > below
		p.left = point.X+bubbleGap+width > work.X+work.Width-bubbleMargin
	}
	return p
}

// Keep the anchor's display through content growth, even if the temporarily
// taller window crosses another display. Removed displays fall back to the
// window's nearest live display; changed work areas invalidate the old sides.
func (p *bubblePlacement) refresh(displays []mygo.Display, fallback mygo.Display, width int) {
	display := fallback
	for _, candidate := range displays {
		if candidate.ID == p.displayID {
			display = candidate
			break
		}
	}
	if display.ID == p.displayID && display.WorkArea == p.work {
		return
	}
	work := display.WorkArea
	point := mygo.Point{
		X: min(max(p.point.X, work.X), work.X+max(work.Width-1, 0)),
		Y: min(max(p.point.Y, work.Y), work.Y+max(work.Height-1, 0)),
	}
	if p.kind == remembered {
		point.X = work.X + (p.point.X - p.work.X)
		point.Y = work.Y + (p.point.Y - p.work.Y)
	}
	*p = newBubblePlacement(display, point, p.kind, width)
}

func bubbleHeightLimit(work mygo.Rectangle) int {
	return max(1, min(bubbleMaxHeight, work.Height-2*bubbleMargin))
}

func (p bubblePlacement) position(width, height int) (int, int) {
	x, y := p.point.X, p.point.Y
	switch p.kind {
	case besidePoint:
		x += bubbleGap
		y += bubbleGap
		if p.left {
			x = p.point.X - bubbleGap - width
		}
		if p.above {
			y = p.point.Y - bubbleGap - height
		}
	case inputDefault:
		x = p.work.X + (p.work.Width-width)/2
		y = p.work.Y + p.work.Height/4
	case screenCenter:
		x = p.work.X + (p.work.Width-width)/2
		y = p.work.Y + (p.work.Height-height)/2
	}
	return clampBubblePosition(p.work, x, y, width, height)
}

func clampBubblePosition(work mygo.Rectangle, x, y, width, height int) (int, int) {
	marginX := min(bubbleMargin, max((work.Width-width)/2, 0))
	marginY := min(bubbleMargin, max((work.Height-height)/2, 0))
	return min(max(x, work.X+marginX), work.X+max(work.Width-width-marginX, 0)),
		min(max(y, work.Y+marginY), work.Y+max(work.Height-height-marginY, 0))
}

func rectCenter(r mygo.Rectangle) mygo.Point {
	return mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2}
}

// Use the same display snapshot for placement and move detection. Bounds
// exclude their right and bottom edges, even where two displays touch.
func displayAt(displays []mygo.Display, point mygo.Point) mygo.Display {
	var nearest mygo.Display
	best := math.MaxInt
	for _, d := range displays {
		b := d.Bounds
		dx := max(b.X-point.X, 0, point.X-(b.X+b.Width-1))
		dy := max(b.Y-point.Y, 0, point.Y-(b.Y+b.Height-1))
		if dx == 0 && dy == 0 {
			return d
		}
		if dist := dx*dx + dy*dy; dist < best {
			nearest, best = d, dist
		}
	}
	return nearest
}

// bubblePosition tracks actual geometry, not event counts: a native move
// notification may arrive after SetPosition returned or after another move.
type bubblePosition struct {
	point    mygo.Point
	displays []mygo.Display
	known    bool
}

func (p *bubblePosition) remember(bounds mygo.Rectangle, displays []mygo.Display) {
	p.point = mygo.Point{X: bounds.X, Y: bounds.Y}
	p.displays = append(p.displays[:0], displays...)
	p.known = true
}

func sameBubbleDisplays(before, after []mygo.Display) bool {
	if len(before) != len(after) {
		return false
	}
	for _, old := range before {
		found := false
		for _, current := range after {
			if old == current {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// A changed display configuration can relocate a window without user input.
// Crossing between unchanged displays, however, is still a manual move.
func (p *bubblePosition) moved(bounds mygo.Rectangle, displays []mygo.Display) bool {
	moved := p.known && p.point != (mygo.Point{X: bounds.X, Y: bounds.Y}) && sameBubbleDisplays(p.displays, displays)
	p.remember(bounds, displays)
	return moved
}

// Native callbacks can run inside these calls; delayed callbacks instead see
// the actual resulting position recorded before the main thread yields.
func (b *bubble) changeGeometry(displays []mygo.Display, change func()) {
	adjusting := b.adjustingLayout
	b.adjustingLayout = true
	defer func() { b.adjustingLayout = adjusting }()
	change()
	b.positionState.remember(b.win.Bounds(), displays)
}

// reflow runs on the main thread. A zero contentHeight keeps the current size.
// Move notifications only update placement and the work area.
func (m *Manager) reflow(b *bubble, fitFrame bool, contentHeight int) {
	if b.adjustingLayout {
		return
	}
	b.adjustingLayout = true
	defer func() { b.adjustingLayout = false }()
	bounds := b.win.Bounds()
	displays := mygo.Screen.Displays()
	display := displayAt(displays, rectCenter(bounds))
	work := display.WorkArea
	m.mu.Lock()
	pinned := b.pinned
	active := m.transient == b && b.presentationShown && !b.closeClaimed && !pinned
	m.mu.Unlock()
	if b.positionState.moved(bounds, displays) {
		b.placement = nil
		if b.rememberPosition && active && b.win.IsVisible() {
			m.positions.record(display, bounds)
		}
	}
	if !pinned && b.placement != nil {
		b.placement.refresh(displays, display, bounds.Width)
		work = b.placement.work
	}
	limit := float64(bubbleHeightLimit(work))
	m.mu.Lock()
	changed := b.maxHeight != limit
	b.maxHeight = limit
	view := b.view
	m.mu.Unlock()
	if changed && view != nil {
		view.setMaxHeight(limit)
	}
	if !fitFrame {
		return
	}
	next := bounds
	if contentHeight > 0 {
		next.Height += min(contentHeight, max(bubbleMinHeight, int(limit))) - b.win.ContentBounds().Height
	}
	placement := b.placement
	if pinned {
		placement = nil
	}
	next = fitBubbleFrame(next, work, placement, b.keepTop)
	if next != bounds {
		// AppKit displays each frame change. Commit size and origin together
		// when the initial layout or a display change needs both.
		b.changeGeometry(displays, func() { b.win.SetBounds(next) })
	}
}

func fitBubbleFrame(bounds, work mygo.Rectangle, placement *bubblePlacement, keepTop bool) mygo.Rectangle {
	if keepTop {
		// A changed work area can move the panel back onscreen. Otherwise
		// overflow belongs in the body scroll region, below the fixed header.
		minHeight := min(bubbleMinHeight, bubbleHeightLimit(work))
		bounds.X, bounds.Y = clampBubblePosition(work, bounds.X, bounds.Y, bounds.Width, minHeight)
		room := work.Y + work.Height - bubbleMargin - bounds.Y
		bounds.Height = min(bounds.Height, max(minHeight, room))
	} else if placement != nil {
		bounds.X, bounds.Y = placement.position(bounds.Width, bounds.Height)
	} else {
		bounds.X, bounds.Y = clampBubblePosition(work, bounds.X, bounds.Y, bounds.Width, bounds.Height)
	}
	return bounds
}

// A hidden window must also be reconciled before its next presentation; a
// visible bubble cannot rely on another translation causing a native resize.
func (m *Manager) RefreshDisplays() {
	mygo.RunOnMain(func() {
		m.mu.Lock()
		bubbles := make([]*bubble, 0, len(m.byID))
		for _, b := range m.byID {
			bubbles = append(bubbles, b)
		}
		m.mu.Unlock()
		for _, b := range bubbles {
			m.reflow(b, true, 0)
		}
	})
}

func bubbleLayoutHeight(height, limit float64) int {
	// Clamp before conversion and round fractional native view sizes as mygo does.
	h := int(math.Ceil(min(min(height, limit), bubbleMaxHeight) - 1.0/128))
	return max(bubbleMinHeight, h)
}
