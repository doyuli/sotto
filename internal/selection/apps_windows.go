package selection

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Reuse the callback across picker openings. Windows invokes it synchronously.
var collectVisiblePID = windows.NewCallback(func(hwnd windows.HWND, pids *map[uint32]bool) uintptr {
	if windows.IsWindowVisible(hwnd) {
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		if pid != 0 && pid != uint32(os.Getpid()) {
			(*pids)[pid] = true
		}
	}
	return 1
})

func RunningExecutables() ([]string, error) {
	pids := map[uint32]bool{}
	// EnumWindows retains the original address across callbacks that can grow the Go stack.
	var pin runtime.Pinner
	pin.Pin(&pids)
	defer pin.Unpin()
	if err := windows.EnumWindows(collectVisiblePID, unsafe.Pointer(&pids)); err != nil {
		return nil, fmt.Errorf("enumerate windows: %w", err)
	}
	var ids []string
	for pid := range pids {
		if id := processExecutable(pid); strings.EqualFold(filepath.Ext(id), ".exe") {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
