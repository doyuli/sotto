//go:build !windows

package platform

import "github.com/egoist/mygo"

func BubbleWindow(o mygo.WindowOptions) mygo.WindowOptions { return o }
