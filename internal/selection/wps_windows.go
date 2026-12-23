//go:build windows

package selection

import (
	"context"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
)

func (source winEdit) documentReader() nativeRangeReader {
	thread, owner := windowThread(source.control)
	current := func() bool {
		currentThread, currentOwner := windowThread(source.control)
		return thread == currentThread && owner == currentOwner && source.current() && source.focusedControl()
	}
	return func(ctx context.Context) (Selection, error) {
		if !current() || !isWPSWriter(processExecutable(owner), windowClass(source.control)) {
			return Selection{}, ErrSourceChanged
		}
		probe, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		selected, err := uia.tryRead(probe, func() (Selection, error) {
			return onSelectionMTA(func() (Selection, error) {
				return wpsSelection(probe, source.control)
			})
		})
		if !current() {
			return Selection{}, ErrSourceChanged
		}
		return selected, err
	}
}

func wpsSelection(ctx context.Context, control uintptr) (Selection, error) {
	const objidNativeOM = 0xfffffff0
	var window *ole.IDispatch
	hr, _, _ := procAccessibleObjectFromWindow.Call(control, objidNativeOM, uintptr(unsafe.Pointer(ole.IID_IDispatch)), uintptr(unsafe.Pointer(&window)))
	if hr != 0 || window == nil {
		return Selection{}, ErrNoSelection
	}
	defer window.Release()
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	value, err := window.GetProperty("Selection")
	if value != nil {
		defer value.Clear()
	}
	if err != nil || value == nil || value.ToIDispatch() == nil {
		return Selection{}, ErrNoSelection
	}
	selection := value.ToIDispatch()
	property := func(name string) any {
		if ctx.Err() != nil {
			return nil
		}
		result, err := selection.GetProperty(name)
		if result != nil {
			defer result.Clear()
		}
		if err != nil || result == nil || (result.VT != ole.VT_I4 && result.VT != ole.VT_BSTR) {
			return nil
		}
		return result.Value()
	}
	return readWPSRange(ctx, property)
}
