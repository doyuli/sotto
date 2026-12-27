//go:build windows

package speech

import (
	"bytes"
	"os"
	"testing"
)

// Opt in because minimal Windows CI images may have no speech engine installed.
// Empty utterances exercise COM and voice selection without audible playback.
func TestSAPIIntegration(t *testing.T) {
	if os.Getenv("SOTTO_TEST_SAPI") != "1" {
		t.Skip("set SOTTO_TEST_SAPI=1 to test installed SAPI voices")
	}
	voices, err := Voices()
	if err != nil || len(voices) == 0 {
		t.Fatalf("installed SAPI voices: %d, %v", len(voices), err)
	}
	runThread(func() {
		e, err := newEngine()
		if err != nil {
			t.Fatal(err)
		}
		defer e.close()
		e.speak(&request{options: Options{Voice: voices[0].ID, Rate: 1.5}, onError: func(err error) { t.Errorf("custom voice: %v", err) }})
		for _, lang := range []string{"zh-HANS", "en", "ja", "auto", "latin"} {
			e.speak(&request{lang: lang, onError: func(err error) { t.Errorf("language %s: %v", lang, err) }})
		}
		// The first utterance opens SAPI. Only then does a status check reach COM.
		if status := e.(*sapi).playbackDone(); status.err != nil {
			t.Fatal(status.err)
		}

		// MCI open returned 266 after system speech left COM initialized.
		// Each silent MPEG-1 Layer III frame is 96 bytes at 32 kbps / 48 kHz.
		frame := [96]byte{0xff, 0xfb, 0x14, 0xc0}
		recording := bytes.Repeat(frame[:], 16)
		for _, accent := range []string{"British", "American"} {
			e.stop()
			e.speak(&request{audio: recording, onError: func(err error) { t.Fatalf("%s recording after SAPI: %v", accent, err) }})
		}
		e.speak(&request{lang: "en", onError: func(err error) { t.Fatalf("SAPI after recordings: %v", err) }})
	})
}
