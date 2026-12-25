package app

import (
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"time"

	"sotto/internal/capture"
	"sotto/internal/ocr"
	"sotto/internal/platform"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/snip"
)

func screenshotTrigger(task snip.Task) string {
	if entry, ok := task.(*entryTask); ok && entry.action == bubble.TriggerOCRText {
		return bubble.TriggerOCRText
	}
	return "ocr"
}

func finishCapture(task snip.Task) *entryTask {
	entry, _ := task.(*entryTask)
	if entry != nil {
		entry.capturing.Store(false)
	}
	return entry
}

func (a *application) showScreenshotFailure(task snip.Task, status bubble.TaskStatus) {
	entry := finishCapture(task)
	if entry != nil && entry.action == "screenshot" {
		if entry.Valid() {
			a.imageStatus(status.Message)
		}
		return
	}
	if entry != nil && entry.minimal {
		a.showMinimalEntryError(entry, entry.source(), status.Message)
		return
	}
	a.bubbles.ShowTask(a.settings(), screenshotTrigger(task), "", nil, status, task.Valid, task.Cancel)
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

// snipDone dispatches the selected output after the overlays close.
func (a *application) snipDone(shot *snip.Capture) {
	task := shot.Task
	entry := finishCapture(task)
	trigger := screenshotTrigger(task)
	if shot.Action != "" {
		if shot.Action != "ocr" && shot.Action != bubble.TriggerOCRText {
			a.finishImage(shot)
			return
		}
		if entry == nil || !entry.Valid() {
			return
		}
		trigger = shot.Action
		shot.OCR = a.screenshotEngine(entry.ocr)
	}
	if entry != nil && entry.minimal {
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
	anchor := &bubble.Anchor{X: shot.Region.X, Y: shot.Region.Y + shot.Region.Height}
	translateText := trigger != bubble.TriggerOCRText
	go func() {
		defer shot.OCR.Cancel()
		img, err := shot.Grab()
		if !task.Valid() {
			return
		}
		status := bubble.TaskStatus{Phase: "recognizing"}
		if err != nil {
			status = bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: capture.UserMessage(err)}
			log.Printf("capture: %v", err)
		}
		status.Focus = !translateText
		shown := a.bubbles.ShowTask(a.settings(), trigger, "", anchor, status, task.Valid, task.Cancel)
		if shown.Win == nil || err != nil || !task.Valid() {
			return
		}
		text, status := recognizeScreenshot(task.Context(), img, shot.OCR, translateText)
		if !task.Valid() {
			return
		}
		if !a.bubbles.CompleteCapture(a.settings(), shown, text, status) {
			return
		}
		if translateText && text != "" && task.Valid() {
			a.runTranslation(shown.Win, bubble.RunReq{ReqID: shown.ReqID, SessionID: shown.ReqID, Revision: 0, Source: "ocr", Text: text})
		}
	}()
}

func recognizeScreenshot(ctx context.Context, img image.Image, engine *ocr.Screenshot, translateText bool) (string, bubble.TaskStatus) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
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
	if translateText && translate.ValidateInput(result.Text) != nil {
		return "", bubble.TaskStatus{Phase: bubble.PhaseScreenshotRetry, Message: "识别文字过长，请缩小框选范围后重试"}
	}
	return result.Text, bubble.TaskStatus{}
}
