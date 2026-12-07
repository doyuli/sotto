//go:build !windows

package ocr

func winRTLoaded() bool                  { return false }
func releaseIdleWinRT() bool             { return true }
func HandleWorkerCommand() (bool, error) { return false, nil }
