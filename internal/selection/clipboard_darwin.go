//go:build darwin

package selection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"sotto/internal/macnative"
)

var (
	keyState    func(int32, uint16) bool
	buttonState func(int32, uint32) bool
	createKey   func(uintptr, uint16, bool) uintptr
	setFlags    func(uintptr, uint64)
	setField    func(uintptr, uint32, int64)
	getField    func(uintptr, uint32) int64
	postToPID   func(int32, uintptr)
	copyMarker  atomic.Uint64
	secureInput func() bool
)

var loadClipboardEvents = sync.OnceValue(func() error {
	// Keyboard events are owned Core Foundation objects even when no AX read ran.
	if err := loadCoreFoundation(); err != nil {
		return err
	}
	if err := macnative.Bind("Carbon", macnative.Symbol{Target: &secureInput, Name: "IsSecureEventInputEnabled"}); err != nil {
		return err
	}
	return macnative.Bind("CoreGraphics",
		macnative.Symbol{Target: &keyState, Name: "CGEventSourceKeyState"}, macnative.Symbol{Target: &buttonState, Name: "CGEventSourceButtonState"},
		macnative.Symbol{Target: &createKey, Name: "CGEventCreateKeyboardEvent"}, macnative.Symbol{Target: &setFlags, Name: "CGEventSetFlags"},
		macnative.Symbol{Target: &setField, Name: "CGEventSetIntegerValueField"}, macnative.Symbol{Target: &getField, Name: "CGEventGetIntegerValueField"},
		macnative.Symbol{Target: &postToPID, Name: "CGEventPostToPid"})
})

func pasteboard() objc.ID {
	return macnative.Class("NSPasteboard").Send(macnative.Sel("generalPasteboard"))
}

// Share MyGo's clipboard thread so its provider callbacks and result-copy
// operations cannot concurrently mutate the same AppKit pasteboard proxy.
func pasteboardOnMain(fn func()) {
	mygo.RunOnMain(func() { macnative.Pool(fn) })
}

func pasteboardChange() (n int64) {
	pasteboardOnMain(func() { n = objc.Send[int64](pasteboard(), macnative.Sel("changeCount")) })
	return
}

// Build detached, writable items before sending copy. The returned array owns
// each representation across AppKit turns and must be released on the main thread.
func snapshotMacPasteboard(ctx context.Context, getBoard func() objc.ID, onMain func(func())) (_ objc.ID, err error) {
	var backup objc.ID
	var board, array objc.ID
	var items []objc.ID
	var types [][]string
	var change int64
	err = ErrSourceChanged // RunOnMain may drop work during shutdown.
	onMain(func() {
		if err = ctx.Err(); err != nil {
			return
		}
		board = getBoard().Send(macnative.Sel("retain"))
		if board == 0 {
			err = ErrClipboardUnsafe
			return
		}
		change = objc.Send[int64](board, macnative.Sel("changeCount"))
		array = board.Send(macnative.Sel("pasteboardItems")).Send(macnative.Sel("retain"))
		if objc.Send[uint64](array, macnative.Sel("count")) > 1024 {
			err = ErrClipboardUnsafe
			return
		}
		items = macnative.Items(array)
		if len(items) == 0 && objc.Send[uint64](board.Send(macnative.Sel("types")), macnative.Sel("count")) != 0 {
			err = ErrClipboardUnsafe
			return
		}
		backup = macnative.Array().Send(macnative.Sel("retain"))
		if backup == 0 {
			err = ErrClipboardUnsafe
			return
		}
		types = make([][]string, len(items))
		for i, item := range items {
			dst := macnative.Class("NSPasteboardItem").Send(macnative.Sel("new"))
			if dst == 0 {
				err = ErrClipboardUnsafe
				return
			}
			backup.Send(macnative.Sel("addObject:"), dst)
			dst.Send(macnative.Sel("release"))
			names := item.Send(macnative.Sel("types"))
			if objc.Send[uint64](names, macnative.Sel("count")) > 256 {
				err = ErrClipboardUnsafe
				return
			}
			for _, name := range macnative.Items(names) {
				types[i] = append(types[i], macnative.GoString(name))
			}
		}
	})
	defer onMain(func() {
		if err != nil {
			backup.Send(macnative.Sel("release"))
		}
		array.Send(macnative.Sel("release"))
		board.Send(macnative.Sel("release"))
	})
	if err != nil {
		return 0, err
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if objc.Send[int64](board, macnative.Sel("changeCount")) != change {
			return ErrSourceChanged
		}
		return nil
	}
	err = copyPasteboardFormats(types, func(i int, name string, budget int) (int, error) {
		var size int
		readErr := ErrSourceChanged
		onMain(func() {
			if readErr = check(); readErr != nil {
				return
			}
			typ := macnative.String(name)
			value := items[i].Send(macnative.Sel("dataForType:"), typ)
			length := objc.Send[uint64](value, macnative.Sel("length"))
			if value == 0 || length > uint64(budget) {
				readErr = ErrClipboardUnsafe
				return
			}
			// NSData copy freezes mutable data without a Go byte-buffer round trip.
			data := value.Send(macnative.Sel("copy"))
			defer data.Send(macnative.Sel("release"))
			dst := backup.Send(macnative.Sel("objectAtIndex:"), uint64(i))
			if data == 0 || !objc.Send[bool](dst, macnative.Sel("setData:forType:"), data, typ) {
				readErr = ErrClipboardUnsafe
				return
			}
			size = int(length)
			readErr = check()
		})
		return size, readErr
	})
	if err != nil {
		return 0, err
	}
	err = ErrSourceChanged
	onMain(func() { err = check() })
	if err != nil {
		return 0, err
	}
	return backup, nil
}

// macOS has no pasteboard lock, so recheck the version after clearing.
func restorePasteboard(board, backup objc.ID, expected int64, guard func() bool) error {
	return restorePasteboardContents(expected, pasteboardRestoreOps{
		allowed: guard,
		change:  func() int64 { return objc.Send[int64](board, macnative.Sel("changeCount")) },
		clear:   func() int64 { return objc.Send[int64](board, macnative.Sel("clearContents")) },
		write: func() error {
			if objc.Send[uint64](backup, macnative.Sel("count")) != 0 && !objc.Send[bool](board, macnative.Sel("writeObjects:"), backup) {
				return fmt.Errorf("restore pasteboard items")
			}
			return nil
		},
	})
}

func copyControlsHeld(mainKey int) bool {
	// A latched, unrelated key must not prevent copying. Only the shortcut's
	// main key can leave a pending shortcut release after its modifiers lift.
	const hidState = 1
	if mainKey >= 0 && keyState(hidState, uint16(mainKey)) {
		return true
	}
	// Left/right Command, Shift, Option, Control, and Fn. Skip latched Caps Lock.
	for _, key := range [...]uint16{54, 55, 56, 58, 59, 60, 61, 62, 63} {
		if keyState(hidState, key) {
			return true
		}
	}
	for b := uint32(0); b < 5; b++ {
		if buttonState(hidState, b) {
			return true
		}
	}
	return false
}

const (
	macCopyKey         = 8 // ANSI C
	macPasteKey        = 9 // ANSI V
	macCopyMarkerBase  = uint64(0x5354544f00000000)
	macCopyMarkerMask  = uint64(0xffffffff00000000)
	macCGEventUserData = 42
)

func macCopyEventMarker(event objc.ID) uint64 {
	if cg := event.Send(macnative.Sel("CGEvent")); cg != 0 {
		return uint64(getField(uintptr(cg), macCGEventUserData))
	}
	return 0
}

// Monitor key, modifier, and mouse button events. Scrolling can continue during capture.
const macCopyInputMask uint64 = 1<<1 | 1<<2 | 1<<3 | 1<<4 | 1<<10 | 1<<11 | 1<<12 | 1<<25 | 1<<26

func watchMacCopyInput() (*copyInputState, func(), error) {
	state := &copyInputState{marker: uintptr(macCopyMarkerBase | copyMarker.Add(1))}
	var stops []func()
	var err error
	mygo.RunOnMain(func() {
		for _, local := range []bool{false, true} {
			stop, e := macnative.Monitor(macCopyInputMask, local, func(event objc.ID) {
				if uintptr(macCopyEventMarker(event)) != state.marker {
					state.invalidate(copyInputKey)
				}
			})
			if e != nil {
				err = e
				break
			}
			stops = append(stops, stop)
		}
	})
	stop := sync.OnceFunc(func() {
		mygo.RunOnMain(func() {
			for _, fn := range stops {
				fn()
			}
		})
	})
	if err != nil {
		stop()
		return nil, nil, err
	}
	return state, stop, nil
}

func copyMacSelection(ctx context.Context, source macSource, mainKey int, protectClipboard bool) (sel Selection, err error) {
	stage := "check_source"
	defer func() { logCopyResult(ctx, stage, err) }()
	if err := loadAX(); err != nil {
		return Selection{}, err
	}
	if err := loadClipboardEvents(); err != nil {
		return Selection{}, err
	}
	if err := source.check(ctx); err != nil {
		return Selection{}, err
	}
	if secureInput() {
		return Selection{}, ErrProtectedSelection
	}
	stage = "wait_slot"
	select {
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	case <-clipboardMu:
	}
	defer func() { clipboardMu <- struct{}{} }()
	stage = "wait_input_release"
	if err := waitCopyRelease(ctx, func() bool { return copyControlsHeld(mainKey) }); err != nil {
		return Selection{}, err
	}
	stage = "watch_input"
	watch, stop, err := watchMacCopyInput()
	if err != nil {
		return Selection{}, fmt.Errorf("%w: %w", ErrClipboardUnsafe, err)
	}
	defer stop()
	stage = "snapshot"
	before := pasteboardChange()
	saved, err := snapshotMacPasteboard(ctx, pasteboard, pasteboardOnMain)
	if saved != 0 {
		defer pasteboardOnMain(func() { saved.Send(macnative.Sel("release")) })
	}

	if err := source.check(ctx); err != nil {
		return Selection{}, err
	}
	if pasteboardChange() != before || copyControlsHeld(mainKey) || !watch.unchanged() || secureInput() {
		return Selection{}, ErrSourceChanged
	}
	if err := checkClipboardBackup(ctx, protectClipboard, stage, err); err != nil {
		return Selection{}, err
	}
	text, copied, err := readMacCopy(ctx, source, watch, before, &stage)
	if err != nil {
		return Selection{}, err
	}
	if saved == 0 {
		stage = "read_without_restore"
		return finishClipboardCopy(ctx, text, errRestoreSkipped)
	}
	stage = "restore"
	err = ErrSourceChanged // Main-thread dispatch may stop during shutdown.
	pasteboardOnMain(func() {
		err = restorePasteboard(pasteboard(), saved, copied, func() bool {
			return watch.unchanged() && source.check(ctx) == nil && !secureInput()
		})
	})
	if err != nil && (!watch.unchanged() || secureInput()) {
		err = ErrSourceChanged
	}
	if sourceErr := source.check(ctx); sourceErr != nil {
		return Selection{}, sourceErr
	}
	return finishClipboardCopy(ctx, text, err)
}

func postMacCommandKeys(pid int32, key uint16, marker uintptr) error {
	// Prepare both events before posting either one. A partial pair
	// would leave the source application waiting for a key release.
	var events [2]uintptr
	for i := range events {
		event := createKey(0, key, i == 0)
		if event == 0 {
			return errors.New("create clipboard key event")
		}
		defer cfRelease(event)
		setFlags(event, 1<<20) // Command
		setField(event, macCGEventUserData, int64(marker))
		events[i] = event
	}
	for _, event := range events {
		postToPID(pid, event)
	}
	return nil
}

// The caller holds the clipboard slot and decides how to restore the copy.
func readMacCopy(ctx context.Context, source macSource, watch *copyInputState, before int64, stage *string) (string, int64, error) {
	*stage = "send_copy"
	err := ErrSourceChanged
	pasteboardOnMain(func() {
		if err = source.check(ctx); err != nil {
			return
		}
		if !watch.unchanged() || secureInput() || copyControlsHeld(macCopyKey) ||
			objc.Send[int64](pasteboard(), macnative.Sel("changeCount")) != before {
			err = ErrSourceChanged
			return
		}
		// Speech keeps the toolbar open. A session-wide shortcut can go
		// to that panel even while the source is still frontmost.
		err = postMacCommandKeys(source.pid, macCopyKey, watch.marker)
	})
	if err != nil {
		return "", 0, err
	}

	*stage = "wait_copy"
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	wait := time.NewTimer(time.Second)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", 0, ctx.Err()
		case <-wait.C:
			return "", 0, context.DeadlineExceeded
		case <-tick.C:
			if err := source.check(ctx); err != nil {
				return "", 0, err
			}
			if !watch.unchanged() || secureInput() {
				return "", 0, ErrSourceChanged
			}
			n := pasteboardChange()
			if n == before {
				continue
			}
			*stage = "read_copy"
			var text string
			pasteboardOnMain(func() {
				text = macnative.GoString(pasteboard().Send(macnative.Sel("stringForType:"), macnative.String("public.utf8-plain-text")))
			})
			if err := source.check(ctx); err != nil {
				return "", 0, err
			}
			if !watch.unchanged() || pasteboardChange() != n || secureInput() {
				return "", 0, ErrSourceChanged
			}
			return text, n, nil
		}
	}
}

func ClipboardVersion() int64 { return pasteboardChange() }
