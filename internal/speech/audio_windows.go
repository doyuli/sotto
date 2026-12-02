package speech

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var mciSendString = windows.NewLazySystemDLL("winmm.dll").NewProc("mciSendStringW")

// The native MPEG decoder needs a seekable file. The speech worker owns both
// the device alias and its temporary file until playback ends or is replaced.
type mpegClip struct{ path, alias string }

func mci(command string) (string, error) {
	cmd, err := windows.UTF16PtrFromString(command)
	if err != nil {
		return "", fmt.Errorf("encode MCI command: %w", err)
	}
	var result [128]uint16
	code, _, _ := mciSendString.Call(uintptr(unsafe.Pointer(cmd)), uintptr(unsafe.Pointer(&result[0])), uintptr(len(result)), 0)
	if code != 0 {
		return "", fmt.Errorf("MCI %s: code %d", strings.Fields(command)[0], code)
	}
	return windows.UTF16ToString(result[:]), nil
}

func (clip *mpegClip) play(data []byte) error {
	file, err := os.CreateTemp("", "sottoaudio*.mp3")
	if err != nil {
		return fmt.Errorf("create pronunciation file: %w", err)
	}
	clip.path = file.Name()
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		clip.close()
		return fmt.Errorf("write pronunciation: %w", writeErr)
	}
	if closeErr != nil {
		clip.close()
		return fmt.Errorf("close pronunciation file: %w", closeErr)
	}
	alias := strings.TrimSuffix(filepath.Base(clip.path), ".mp3")
	if _, err = mci(fmt.Sprintf(`open "%s" type mpegvideo alias %s`, clip.path, alias)); err != nil {
		clip.close()
		return err
	}
	clip.alias = alias
	if _, err = mci("play " + alias); err != nil {
		clip.close()
		return err
	}
	return nil
}

func (clip *mpegClip) close() error {
	if clip.alias != "" {
		if _, err := mci("close " + clip.alias); err != nil {
			return err
		}
		clip.alias = ""
	}
	if clip.path != "" {
		if err := os.Remove(clip.path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove pronunciation file: %w", err)
		}
		clip.path = ""
	}
	return nil
}
