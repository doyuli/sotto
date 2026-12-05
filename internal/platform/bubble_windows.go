//go:build windows

package platform

import "github.com/egoist/mygo"

// BubbleWindow uses DirectComposition so the first frame respects rounded
// corner clipping while the compact panel is being sized.
func BubbleWindow(o mygo.WindowOptions) mygo.WindowOptions {
	o.Transparent = true
	return o
}
