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
	if pos := p.last.Load(); pos != nil && pos != p.written && p.save != nil {
		if err := p.save(*pos); err != nil {
			log.Printf("save bubble position: %v", err)
			return
		}
		p.written = pos
	}
}

// Anchor captures both positions before acquisition or OCR can delay showing the window.
type Anchor struct {
	Source mygo.Rectangle
	Cursor mygo.Point
}

func (a Anchor) target(mode, trigger string) (mygo.Point, placementKind) {
	if mode == config.BubblePositionMouse {
		return a.Cursor, besidePoint
	}
	r := a.Source
	if mode == config.BubblePositionCenter {
		// An edge of the selection can fall exactly on a neighboring screen.
		return mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2}, screenCenter
	}
	if trigger == "input" {
		return a.Cursor, inputDefault
	}
	point := mygo.Point{X: r.X, Y: r.Y + r.Height}
	if trigger == "selection" {
		point.X += r.Width
	}
	return point, besidePoint
}

func (pos savedPosition) placement(displays []mygo.Display, fallback mygo.Display, width int) bubblePlacement {
	// Windows monitor handles can change across restarts. Only trust a
	// label alone when it names exactly one currently connected display.
	display := fallback
	var named mygo.Display
	var matches int
	for _, d := range displays {
		if d.ID == pos.DisplayID && (pos.DisplayLabel == "" || d.Label == pos.DisplayLabel) {
			named, matches = d, 1
			break
		}
		if pos.DisplayLabel != "" && d.Label == pos.DisplayLabel {
			named = d
			matches++
		}
	}
	if matches == 1 {
		display = named
	}
	point := mygo.Point{X: display.WorkArea.X + pos.Offset.X, Y: display.WorkArea.Y + pos.Offset.Y}
	return newBubblePlacement(display, point, remembered, width)
}

func (m *Manager) position(b *bubble, mode, trigger string, anchor *Anchor) {
	if anchor == nil {
		cursor := mygo.Screen.CursorScreenPoint()
		anchor = &Anchor{Source: mygo.Rectangle{X: cursor.X, Y: cursor.Y}, Cursor: cursor}
	}
	point, kind := anchor.target(mode, trigger)
	display := mygo.Screen.DisplayNearestPoint(point)
	width, height := b.win.Size()
	placement := newBubblePlacement(display, point, kind, width)
	b.rememberPosition = mode == config.BubblePositionLast
	if last := m.positions.last.Load(); b.rememberPosition && last != nil {
		placement = last.placement(mygo.Screen.Displays(), display, width)
	}
	b.placement = &placement
	x, y := placement.position(width, height)
	b.setPosition(x, y)
}
