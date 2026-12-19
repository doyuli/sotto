//go:build windows

package selection

import (
	"runtime"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestDispatchSelectionPointer(t *testing.T) {
	// Remote-control clicks may be injected. Only a finger's signature
	// turns a right click into a hold, even when the low bits vary.
	const injected = 0x00000001
	previous, _ := watch.outside.Load().([]*windowLeaveWatch)
	t.Cleanup(func() { watch.outside.Store(previous) })
	var events []SelectionPointer
	watch.outside.Store([]*windowLeaveWatch{{pointer: func(event SelectionPointer) {
		events = append(events, event)
	}}})
	for _, tc := range []struct {
		name                string
		down, up, extra     uintptr
		touch, hold, cancel bool
	}{
		{"remote drag", wmLButtonDown, wmLButtonUp, 0, false, false, false},
		{"finger drag", wmLButtonDown, wmLButtonUp, 0xff515780, true, false, false},
		{"finger hold", wmRButtonDown, wmRButtonUp, 0xff515783, true, true, false},
		{"right click", wmRButtonDown, wmRButtonUp, 0, false, false, true},
		{"missing signature", wmRButtonDown, wmRButtonUp, 0x80, false, false, true},
		{"pen right click", wmRButtonDown, wmRButtonUp, 0xff515701, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events = nil
			mouse := msllHookStruct{X: 100, Y: 200, Flags: injected, ExtraInfo: tc.extra}
			dispatchSelectionPointer(tc.down, &mouse)
			mouse.X = 140
			dispatchSelectionPointer(tc.up, &mouse)
			if tc.cancel {
				if len(events) != 1 || events[0].Kind != SelectionPointerCancel {
					t.Fatalf("expected a single cancellation, got %+v", events)
				}
				return
			}
			if len(events) != 2 || events[0].Kind != SelectionPointerDown || events[1].Kind != SelectionPointerUp {
				t.Fatalf("expected a press and release, got %+v", events)
			}
			for i, event := range events {
				point := mygo.Point{X: 100 + 40*i, Y: 200}
				if event.Point != point || event.Touch != tc.touch || event.Hold != tc.hold {
					t.Errorf("unexpected pointer event %+v", event)
				}
			}
		})
	}
}

func TestMouseSuppressesTouchNotification(t *testing.T) {
	// Switching to the mouse can race a delayed Chromium selection event.
	previous, _ := watch.outside.Load().([]*windowLeaveWatch)
	t.Cleanup(func() { watch.outside.Store(previous) })
	touch := &touchWatch{}
	var inputs []SelectionPointer
	watch.outside.Store([]*windowLeaveWatch{{touch: touch, pointer: func(event SelectionPointer) {
		inputs = append(inputs, event)
	}}})
	dispatchSelectionPointer(wmLButtonDown, &msllHookStruct{Time: 1000})
	dispatchSelectionPointer(wmLButtonUp, &msllHookStruct{Time: 1100})
	if len(inputs) != 2 || inputs[0].Touch || inputs[1].Touch || recentTouchInput(1150, 1100, touch.lastOtherInput.Load()) {
		t.Fatal("mouse selection was also accepted as a touch notification")
	}
	dispatchSelectionPointer(wmLButtonDown, &msllHookStruct{Time: 1500, ExtraInfo: 0xff515780})
	if !recentTouchInput(1550, 1500, touch.lastOtherInput.Load()) {
		t.Fatal("previous mouse selection suppressed the next finger contact")
	}
}

func newHookTestWindow(t *testing.T) func(parent, style uintptr) uintptr {
	t.Helper()
	// HWND ownership and destruction belong to the creating OS thread. Hidden
	// system-class windows exercise the real owner chain without taking focus.
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	create := modUser32.NewProc("CreateWindowExW")
	destroy := modUser32.NewProc("DestroyWindow")
	var handles []uintptr
	t.Cleanup(func() {
		for i := len(handles) - 1; i >= 0; i-- {
			destroy.Call(handles[i])
		}
	})
	class, err := windows.UTF16FromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	return func(parent, style uintptr) uintptr {
		t.Helper()
		hwnd, _, err := create.Call(0, uintptr(unsafe.Pointer(&class[0])), 0, style, 0, 0, 10, 10, parent, 0, 0, 0)
		if hwnd == 0 {
			t.Fatalf("create test window: %v", err)
		}
		handles = append(handles, hwnd)
		return hwnd
	}
}

func TestWindowContainsNativePopup(t *testing.T) {
	window := newHookTestWindow(t)
	const wsPopup, wsChild = 0x80000000, 0x40000000
	host := window(0, wsPopup)
	bubble := window(host, wsPopup)
	child := window(bubble, wsChild)
	popup := window(bubble, wsPopup)
	popupChild := window(popup, wsChild)
	sibling := window(host, wsPopup)
	other := window(0, wsPopup)
	for _, tt := range []struct {
		name string
		hit  uintptr
		want bool
	}{
		{"bubble", bubble, true},
		{"child surface", child, true},
		{"owned popup", popup, true},
		{"owned popup child", popupChild, true},
		{"shared owner sibling", sibling, false},
		{"other window", other, false},
		{"no window", 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := windowContains(bubble, tt.hit); got != tt.want {
				t.Errorf("windowContains = %t, want %t", got, tt.want)
			}
		})
	}
	if windowContains(0, popup) {
		t.Error("null bubble contains a popup")
	}
}

func TestForegroundHookFiltersWindows(t *testing.T) {
	// A foreground event can reach the app after the left button is released.
	// It still needs the press captured by the mouse hook.
	previousPress := lastPrimaryMousePress.Swap(nil)
	t.Cleanup(func() { lastPrimaryMousePress.Store(previousPress) })
	first := PrimaryPress{At: time.Unix(0, 0)}
	second := PrimaryPress{At: first.At.Add(time.Millisecond)}
	first.Point.X, second.Point.X = 40, 120
	window := newHookTestWindow(t)
	const wsPopup, wsChild = 0x80000000, 0x40000000
	host := window(0, wsPopup)
	bubble := window(host, wsPopup)
	child := window(bubble, wsChild)
	popup := window(bubble, wsPopup)
	popupChild := window(popup, wsChild)
	sibling := window(host, wsPopup)
	other := window(0, wsPopup)
	for _, tt := range []struct {
		name  string
		event uintptr
		hwnd  uintptr
		want  [2]int
	}{
		{"bubble", eventSystemForeground, bubble, [2]int{0, 1}},
		{"child surface", eventSystemForeground, child, [2]int{0, 1}},
		{"owned popup", eventSystemForeground, popup, [2]int{0, 1}},
		{"owned popup child", eventSystemForeground, popupChild, [2]int{0, 1}},
		{"shared owner sibling", eventSystemForeground, sibling, [2]int{1, 1}},
		{"other window", eventSystemForeground, other, [2]int{1, 0}},
		{"no window", eventSystemForeground, 0, [2]int{}},
		{"other event", eventSystemForeground + 1, other, [2]int{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				previous, _ := watch.outside.Load().([]*windowLeaveWatch)
				defer watch.outside.Store(previous)
				var got [2]int
				var primary [2]PrimaryPress
				finish := make(chan struct{})
				watch.outside.Store([]*windowLeaveWatch{
					{hwnd: bubble, changed: func(press PrimaryPress) {
						<-finish
						got[0]++
						primary[0] = press
					}},
					{hwnd: other, changed: func(press PrimaryPress) {
						<-finish
						got[1]++
						primary[1] = press
					}},
				})
				lastPrimaryMousePress.Store(&first)
				foregroundHookProc(0, tt.event, tt.hwnd, 0, 0, 0, 0)
				// A new press must not replace the one attached to queued work.
				lastPrimaryMousePress.Store(&second)
				close(finish)
				// Wait for dispatched goroutines without sleeps, including when
				// no callback should have been scheduled for an owned window.
				synctest.Wait()
				if got != tt.want {
					t.Errorf("foreground notifications = %v, want %v", got, tt.want)
				}
				for i, count := range got {
					if count != 0 && primary[i] != first {
						t.Errorf("notification %d press = %+v, want %+v", i, primary[i], first)
					}
				}
			})
		})
	}
}

func TestWatchWindowLeaveForegroundNotifications(t *testing.T) {
	window := newHookTestWindow(t)
	const wsPopup = 0x80000000
	bubble := window(0, wsPopup)
	other := window(0, wsPopup)
	notify := modUser32.NewProc("NotifyWinEvent")
	changes := make(chan struct{}, 1)
	stop, err := WatchWindowLeave(bubble, func(PrimaryPress) {
		select {
		case changes <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)

	// Hidden windows never activate, so these notifications cannot rely on a
	// WM_ACTIVATE/blur on the bubble. Exercise the real event-hook message pump.
	notify.Call(eventSystemForeground, other, 0, 0)
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("foreground change was not delivered without a bubble blur")
	}

	// Removing one bubble must not stop another bubble's foreground hook.
	second := make(chan struct{}, 1)
	stopSecond, err := WatchWindowLeave(other, func(PrimaryPress) {
		select {
		case second <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopSecond)
	stop()
	notify.Call(eventSystemForeground, bubble, 0, 0)
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("unregistering one bubble stopped another bubble's watcher")
	}
	stopSecond()
	watch.mu.Lock()
	stopped := watch.handle == 0 && watch.thread == 0
	watch.mu.Unlock()
	if !stopped {
		t.Fatal("last watcher did not stop the hook thread")
	}
}

func TestPassiveCopyWithSystemCursors(t *testing.T) {
	// A crosshair drag in a capture tool must not inject a copy shortcut.
	cursor := func(id uintptr) uintptr {
		t.Helper()
		h, _, err := procLoadCursor.Call(0, id)
		if h == 0 {
			t.Fatalf("load cursor %d: %v", id, err)
		}
		return h
	}
	cross, _ := windowsCursors(cursor(32515), 0)
	beam, hand := windowsCursors(cursor(32513), cursor(32649))
	if normalSelection.copyReason(surfaceUnknown, cross, cross) == "" {
		t.Fatal("allowed copy on a crosshair drag")
	}
	if normalSelection.copyReason(surfaceUnknown, beam, hand) != "" || normalSelection.copyReason(surfaceText, hand, hand) != "" {
		t.Fatal("blocked text across a link")
	}
}

func TestTouchHandlerSurvivesUnsubscribe(t *testing.T) {
	// UIA can hold its own reference and deliver a callback after removal.
	// Call through the COM vtable to exercise the native callback ABI.
	handler, err := newTouchHandler(0)
	if err != nil {
		t.Fatal(err)
	}
	var retained unsafe.Pointer
	if err := comCall(unsafe.Pointer(handler), 0, uintptr(unsafe.Pointer(iidAutomationEventHandler)), uintptr(unsafe.Pointer(&retained))); err != nil || retained == nil {
		touchRelease(handler)
		t.Fatalf("query event handler: %v", err)
	}
	if touchRelease(handler) != 1 {
		t.Fatal("unsubscribing released the outstanding UIA reference")
	}
	defer comCall(retained, vtblRelease)
	if err := comCall(retained, 3, 0, uiaTextSelectionChanged); err != nil {
		t.Fatalf("late notification failed: %v", err)
	}
}
