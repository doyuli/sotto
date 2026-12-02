//go:build darwin

package platform

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestMacAccessoryInitialization(t *testing.T) {
	Init()
	if got := mygo.App.ActivationPolicy(); got != mygo.ActivationPolicyAccessory {
		t.Fatalf("activation policy = %q", got)
	}
	o := SettingsWindow(mygo.WindowOptions{Title: "settings", Width: 780})
	if !o.Panel || !o.Hidden || o.Width != 780 {
		t.Fatalf("settings must be created as a hidden nonactivating panel: %+v", o)
	}
}

func TestMacMenuLeavesBodyFontShortcutsToNativeViews(t *testing.T) {
	// AppKit dispatched the default WebView zoom commands before the
	// translation panels could receive the key presses.
	Init()
	menu := mygo.App.Menu()
	if menu == nil {
		t.Fatal("the implicit MyGo menu reserves the reading shortcuts")
	}
	hasInspectorShortcut := false
	for _, group := range menu.Items() {
		for _, item := range group.Submenu {
			switch item.Role {
			case mygo.RoleZoomIn, mygo.RoleZoomOut:
				t.Errorf("native menu reserves %s for %s", item.Accelerator, item.Role)
			case mygo.RoleToggleDevTools:
				hasInspectorShortcut = item.Accelerator != ""
			}
		}
	}
	if !hasInspectorShortcut {
		t.Error("the native UI inspector lost its shortcut")
	}
}
