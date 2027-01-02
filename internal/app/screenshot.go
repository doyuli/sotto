package app

import (
	"context"
	"errors"
	"image"
	"log"
	"strings"

	"github.com/egoist/mygo"

	"sotto/internal/capture"
	"sotto/internal/ocr"
	"sotto/internal/platform"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/snip"
)

func finishCapture(task snip.Task) *entryTask {
	entry, _ := task.(*entryTask)
	if entry != nil {
		entry.capturing.Store(false)
	}
	return entry
}

func (a *application) showScreenshotFailure(task snip.Task, status bubble.TaskStatus) {
	entry := finishCapture(task)
	if entry == nil {
		return
	}
	if entry.action == "screenshot" || entry.action == "imageTranslate" {
		if entry.Valid() {
			a.imageStatus(status.Message)
		}
		return
	}
	if entry.minimal {
		a.showMinimalEntryError(entry, entry.source(), status.Message)
		return
	}
	anchor := &bubble.Anchor{Source: entry.source(), Cursor: entry.cursor}
	status.FocusSource = entry.focusSource
	a.bubbles.ShowTask(a.settings(), entry.action, "", anchor, status, entry.Valid, entry.Cancel)
}

func (a *application) snipFailed(task snip.Task, err error) {
	log.Printf("capture: %v", err)
	go a.showScreenshotFailure(task, snapshotFailureStatus(err))
}

func snapshotFailureStatus(err error) bubble.TaskStatus {
	if message := platform.PermissionMessage(err); message != "" {
		return bubble.TaskStatus{Phase: "error", Message: message}
	}
	if errors.Is(err, capture.ErrLimit) {
		return bubble.TaskStatus{Phase: "error", Message: "屏幕截图过大，请降低显示分辨率或减少启用的显示器后重试"}
	}
	return bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: "截屏失败，请重试"}
}

func screenshotAnchor(shot *snip.Capture) *bubble.Anchor {
	return &bubble.Anchor{
		Source: shot.Region,
		Cursor: mygo.Screen.CursorScreenPoint(),
	}
}

// snipDone dispatches the selected output after the overlays close.
func (a *application) snipDone(shot *snip.Capture) {
	entry := finishCapture(shot.Task)
	if entry == nil {
		shot.OCR.Cancel()
		return
	}
	trigger := entry.action
	switch shot.Action {
	case "":
	case "ocr", bubble.TriggerOCRText:
		if !entry.Valid() {
			return
		}
		trigger = shot.Action
		shot.OCR = a.screenshotEngine(entry.ocr)
	case "bubble":
		a.openImageBubble(entry, shot)
		return
	case "textFallback":
		a.imageTextFallback(entry, shot)
		return
	default:
		a.finishImage(shot)
		return
	}
	if entry.minimal {
		ctx, ok := a.beginMinimalJob(entry)
		if !ok {
			shot.OCR.Cancel()
			return
		}
		go a.runMinimalTask(ctx, entry, shot.Region, func(ctx context.Context, progress func(string)) translate.Result {
			return a.minimalScreenshot(ctx, shot, progress)
		})
		return
	}
	anchor := screenshotAnchor(shot)
	autoTranslate := trigger == "ocr"
	go func() {
		defer shot.OCR.Cancel()
		img, err := shot.Grab()
		if !entry.Valid() {
			return
		}
		status := bubble.TaskStatus{Phase: "recognizing"}
		if err != nil {
			status = bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: capture.UserMessage(err)}
			log.Printf("capture: %v", err)
		}
		status.FocusSource = entry.focusSource
		shown := a.bubbles.ShowTask(a.settings(), trigger, "", anchor, status, entry.Valid, entry.Cancel)
		if shown.Win == nil || err != nil || !entry.Valid() {
			return
		}
		text, status := recognizeScreenshot(entry.Context(), img, shot.OCR, autoTranslate)
		if !entry.Valid() {
			return
		}
		if !a.bubbles.CompleteCapture(a.settings(), shown, text, status) {
			return
		}
		if autoTranslate && text != "" && entry.Valid() {
			a.runTranslation(shown.Win, bubble.RunReq{ReqID: shown.ReqID, SessionID: shown.ReqID, Revision: 0, Text: text})
		}
	}()
}

func recognizeScreenshot(ctx context.Context, img image.Image, engine *ocr.Screenshot, autoTranslate bool) (string, bubble.TaskStatus) {
	ctx, cancel := context.WithTimeout(ctx, engine.Timeout())
	defer cancel()
	result, err := engine.Recognize(ctx, img)
	if err != nil {
		if ctx.Err() != context.Canceled {
			log.Printf("ocr: %v", err)
		}
		message, retry := ocr.FailureFeedback(err)
		status := bubble.TaskStatus{Phase: "error", Message: message}
		if retry {
			status.Phase = bubble.PhaseScreenshotRetry
		}
		return "", status
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: "未识别到文字，请框选包含文字的区域"}
	}
	// Drafts keep all recognized text for copying. Submission validates the edited text.
	if autoTranslate && translate.ValidateInput(result.Text) != nil {
		return "", bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: "识别文字过长，请缩小框选范围后重试"}
	}
	return result.Text, bubble.TaskStatus{}
}
