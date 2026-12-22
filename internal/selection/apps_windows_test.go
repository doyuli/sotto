package selection

import (
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRunningExecutablesFirstLoad(t *testing.T) {
	if os.Getenv("SOTTO_DESKTOP") != "1" {
		t.Skip("set SOTTO_DESKTOP=1 in an interactive Windows desktop session")
	}
	// The first enumeration on a fresh picker goroutine could lose the callback's writes.
	window := windows.GetForegroundWindow()
	var pid uint32
	windows.GetWindowThreadProcessId(window, &pid)
	want := processExecutable(pid)
	if !windows.IsWindowVisible(window) || pid == uint32(os.Getpid()) || want == "" {
		t.Skip("need a visible foreground application with a readable executable")
	}
	var apps []string
	var err error
	done := make(chan struct{})
	go func() {
		apps, err = RunningExecutables()
		close(done)
	}()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(apps, func(id string) bool { return strings.EqualFold(id, want) }) {
		t.Fatalf("foreground application missing from first enumeration (%d executables)", len(apps))
	}
}
