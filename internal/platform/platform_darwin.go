//go:build darwin

package platform

import (
	"errors"
	"log"
	"os"

	"github.com/egoist/mygo"

	"sotto/internal/macnative"
)

func WorkspaceGeneration() uint64 { return macnative.WorkspaceGeneration() }

func PermissionMessage(err error) string {
	if errors.Is(err, macnative.ErrAccessibility) {
		return macnative.ErrAccessibility.Error()
	}
	if errors.Is(err, macnative.ErrScreenRecording) {
		return macnative.ErrScreenRecording.Error()
	}
	return ""
}

func Init() {
	if err := ensureTempDir(); err != nil {
		log.Printf("restore macOS temporary directory: %v", err)
	}
	// Set before Run: the first NSApplication initialization must be accessory.
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	// AppKit handles menu equivalents before native views see keyDown. The
	// default View menu's WebView zoom would consume the reading shortcuts.
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleReload},
			{Role: mygo.RoleForceReload},
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleResetZoom},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}

// PopClip can omit TMPDIR. Supply the user's directory before MyGo chooses
// its socket and lock, leaving explicit overrides alone.
func ensureTempDir() error {
	if os.Getenv("TMPDIR") != "" {
		return nil
	}
	if _, err := macnative.Framework("Foundation"); err != nil {
		return err
	}
	var dir string
	macnative.Pool(func() {
		manager := macnative.Class("NSFileManager").Send(macnative.Sel("defaultManager"))
		dir = macnative.GoString(manager.Send(macnative.Sel("temporaryDirectory")).Send(macnative.Sel("path")))
	})
	if dir == "" {
		return errors.New("missing user temporary directory")
	}
	return os.Setenv("TMPDIR", dir)
}

func SettingsWindow(o mygo.WindowOptions) mygo.WindowOptions {
	o.Panel, o.Hidden = true, true
	return o
}
