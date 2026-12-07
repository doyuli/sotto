//go:build !windows

package ocr

func HandleWorkerCommand() (bool, error) { return false, nil }

func PrepareScreenshot() *PreparedScreenshot { return nil }

func WaitForScreenshotWorkers() {}
