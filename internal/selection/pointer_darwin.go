//go:build darwin

package selection

import (
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"sotto/internal/macnative"
)

// Resolve the shape on the main thread. No AppKit object escapes the callback.
type cursorSample = cursorShape

// WatchSelectionPointer runs on the main thread so NSEvent monitor lifetimes
// stay on the AppKit thread. The receiver only queues input.
func WatchSelectionPointer(receive func(SelectionPointer)) (func(), error) {
	const (
		leftDown  = 1
		leftUp    = 2
		rightDown = 3
		keyDown   = 10
		scroll    = 22
		otherDown = 25
		mask      = 1<<leftDown | 1<<leftUp | 1<<rightDown | 1<<keyDown | 1<<scroll | 1<<otherDown
	)
	readCursor := newMacCursorReader(macnative.Class("NSCursor"))
	observe := func(event objc.ID) {
		kind := event.Send(macnative.Sel("type"))
		if kind == keyDown {
			// Our own simulated copy is part of the read, not new input.
			// A published marker also means CoreGraphics is already bound.
			if copyMarker.Load() != 0 && macCopyEventMarker(event)&macCopyMarkerMask == macCopyMarkerBase {
				return
			}
			receive(SelectionPointer{})
			return
		}
		// Scroll, auxiliary buttons and control-clicks only cancel pending reads.
		switch kind {
		case rightDown:
			receive(SelectionPointer{Kind: SelectionPointerContext, At: time.Now(), Point: mygo.Screen.CursorScreenPoint()})
			return
		case leftDown, leftUp:
			if event.Send(macnative.Sel("modifierFlags"))&macControlModifier != 0 {
				receive(SelectionPointer{})
				return
			}
		default:
			receive(SelectionPointer{})
			return
		}
		pointer := SelectionPointer{Kind: SelectionPointerDown, At: time.Now(), Point: mygo.Screen.CursorScreenPoint(), cursor: readCursor()}
		pointer.Shift = event.Send(macnative.Sel("modifierFlags"))&(1<<17) != 0
		pointer.ClickInterval = time.Duration(objc.Send[float64](macnative.Class("NSEvent"), macnative.Sel("doubleClickInterval")) * float64(time.Second))
		if kind == leftUp {
			pointer.Kind = SelectionPointerUp
		}
		receive(pointer)
	}
	global, err := macnative.Monitor(mask, false, observe)
	if err != nil {
		return nil, err
	}
	local, err := macnative.Monitor(mask, true, observe)
	if err != nil {
		global()
		return nil, err
	}
	activation, err := macnative.WatchForegroundChanges(func() { receive(SelectionPointer{Kind: SelectionPointerSourceChanged}) })
	if err != nil {
		local()
		global()
		return nil, err
	}
	return func() { activation(); local(); global() }, nil
}

func SelectionPointerScreenPoint(point mygo.Point) mygo.Point { return point }
