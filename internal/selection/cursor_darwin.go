package selection

import (
	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

// The system cursor can be a fresh object even for a standard arrow.
// Compare geometry with AppKit's own cursors, without rasterizing images
// or retaining objects across event callbacks.
type macCursorGeometry struct {
	size    macnative.Size
	hotSpot macnative.Point
}

type macCursorShapes map[macCursorGeometry]cursorShape

func (shapes macCursorShapes) add(key macCursorGeometry, shape cursorShape) {
	if key.size.Width <= 0 || key.size.Height <= 0 {
		return
	}
	// Different cursor families can share a size and hot spot. Avoid
	// classifying ambiguous matches based on registration order.
	if previous, ok := shapes[key]; ok && previous != shape {
		shape = cursorUnknown
	}
	shapes[key] = shape
}

func cursorGeometry(cursor objc.ID) macCursorGeometry {
	if cursor == 0 {
		return macCursorGeometry{}
	}
	image := cursor.Send(macnative.Sel("image"))
	if image == 0 {
		return macCursorGeometry{}
	}
	return macCursorGeometry{
		size:    objc.Send[macnative.Size](image, macnative.Sel("size")),
		hotSpot: objc.Send[macnative.Point](cursor, macnative.Sel("hotSpot")),
	}
}

// Build and use the reader on the AppKit thread. currentSystemCursor is
// deprecated, and currentCursor only describes our own application.
func newMacCursorReader(class objc.ID) func() cursorShape {
	current := macnative.Sel("currentSystemCursor")
	if class == 0 || !objc.Send[bool](class, macnative.Sel("respondsToSelector:"), current) {
		return func() cursorShape { return cursorUnknown }
	}
	shapes := make(macCursorShapes)
	for _, ref := range []struct {
		name  string
		shape cursorShape
	}{
		{"IBeamCursor", cursorText},
		{"IBeamCursorForVerticalLayout", cursorText},
		{"arrowCursor", cursorArrow},
		{"pointingHandCursor", cursorArrow},
		{"openHandCursor", cursorOther},
		{"closedHandCursor", cursorOther},
		{"crosshairCursor", cursorOther},
	} {
		sel := macnative.Sel(ref.name)
		if objc.Send[bool](class, macnative.Sel("respondsToSelector:"), sel) {
			shapes.add(cursorGeometry(class.Send(sel)), ref.shape)
		}
	}
	return func() cursorShape {
		return shapes[cursorGeometry(class.Send(current))]
	}
}
