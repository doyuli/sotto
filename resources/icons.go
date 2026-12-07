// Package resources embeds the icon artwork that Sotto uses at runtime.
package resources

import _ "embed"

//go:embed icons/ui/bubble-mark-shape.svg
var BubbleMarkShape []byte

//go:embed icons/ui/bubble-mark-letter.svg
var BubbleMarkLetter []byte

//go:embed icons/ui/selection-button.svg
var SelectionButtonMark []byte
