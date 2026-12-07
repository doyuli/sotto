//go:build !windows

package ocr

func HandleWorkerCommand() (bool, error) { return false, nil }
