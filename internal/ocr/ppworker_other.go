//go:build !windows

package ocr

func HandleWorkerCommand() (bool, error) { return false, nil }

func NewScreenshot(_ string) *Screenshot { return &Screenshot{onDemand: recognizeWith} }

func WaitForScreenshotWorkers() {}
