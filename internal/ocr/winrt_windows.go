//go:build windows

package ocr

import (
	"context"
	"image"
	"os/exec"
	"strings"
	"syscall"

	_ "embed"
)

//go:embed winrt.ps1
var script string

func recognizeWith(ctx context.Context, img image.Image, lang string) (Text, error) {
	return recognizeEngines(ctx, img, strings.TrimSpace(lang), recognizePPOCR, recognizeWinRT)
}

func NewScreenshot(engine string) *Screenshot {
	return windowsScreenshot(engine, recognizePPOCR, recognizeWinRT, startLocalPPOCR)
}

func recognizeWinRT(ctx context.Context, img image.Image, lang string) (Text, error) {
	w := winrt{command: newWinRTCommand}
	return w.recognize(ctx, img, lang)
}

func newWinRTCommand() *exec.Cmd {
	cmd := exec.Command("powershell.exe",
		"-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass",
		"-Command", script)
	// A GUI process starting a console one flashes a PowerShell window
	// over everything; HideWindow keeps the engine invisible.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
