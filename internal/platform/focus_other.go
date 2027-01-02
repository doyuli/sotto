//go:build !darwin && !windows

package platform

func ForegroundSource() uintptr    { return 0 }
func FocusReturnTo(uintptr) func() { return nil }
