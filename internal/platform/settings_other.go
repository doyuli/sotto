//go:build !windows && !darwin

package platform

import "github.com/egoist/mygo"

func ConfigureSettingsWindowZOrder(*mygo.Window) {}
