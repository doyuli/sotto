//go:build darwin

package platform

import "sotto/internal/macnative"

// ForegroundSource identifies the frontmost application while an entry is pending.
func ForegroundSource() uintptr { return uintptr(macnative.FrontmostPID()) }

// A nonactivating panel releases keyboard focus when it closes.
func FocusReturnTo(uintptr) func() { return nil }
