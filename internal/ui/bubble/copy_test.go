package bubble

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/translate"
)

func TestBubbleCopyAndClose(t *testing.T) {
	// Copying from a result used to require a mouse even with a key window.
	for _, trigger := range []string{"input", "selection", "ocr", TriggerOCRText} {
		t.Run(trigger, func(t *testing.T) {
			cfg := testBubbleConfig()
			var tt *ui.Tester
			var copied string
			var closed int
			reqID := "initial"
			v := newBubbleView(1, cfg, bubbleViewActions{
				run: func(req RunReq) { reqID = req.ReqID },
				close: func(string, int64, int64) bool {
					closed++
					copied = tt.Clipboard()
					return true
				},
			})
			v.applyState(BubbleState{SessionID: "result", Trigger: trigger, ReqID: reqID, Text: "示例", TargetLang: "en", Settings: cfg}, focusComposerOnShow(trigger))
			tt = ui.NewTester(v.render, 480, 640)
			if trigger == TriggerOCRText {
				tt.Key(0, ui.KeyEnter)
				tt.SetClipboard("before")
				tt.Key(ui.Cmd, ui.KeyEnter)
				if tt.Clipboard() != "before" || closed != 0 {
					t.Fatal("submitted OCR copied the draft while waiting for a translation")
				}
			}
			const want = "  Example text\nNext line  "
			v.applyResult(TranslationUpdateMsg{ReqID: reqID, Service: "baidu", Text: "finished first"})
			v.applyResult(TranslationUpdateMsg{ReqID: reqID, Service: "google", Text: want})
			tt.Frame()
			if trigger == "selection" {
				if err := tt.Focus("关闭"); err != nil {
					t.Fatal(err)
				}
			}
			tt.Key(ui.Cmd, ui.KeyEnter)
			if closed != 1 || copied != want {
				t.Fatalf("closed=%d, clipboard at close=%q", closed, copied)
			}
			if issues := slices.Concat(tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites()); len(issues) != 0 {
				t.Fatalf("unexpected UI diagnostics: %v", issues)
			}
		})
	}
}

func TestBubbleCopySkipsUnavailableResults(t *testing.T) {
	// An incomplete stream or a dictionary entry must never win over a translation.
	for name, first := range map[string]TranslationUpdateMsg{
		"streaming":  {Text: "partial", Streaming: true},
		"failed":     {Text: "partial", Err: "失败"},
		"blank":      {Text: "  "},
		"dictionary": {Text: "entry", Dictionary: &translate.DictionaryEntry{Word: "word"}},
		"mdict":      {Text: "entry", MDict: &translate.MDictResult{Hits: []translate.MDictHit{{ID: "entry"}}}},
		"polish":     {Text: "polished", Mode: config.Polish},
		"summary":    {Text: "summary", Mode: config.Summarize},
		"custom":     {Text: "answer", Mode: config.Custom},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testBubbleConfig()
			closed := 0
			v := newBubbleView(1, cfg, bubbleViewActions{
				close: func(string, int64, int64) bool { closed++; return true },
			})
			v.applyState(BubbleState{SessionID: "result", Trigger: "selection", ReqID: "run", Text: "hello", Settings: cfg}, false)
			first.ReqID, first.Service = "run", "google"
			v.applyResult(first)
			tt := ui.NewTester(v.render, 480, 620)
			tt.SetClipboard("before")
			tt.Key(ui.Cmd, ui.KeyEnter)
			if closed != 0 || tt.Clipboard() != "before" || !tt.HasText("暂无可复制的译文") {
				t.Fatalf("unavailable result: closed=%d, clipboard=%q, texts=%v", closed, tt.Clipboard(), tt.Texts())
			}
			v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "baidu", Text: "你好"})
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyEnter)
			if closed != 1 || tt.Clipboard() != "你好" {
				t.Fatalf("fallback: closed=%d, clipboard=%q", closed, tt.Clipboard())
			}
		})
	}
}

func TestBubbleCopyProtectsDraft(t *testing.T) {
	// An editor can still show the previous translation during typing or composition.
	for _, state := range []string{"edited", "composing", "write failure"} {
		t.Run(state, func(t *testing.T) {
			cfg := testBubbleConfig()
			writes := 0
			v := newBubbleView(1, cfg, bubbleViewActions{
				copyText: func(string) error { writes++; return errors.New("unavailable") },
				close:    func(string, int64, int64) bool { t.Fatal("discarded draft"); return false },
			})
			v.applyState(BubbleState{SessionID: "result", Trigger: "input", ReqID: "run", Text: "hello", Settings: cfg}, true)
			v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "google", Text: "你好"})
			tt := ui.NewTester(v.render, 480, 510)
			want := 0
			switch state {
			case "edited":
				tt.Type("!")
			case "composing":
				tt.Compose("han", 3)
			case "write failure":
				want = 1
			}
			tt.Key(ui.Cmd, ui.KeyEnter)
			if writes != want || !tt.Focused("要翻译的原文") {
				t.Fatalf("writes=%d, texts=%v", writes, tt.Texts())
			}
		})
	}
}

func TestBubbleResultReleasesDraftFocus(t *testing.T) {
	// A hidden input bubble used to keep its editor focused for the next selection.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "draft", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 450)
	tt.Type("draft")
	v.applyState(BubbleState{SessionID: "next", Trigger: "selection", Text: "original", Settings: cfg}, false)
	tt.Frame()
	tt.Type("!")
	if tt.Focused("要翻译的原文") || v.composerText.Peek() != "original" {
		t.Fatal("selection inherited draft focus")
	}
}

func TestBubbleCopyRequiresNewKeypress(t *testing.T) {
	// Holding the shortcut while a translation finishes must not silently
	// retry the copy and close the window after the initial warning.
	cfg := testBubbleConfig()
	closed := 0
	v := newBubbleView(1, cfg, bubbleViewActions{
		close: func(string, int64, int64) bool { closed++; return true },
	})
	v.applyState(BubbleState{SessionID: "result", Trigger: "input", ReqID: "run", Text: "hello", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 460)
	tt.SetClipboard("before")
	tt.KeyPress(ui.Cmd, ui.KeyEnter)
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "google", Text: "你好"})
	tt.KeyRepeat(ui.Cmd, ui.KeyEnter)
	tt.KeyRelease(ui.Cmd, ui.KeyEnter)
	if closed != 0 || tt.Clipboard() != "before" {
		t.Fatalf("held shortcut closed=%d, clipboard=%q", closed, tt.Clipboard())
	}
	// A new press uses the current display order, even if it changed mid-run.
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "baidu", Text: "您好"})
	cfg.Services = cfg.Services.Reorder("baidu", "google")
	v.ApplySettings(cfg)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEnter)
	if closed != 1 || tt.Clipboard() != "您好" {
		t.Fatalf("new press closed=%d, clipboard=%q", closed, tt.Clipboard())
	}
}

func TestBubbleCopyDoesNotCloseReopenedPanel(t *testing.T) {
	// A clipboard callback can hand the panel to a new presentation before
	// the old copy handler returns. Only the original presentation may close.
	cfg := testBubbleConfig()
	var v *bubbleView
	var copied string
	v = newBubbleView(1, cfg, bubbleViewActions{
		copyText: func(text string) error {
			copied = text
			v.onPresented(BubblePresentedMsg{SessionID: "draft", ShowID: 2, Focus: true})
			return nil
		},
		close: func(string, int64, int64) bool { t.Fatal("closed reopened panel"); return false },
	})
	v.applyState(BubbleState{SessionID: "draft", ShowID: 1, Trigger: "input", ReqID: "run", Text: "hello", Settings: cfg}, true)
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "google", Text: "你好"})
	tt := ui.NewTester(v.render, 480, 460)
	tt.Key(ui.Cmd, ui.KeyEnter)
	if copied != "你好" || !tt.Focused("要翻译的原文") {
		t.Fatalf("copied=%q, lost reopened input", copied)
	}
}
