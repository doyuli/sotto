//go:build windows

package selection

import (
	"bytes"
	"errors"
	"runtime"
	"syscall"
	"testing"
)

func TestClipboardSnapshotRejectsReportedWin32Errors(t *testing.T) {
	// A null handle alone cannot distinguish a missing DIB from a system failure.
	for _, cause := range []error{nil, syscall.Errno(0), syscall.ERROR_ACCESS_DENIED, syscall.Errno(8)} {
		snap, err := snapshotClipboardFormats(clipboardFormatsForTest([]uint16{cfDIB, cfDIBV5}), func(id uint16, _ uintptr) ([]byte, error) {
			if id == cfDIB {
				return []byte{1}, nil
			}
			return nil, clipboardDataError(cause)
		})
		if cause == nil || cause == syscall.Errno(0) {
			if err != nil || snap == nil || len(snap.formats) != 1 || snap.formats[0].id != cfDIB {
				t.Fatalf("missing peer: snap=%v err=%v", snap, err)
			}
		} else if snap != nil || !errors.Is(err, cause) {
			t.Fatalf("lost Win32 error %v: snap=%v err=%v", cause, snap, err)
		}
	}
}

// Exercise GDI handle cloning without replacing the user's clipboard.
func TestClipboardPaletteHandleRoundTrip(t *testing.T) {
	data := []byte{0, 3, 2, 0, 255, 0, 0, 0, 0, 128, 255, 0}
	h, err := prepareClipboardFormat(clipboardFormat{id: cfPalette, data: data})
	if err != nil {
		t.Fatal(err)
	}
	p := &preparedClipboard{formats: []clipboardFormat{{id: cfPalette, data: data}}, handles: []uintptr{h}}
	defer p.free()
	got, err := readClipboardPalette(h, clipboardOtherLimit)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("palette round trip: data=%v err=%v", got, err)
	}
	if _, err := readClipboardPalette(h, uintptr(len(data)-1)); err == nil {
		t.Fatal("palette read ignored allocation budget")
	}
	p.free()
	if p.handles[0] != 0 {
		t.Fatal("untransferred palette handle retained")
	}
	if _, err := readClipboardPalette(h, clipboardOtherLimit); err == nil {
		t.Fatal("palette GDI object was not deleted")
	}
}

func TestClipboardPalettePreparationRejectsInvalidPayload(t *testing.T) {
	for _, data := range [][]byte{nil, {0, 3}, {0, 3, 0, 0}, {0, 3, 2, 0, 1, 2, 3, 0}, {0, 0, 1, 0, 1, 2, 3, 0}} {
		if h, err := prepareClipboardFormat(clipboardFormat{id: cfPalette, data: data}); err == nil {
			procDeleteObject.Call(h)
			t.Fatalf("invalid palette accepted: %v", data)
		}
	}
}

func TestClipboardRestorePreparesAndReleasesOwner(t *testing.T) {
	// An owner creation failure used to surface only after copy replaced the clipboard.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := prepareClipboardRestore(&clipboardSnapshot{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.free()
	owner := p.owner
	isWindow := modUser32.NewProc("IsWindow")
	if live, _, _ := isWindow.Call(owner); live == 0 {
		t.Fatal("restore owner unavailable before copy")
	}
	p.free()
	if live, _, _ := isWindow.Call(owner); live != 0 {
		t.Fatal("restore owner survived the transaction")
	}
}
