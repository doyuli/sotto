package capture

import (
	"image"
	"sync"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

var copyWindowInfo func(uint32, uint32) objc.ID
var loadWindowInfo = sync.OnceValue(func() error {
	return macnative.Bind("CoreGraphics", macnative.Symbol{Target: &copyWindowInfo, Name: "CGWindowListCopyWindowInfo"})
})

// SCShareableContent supplies capture geometry, not a stacking contract.
// Use the on-screen Window Server list for front-to-back order and opacity.
// Missing metadata disables snapping without affecting manual capture.
func orderedWindowRects(windows map[uint32]image.Rectangle) []image.Rectangle {
	if loadWindowInfo() != nil {
		return nil
	}
	const onScreenOnly, excludeDesktop = 1, 1 << 4
	info := copyWindowInfo(onScreenOnly|excludeDesktop, 0)
	if info == 0 {
		return nil
	}
	defer info.Send(macnative.Sel("release"))
	return visibleWindowRects(macnative.Items(info), windows)
}

func visibleWindowRects(items []objc.ID, windows map[uint32]image.Rectangle) []image.Rectangle {
	number, alpha := macnative.String("kCGWindowNumber"), macnative.String("kCGWindowAlpha")
	get := macnative.Sel("objectForKey:")
	var out []image.Rectangle
	for _, item := range items {
		id := objc.Send[uint32](item.Send(get, number), macnative.Sel("unsignedIntValue"))
		rect, ok := windows[id]
		if !ok || rect.Empty() {
			continue
		}
		opacity := item.Send(get, alpha)
		if opacity == 0 || objc.Send[float64](opacity, macnative.Sel("doubleValue")) <= 0 {
			continue
		}
		out = append(out, rect)
	}
	return out
}
