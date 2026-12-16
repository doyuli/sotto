//go:build darwin

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestMacPopClipInstanceDirectory(t *testing.T) {
	// PopClip omitted TMPDIR, so the extension and Finder could each own
	// a different single-instance lock for the same installed app.
	dir, err := exec.Command("/usr/bin/getconf", "DARWIN_USER_TEMP_DIR").Output()
	if err != nil {
		t.Fatal(err)
	}
	custom := t.TempDir()
	t.Setenv("TMPDIR", "")
	Init()
	if got, want := filepath.Clean(os.TempDir()), filepath.Clean(strings.TrimSpace(string(dir))); got != want {
		t.Fatalf("extension uses %q, Finder uses %q", got, want)
	}
	t.Setenv("TMPDIR", custom)
	Init()
	if got := os.TempDir(); got != custom {
		t.Fatalf("changed caller's temporary directory to %q", got)
	}
}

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
