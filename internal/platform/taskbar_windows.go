package platform

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"

	"sotto/resources"
)

const (
	taskbarIconFile = "taskbar-windows.ico"
	taskbarAppID    = "app.sotto"

	relaunchCommandProperty     = 2
	relaunchIconProperty        = 3
	relaunchDisplayNameProperty = 4
	appIDProperty               = 5
	vtLPWSTR                    = 31
)

var (
	procWindowPropertyStore = windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetPropertyStoreForWindow")
	iidPropertyStore        = windows.GUID{Data1: 0x886D8EEB, Data2: 0x8CF2, Data3: 0x4446, Data4: [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	appUserModelPropertySet = windows.GUID{Data1: 0x9F4C2855, Data2: 0x9F79, Data3: 0x4B39, Data4: [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}
)

// InitTaskbar registers before settings or the native updater creates a window.
func InitTaskbar() {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("taskbar relaunch executable: %v", err)
	}
	icon := filepath.Join(filepath.Dir(exe), taskbarIconFile)
	info, err := os.Stat(icon)
	if err != nil && !os.IsNotExist(err) {
		log.Printf("taskbar relaunch icon: %v", err)
	}
	canPin := exe != "" && err == nil && info.Mode().IsRegular()
	id := taskbarAppID
	if mygo.IsDev() {
		id += ".dev"
	}

	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if w.IsPanel() {
			return
		}
		if err := w.SetIcon(resources.TaskbarIcon); err != nil {
			log.Printf("set taskbar window icon: %v", err)
		}
		if !canPin {
			return
		}
		store, err := windowPropertyStore(w.NativeHandle())
		if err != nil {
			log.Printf("configure taskbar pin: %v", err)
			return
		}
		if err := store.configure(exe, icon, mygo.App.Name(), id); err != nil {
			store.release()
			log.Printf("configure taskbar pin: %v", err)
			return
		}

		// MyGo fires OnClosed synchronously during WM_DESTROY, even for
		// Destroy. The native handle is already detached from w by then.
		w.OnClosed(func() {
			defer store.release()
			if err := store.clear(); err != nil {
				log.Printf("clear taskbar pin properties: %v", err)
			}
		})
	})
}

type taskbarPropertyKey struct {
	format windows.GUID
	id     uint32
}

type taskbarPropVariant struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr // Reserve the rest of the native PROPVARIANT union.
}

type taskbarPropertyStore struct {
	vtable *struct {
		queryInterface, addRef, release uintptr
		getCount, getAt, getValue       uintptr
		setValue, commit                uintptr
	}
}

func windowPropertyStore(hwnd uintptr) (*taskbarPropertyStore, error) {
	var store *taskbarPropertyStore
	result, _, _ := procWindowPropertyStore.Call(hwnd, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store)))
	if int32(result) < 0 {
		return nil, fmt.Errorf("get window property store: %w", windows.Errno(uint32(result)))
	}
	return store, nil
}

func (s *taskbarPropertyStore) release() {
	syscall.SyscallN(s.vtable.release, uintptr(unsafe.Pointer(s)))
}

func (s *taskbarPropertyStore) set(id uint32, value taskbarPropVariant) error {
	key := taskbarPropertyKey{format: appUserModelPropertySet, id: id}
	result, _, _ := syscall.SyscallN(s.vtable.setValue, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(value.text) // The Shell copies the borrowed string during SetValue.
	if int32(result) < 0 {
		return fmt.Errorf("set window property %d: %w", id, windows.Errno(uint32(result)))
	}
	return nil
}

func (s *taskbarPropertyStore) configure(exe, icon, name, id string) error {
	// Windows refreshes the taskbar group when the AppUserModelID is set.
	for _, property := range []struct {
		id   uint32
		text string
	}{
		{relaunchCommandProperty, windows.ComposeCommandLine([]string{exe})},
		{relaunchIconProperty, icon + ",0"},
		{relaunchDisplayNameProperty, name},
		{appIDProperty, id},
	} {
		text, err := windows.UTF16PtrFromString(property.text)
		if err != nil {
			return errors.Join(fmt.Errorf("encode window property %d: %w", property.id, err), s.clear())
		}
		if err := s.set(property.id, taskbarPropVariant{kind: vtLPWSTR, text: text}); err != nil {
			return errors.Join(err, s.clear())
		}
	}
	return nil
}

func (s *taskbarPropertyStore) clear() error {
	empty := taskbarPropVariant{}
	return errors.Join(
		s.set(appIDProperty, empty),
		s.set(relaunchCommandProperty, empty),
		s.set(relaunchIconProperty, empty),
		s.set(relaunchDisplayNameProperty, empty),
	)
}
