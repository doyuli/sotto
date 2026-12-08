//go:build darwin || windows

package platform

import "github.com/egoist/mygo"

// ConfigureSettingsWindowZOrder raises focused settings over topmost bubble panels.
func ConfigureSettingsWindowZOrder(w *mygo.Window) {
	// MyGo starts nonactivating panels in the floating group.
	if w.IsPanel() {
		w.SetAlwaysOnTop(false)
	}
	w.OnFocus(func() { w.SetAlwaysOnTop(true) })
	w.OnBlur(func() { w.SetAlwaysOnTop(false) })
}
