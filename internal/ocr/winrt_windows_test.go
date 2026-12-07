//go:build windows

package ocr

import (
	"context"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWinRTScriptParses(t *testing.T) {
	// The embedded worker is production PowerShell, not exercised by Go helper workers.
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$tokens=$null; $errors=$null; [void][System.Management.Automation.Language.Parser]::ParseInput([Console]::In.ReadToEnd(), [ref]$tokens, [ref]$errors); if ($errors.Count) { $errors | ForEach-Object { [Console]::Error.WriteLine($_.Message) }; exit 1 }`)
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("parse worker: %v: %s", err, output)
	}
}

func TestWinRTNativeRepeatedRequests(t *testing.T) {
	if os.Getenv("SOTTO_OCR_PREFLIGHT") != "1" {
		t.Skip("set SOTTO_OCR_PREFLIGHT=1 for system OCR and installed language packs")
	}
	f, err := os.Open("testdata/screenshot.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var processes []*exec.Cmd
	w := winrt{command: func() *exec.Cmd {
		cmd := newWinRTCommand()
		processes = append(processes, cmd)
		return cmd
	}}
	for range 2 {
		got, err := w.recognize(ctx, img, "")
		if err != nil || len(got.Lines) == 0 {
			t.Fatalf("one-shot worker round trip: lines=%d err=%v", len(got.Lines), err)
		}
	}
	if len(processes) != 2 {
		t.Fatalf("started %d workers for two requests", len(processes))
	}
	for _, cmd := range processes {
		if cmd.ProcessState == nil {
			t.Fatal("system OCR worker survived its request")
		}
	}
}
