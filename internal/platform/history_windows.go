//go:build windows

package platform

import "github.com/egoist/mygo"

// HistoryWindow applies platform window options for the history window.
// Using Transparent on Windows routes native UI through DirectComposition so
// continuous scrolling does not bypass Windows 11 rounded corner clipping.
func HistoryWindow(o mygo.WindowOptions) mygo.WindowOptions {
	o.Transparent = true
	return SettingsWindow(o)
}
