package selection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessExecutable(t *testing.T) {
	// A full path would miss every client in the basename-only policy.
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := processExecutable(uint32(os.Getpid())); !strings.EqualFold(got, filepath.Base(path)) {
		t.Fatalf("process executable = %q, want %q", got, filepath.Base(path))
	}
}

func TestEditorProcessIdentity(t *testing.T) {
	if parent := processParent(uint32(os.Getpid())); parent == 0 || parent != uint32(os.Getppid()) {
		t.Fatalf("unexpected parent %d", parent)
	}
	const host = `D:\WPS\office6\wps.exe`
	if !sameInstallDirectory(host, `d:\wps\OFFICE6\ET.exe`) || !sameInstallDirectory(`C:\Editor\host.exe`, `C:\Editor\helper.exe`) {
		t.Fatal("same installation was rejected")
	}
	for _, editor := range []string{`D:\Other\et.exe`, `D:\WPS\office6\sub\other.exe`, ""} {
		if sameInstallDirectory(host, editor) || sameInstallDirectory(editor, host) {
			t.Fatalf("accepted unrelated editor %q", editor)
		}
	}
}
