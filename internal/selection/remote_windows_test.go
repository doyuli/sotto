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
