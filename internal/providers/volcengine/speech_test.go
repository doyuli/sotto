package volcengine

import (
	"strings"
	"testing"
	"testing/iotest"
)

func TestSpeechRequiresCompletion(t *testing.T) {
	// An interrupted response may already have returned a playable first frame.
	for _, end := range []string{"", `{"code":45000000}`, `{"code":0,"data":"!"}`, `{}`} {
		if _, err := decodeSpeech(strings.NewReader(`{"code":0,"data":"SUQzYQ=="}` + end)); err == nil {
			t.Fatal("accepted an incomplete clip")
		}
	}
}

func TestSpeechSplitEvents(t *testing.T) {
	// HTTP can split a single event or Base64 value across multiple reads.
	body := iotest.OneByteReader(strings.NewReader(`{"code":0,"data":"SUQz"}{"code":0,"data":"Y2xpcA=="}{"code":20000000}`))
	data, err := decodeSpeech(body)
	if err != nil || string(data) != "ID3clip" {
		t.Fatal(string(data), err)
	}
}
