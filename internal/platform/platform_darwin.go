//go:build darwin

package platform

import (
	"errors"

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

func SettingsWindow(o mygo.WindowOptions) mygo.WindowOptions {
	o.Panel, o.Hidden = true, true
	return o
}

func ShowBubbleWindow(w *mygo.Window, trigger string) {
	if trigger == "input" {
		w.Show()
	} else {
		w.ShowInactive()
	}
}

func UpdateDescription() string {
	return "后台检查新版本，有更新时从菜单栏确认安装"
}
