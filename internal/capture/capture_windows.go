//go:build windows

package capture

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
	"sotto/internal/screencoords"
)

// The GDI screen capture: a screen device context covers the whole
// virtual screen in physical pixels — the process is per-monitor DPI
// aware, as mygo's window layer requires — so one BitBlt takes any
// rectangle, across monitors and their negative coordinates alike.

var (
	modUser32 = windows.NewLazySystemDLL("user32.dll")
	modGdi32  = windows.NewLazySystemDLL("gdi32.dll")
	modDwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	procGetDC     = modUser32.NewProc("GetDC")
	procReleaseDC = modUser32.NewProc("ReleaseDC")

	procCreateCompatibleDC = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = modGdi32.NewProc("DeleteDC")
	procCreateDIBSection   = modGdi32.NewProc("CreateDIBSection")
	procDeleteObject       = modGdi32.NewProc("DeleteObject")
	procSelectObject       = modGdi32.NewProc("SelectObject")
	procGetMonitorInfo     = modUser32.NewProc("GetMonitorInfoW")
	procBitBlt             = modGdi32.NewProc("BitBlt")
	procGdiFlush           = modGdi32.NewProc("GdiFlush")
	procDwmFlush           = modDwmapi.NewProc("DwmFlush")
)

const (
	biRGB        = 0
	biBitCount   = 32
	dibRGBColors = 0 // BI_RGB
	srcCopy      = 0x00CC0020
	captureBlt   = 0x40000000
)

type rect struct{ Left, Top, Right, Bottom int32 }

// bitmapInfo is BITMAPINFOHEADER followed by no color table, for a
// 32-bpp top-down DIB.
type bitmapInfo struct {
	Size          uint32
	Width         int32
	Height        int32 // negative: top-down, rows in memory top to bottom
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// bitBlt takes pw×ph physical pixels at px,py of the virtual screen.
func bitBlt(px, py, pw, ph, maxPixels int) (image.Image, error) {
	bytes, err := pixelBytes(int64(px), int64(py), int64(pw), int64(ph), maxPixels)
	if err != nil {
		return nil, err
	}
	// GDI batches are thread-local; copy, flush and release on the same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("capture: GetDC(0) failed")
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("capture: CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	header := bitmapInfo{
		Size:     uint32(unsafe.Sizeof(bitmapInfo{})),
		Width:    int32(pw),
		Height:   -int32(ph), // top-down
		Planes:   1,
		BitCount: biBitCount,
	}
	var bits uintptr
	bmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&header)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == 0 {
		return nil, fmt.Errorf("capture: CreateDIBSection failed")
	}
	prev, _, _ := procSelectObject.Call(memDC, bmp)
	defer func() {
		// Deselect the bitmap before deleting it.
		if prev != 0 {
			procSelectObject.Call(memDC, prev)
		}
		procDeleteObject.Call(bmp)
	}()
	if prev == 0 {
		return nil, fmt.Errorf("capture: SelectObject failed")
	}
	// CAPTUREBLT brings layered windows along, at a flicker cost the
	// one-shot grab can afford.
	if r, _, _ := procBitBlt.Call(memDC, 0, 0, uintptr(pw), uintptr(ph), screenDC, uintptr(int32(px)), uintptr(int32(py)), srcCopy|captureBlt); r == 0 {
		return nil, fmt.Errorf("capture: BitBlt failed")
	}
	if ok, _, _ := procGdiFlush.Call(); ok == 0 {
		return nil, fmt.Errorf("capture: GdiFlush failed")
	}

	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	// native through the DIB's memory pointer, as internal/selection
	// does, so go vet sees a legal conversion.
	src := unsafe.Slice((*byte)(native(bits)), bytes)
	// The DIB's rows are BGRA; GDI leaves the alpha undefined, and the
	// screen is opaque, so every pixel comes out at full opacity.
	for i := 0; i < len(src); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = src[i+2], src[i+1], src[i], 0xff
	}
	return img, nil
}

// native turns a pointer Win32 returned into one Go can look through;
// the same trick mygo's own win32 layer uses to keep go vet content.
func native(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func captureDisplays(ctx context.Context, ids []int64, snap bool, emit func(snapshotResult)) error {
	// The UI has hidden the old overlays and transient bubble. Wait for
	// composition on the capture worker before reading any desktop pixels.
	if status, _, _ := procDwmFlush.Call(); int32(status) < 0 {
		return fmt.Errorf("capture: DwmFlush failed (HRESULT %#x)", uint32(status))
	}
	if snap {
		// Window enumeration needs no pixels. Overlap it with the first
		// BitBlt instead of holding up the entire capture batch.
		ready := make(chan map[int64][]image.Rectangle, 1)
		go func() { ready <- windowRects(ids) }()
		send := emit
		var candidates map[int64][]image.Rectangle
		emit = func(result snapshotResult) {
			if ready != nil {
				select {
				case candidates = <-ready:
					ready = nil
				case <-ctx.Done():
					return
				}
			}
			result.frame.Windows = candidates[result.frame.ID]
			send(result)
		}
	}
	captureEachDisplay(ctx, ids, snapshot, emit)
	return nil
}

// MyGo's Windows display ID is an HMONITOR. Resolve its physical rectangle
// directly so the capture needs no overlay HWND and keeps negative origins.
func snapshot(displayID int64, maxPixels int) (image.Image, error) {
	r, err := monitorRect(displayID)
	if err != nil {
		return nil, err
	}
	return bitBlt(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), maxPixels)
}

func monitorRect(displayID int64) (image.Rectangle, error) {
	var info struct {
		size          uint32
		monitor, work rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := procGetMonitorInfo.Call(uintptr(displayID), uintptr(unsafe.Pointer(&info))); ok == 0 {
		return image.Rectangle{}, fmt.Errorf("capture: get display bounds: %w", err)
	}
	r := info.monitor
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), nil
}

// Walk the existing Z order before the selection panels cover the desktop.
// A bounded walk also terminates if windows are reordered during capture.
func windowRects(ids []int64) map[int64][]image.Rectangle {
	monitors := make(map[int64]image.Rectangle, len(ids))
	for _, id := range ids {
		if r, err := monitorRect(id); err == nil {
			monitors[id] = r
		}
	}
	shell, _, _ := modUser32.NewProc("GetShellWindow").Call()
	style := modUser32.NewProc("GetWindowLongPtrW")
	layered := modUser32.NewProc("GetLayeredWindowAttributes")
	class := modUser32.NewProc("GetClassNameW")
	const exTransparent, exToolWindow, exLayered, exNoActivate = 0x20, 0x80, 0x80000, 0x08000000
	exStyle := int32(-20) // GWL_EXSTYLE
	top := modUser32.NewProc("GetTopWindow")
	next := modUser32.NewProc("GetWindow")
	visible := modUser32.NewProc("IsWindowVisible")
	iconic := modUser32.NewProc("IsIconic")
	attr := modDwmapi.NewProc("DwmGetWindowAttribute")
	layout := screencoords.Current()
	out := make(map[int64][]image.Rectangle, len(ids))
	h, _, _ := top.Call(0)
	for i := 0; h != 0 && i < 4096; i++ {
		hwnd := h
		h, _, _ = next.Call(hwnd, 2) // GW_HWNDNEXT
		if ok, _, _ := visible.Call(hwnd); ok == 0 {
			continue
		}
		if ok, _, _ := iconic.Call(hwnd); ok != 0 {
			continue
		}
		var cloaked uint32
		attr.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
		if cloaked != 0 {
			continue
		}
		if hwnd == shell {
			continue
		}
		flags, _, _ := style.Call(hwnd, uintptr(exStyle))
		if flags&exTransparent != 0 || flags&exToolWindow != 0 && flags&exNoActivate != 0 {
			continue
		}
		if flags&exLayered != 0 {
			var alpha byte
			var mask uint32
			if ok, _, _ := layered.Call(hwnd, 0, uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&mask))); ok != 0 && mask&2 != 0 && alpha == 0 {
				continue
			}
		}
		var name [128]uint16
		n, _, _ := class.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		switch windows.UTF16ToString(name[:n]) {
		case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "tooltips_class32", "SysShadow":
			continue
		}
		var r rect
		if hr, _, _ := attr.Call(hwnd, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); int32(hr) < 0 {
			continue
		}
		bounds := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
		appendWindowRects(out, monitors, layout, bounds)
	}
	return out
}
