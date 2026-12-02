//go:build !windows

package platform

import "github.com/egoist/mygo"

func ConfigureSettingsWindowZOrder(*mygo.Window) {}
