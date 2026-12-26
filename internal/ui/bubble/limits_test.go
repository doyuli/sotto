package bubble

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/translate"
)

func TestComposerRejectsOversizedSubmissionAndRecovers(t *testing.T) {
	// Enter used to fan an entire pasted document out to every enabled service.
	cfg := testBubbleConfig()
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(r RunReq) { runs = append(runs, r) }})
	text := strings.Repeat("x", translate.MaxInputRunes+1)
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "budget", ShowID: 1, Trigger: "ocr", Text: text, Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Key(0, ui.KeyEnter)
	// Editing an OCR result can fail validation before a translation job starts.
	if _, found := tt.Find("重新框选"); found {
		t.Fatal("oversized manual input offered a new screenshot")
	}
	if len(runs) != 0 || v.composerText != text || !strings.Contains(v.message, "18000") {
		t.Fatal("oversized submission was sent or silently truncated")
	}
	hoverComposerActions(t, tt)
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Type("short")
	tt.Key(0, ui.KeyEnter)
	if len(runs) != 1 || runs[0].Text != "short" {
		t.Fatal("valid submission did not recover")
	}
}
