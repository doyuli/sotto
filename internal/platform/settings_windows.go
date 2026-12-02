package platform

import "github.com/egoist/mygo"

// ConfigureSettingsWindowZOrder raises focused settings over topmost bubble panels.
func ConfigureSettingsWindowZOrder(w *mygo.Window) {
	w.OnFocus(func() { w.SetAlwaysOnTop(true) })
	w.OnBlur(func() { w.SetAlwaysOnTop(false) })
}
