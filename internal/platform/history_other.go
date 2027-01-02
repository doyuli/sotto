//go:build !windows

package platform

import "github.com/egoist/mygo"

func HistoryWindow(o mygo.WindowOptions) mygo.WindowOptions {
	return SettingsWindow(o)
}
