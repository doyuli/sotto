package bubble

import (
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"

	"sotto/internal/config"
)

// Keep monitor geometry local to this machine, outside portable settings backups.
const positionKey = "bubble.lastPosition"

type savedPosition struct {
	DisplayID    int64
	DisplayLabel string
	Offset       mygo.Point
}

type positionMemory struct {
	last    atomic.Pointer[savedPosition]
	timer   *time.Timer // main thread
	writeMu sync.Mutex
	written *savedPosition
	save    func(savedPosition) error
}

// EnablePositionMemory loads device-local coordinates once during startup.
func (m *Manager) EnablePositionMemory() {
	p := &m.positions
	var last savedPosition
	if preferences.Get(positionKey, &last) {
		p.last.Store(&last)
		p.written = &last
	}
	p.save = func(pos savedPosition) error { return preferences.Set(positionKey, pos) }
	mygo.App.OnQuit(p.flush)
}

func (p *positionMemory) record(display mygo.Display, bounds mygo.Rectangle) {
	p.last.Store(&savedPosition{
		DisplayID:    display.ID,
		DisplayLabel: display.Label,
		Offset:       mygo.Point{X: bounds.X - display.WorkArea.X, Y: bounds.Y - display.WorkArea.Y},
	})
	if p.save == nil {
		return
	}
	// A native drag delivers many moves. Reopening can use the new position
	// immediately, without waiting for the final disk write.
	const delay = 300 * time.Millisecond
	if p.timer == nil {
		p.timer = time.AfterFunc(delay, p.flush)
	} else {
		p.timer.Reset(delay)
	}
}

// Serialize a pending timer with quit, always committing the latest drag.
func (p *positionMemory) flush() {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	pos := p.last.Load()
	if pos == nil || p.save == nil || (p.written != nil && *pos == *p.written) {
		return
	}
	if err := p.save(*pos); err != nil {
		log.Printf("save bubble position: %v", err)
		return
	}
	p.written = pos
}

// Anchor captures both positions before acquisition or OCR can delay showing the window.
type Anchor struct {
	Source mygo.Rectangle
	Cursor mygo.Point
}

// Choose the screen from inside the source. The corner used to place
// the bubble can belong to the next display when a selection ends at an edge.
func (a Anchor) placement(mode, trigger string, displays []mygo.Display, last *savedPosition, width int) bubblePlacement {
	if mode == config.BubblePositionMouse {
		return newBubblePlacement(displayAt(displays, a.Cursor), a.Cursor, besidePoint, width)
	}
	r := a.Source
	origin := rectCenter(r)
	if trigger == "input" {
		origin = a.Cursor
	}
	display := displayAt(displays, origin)
	switch mode {
	case config.BubblePositionCenter:
		return newBubblePlacement(display, origin, screenCenter, width)
	case config.BubblePositionLast:
		if last != nil {
			return last.placement(displays, display, width)
		}
	}
	if trigger == "input" {
		return newBubblePlacement(display, origin, inputDefault, width)
	}
	point := mygo.Point{X: r.X, Y: r.Y + r.Height}
	if trigger == "selection" {
		point.X += r.Width
	}
	return newBubblePlacement(display, point, besidePoint, width)
}

func (pos savedPosition) display(displays []mygo.Display, fallback mygo.Display) mygo.Display {
	// Windows monitor handles can change across restarts. Only trust a
	// label alone when it names exactly one currently connected display.
	var named mygo.Display
	matches := 0
	for _, d := range displays {
		if d.ID == pos.DisplayID && (pos.DisplayLabel == "" || d.Label == pos.DisplayLabel) {
			return d
		}
		if pos.DisplayLabel != "" && d.Label == pos.DisplayLabel {
			named = d
			matches++
		}
	}
	if matches == 1 {
		return named
	}
	return fallback
}

func (pos savedPosition) placement(displays []mygo.Display, fallback mygo.Display, width int) bubblePlacement {
	display := pos.display(displays, fallback)
	point := mygo.Point{X: display.WorkArea.X + pos.Offset.X, Y: display.WorkArea.Y + pos.Offset.Y}
	return newBubblePlacement(display, point, remembered, width)
}

func (m *Manager) placeOpening(b *bubble, mode, trigger string, anchor *Anchor, openingHeight int) {
	if anchor == nil {
		cursor := mygo.Screen.CursorScreenPoint()
		anchor = &Anchor{Source: mygo.Rectangle{X: cursor.X, Y: cursor.Y}, Cursor: cursor}
	}
	displays := mygo.Screen.Displays()
	b.rememberPosition = mode == config.BubblePositionLast
	// Treat both native changes as one programmatic move. Only the final
	// geometry should become the baseline for detecting a drag.
	b.changeGeometry(displays, func() {
		b.win.SetContentSize(bubbleWidth, openingHeight)
		width, height := b.win.Size()
		placement := anchor.placement(mode, trigger, displays, m.positions.last.Load(), width)
		b.placement = &placement
		b.win.SetPosition(placement.position(width, height))
	})
}
