package speech

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPronunciationFileCleanupRetriesAfterSharingViolation(t *testing.T) {
	// Dropping the path on the first failed removal left the MP3 in TEMP.
	path := filepath.Join(t.TempDir(), "recording.mp3")
	if err := os.WriteFile(path, []byte("recording"), 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	player := sapi{clip: mpegClip{path: path}}
	status := player.playbackDone()
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	if status.finished || status.err == nil || status.clipFailed {
		t.Fatal("reported playback cleanup complete with the recording still locked")
	}
	if status := player.playbackDone(); !status.finished || status.err != nil {
		t.Fatalf("cleanup after unlock: %+v", status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary file after cleanup: %v", err)
	}
}
