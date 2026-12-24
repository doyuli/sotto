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

func (shapes macCursorShapes) classify(key macCursorGeometry) cursorShape {
	if shape, ok := shapes[key]; ok {
		return shape
	}
	if key.size.Width <= 0 || key.size.Height <= 0 {
		return cursorUnknown
	}
	return cursorCustom
}

// macOS 15 uses separate cursors for window frames and table dividers.
// A window at a size limit can show a one-way resize cursor.
func (shapes macCursorShapes) addFrameCursors(geometry func(position, directions uintptr) macCursorGeometry) {
	// NSCursorFrameResizePosition and NSCursorFrameResizeDirections in NSCursor.h.
	const top, left, bottom, right = 1, 2, 4, 8
	const inward, outward = 1, 2
	for _, edge := range []uintptr{top, left, bottom, right, top | left, top | right, bottom | left, bottom | right} {
		for _, directions := range []uintptr{inward, outward, inward | outward} {
			shapes.add(geometry(edge, directions), cursorManipulation)
		}
	}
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
		{"crosshairCursor", cursorCrosshair},
		{"openHandCursor", cursorManipulation},
		{"closedHandCursor", cursorManipulation},
		{"resizeLeftRightCursor", cursorManipulation},
		{"resizeUpDownCursor", cursorManipulation},
		{"resizeLeftCursor", cursorManipulation},
		{"resizeRightCursor", cursorManipulation},
		{"resizeUpCursor", cursorManipulation},
		{"resizeDownCursor", cursorManipulation},
		{"columnResizeCursor", cursorManipulation},
		{"rowResizeCursor", cursorManipulation},
		{"zoomInCursor", cursorManipulation},
		{"zoomOutCursor", cursorManipulation},
		{"dragCopyCursor", cursorManipulation},
		{"dragLinkCursor", cursorManipulation},
		{"disappearingItemCursor", cursorManipulation},
		{"operationNotAllowedCursor", cursorManipulation},
		{"contextualMenuCursor", cursorManipulation},
	} {
		sel := macnative.Sel(ref.name)
		if objc.Send[bool](class, macnative.Sel("respondsToSelector:"), sel) {
			shapes.add(cursorGeometry(class.Send(sel)), ref.shape)
		}
	}
	resize := macnative.Sel("frameResizeCursorFromPosition:inDirections:")
	if objc.Send[bool](class, macnative.Sel("respondsToSelector:"), resize) {
		shapes.addFrameCursors(func(position, directions uintptr) macCursorGeometry {
			return cursorGeometry(class.Send(resize, position, directions))
		})
	}
	return func() cursorShape {
		return shapes.classify(cursorGeometry(class.Send(current)))
	}
}
