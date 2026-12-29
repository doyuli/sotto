package app

import (
	"context"
	"image"
	"strings"

	"sotto/internal/config"
	"sotto/internal/imgtrans"
	"sotto/internal/ocr"
	"sotto/internal/service"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/snip"
	"sotto/internal/usermessage"
)

func (a *application) recognizeImage(ctx context.Context, task snip.Task, img image.Image) (snip.Recognition, error) {
	entry, ok := task.(*entryTask)
	if !ok || !entry.Valid() {
		return snip.Recognition{}, context.Canceled
	}
	engine := a.screenshotEngine(entry.ocr)
	defer engine.Cancel()
	ctx, cancel := context.WithTimeout(ctx, engine.Timeout())
	defer cancel()
	result, err := engine.Recognize(ctx, img)
	if err != nil {
		msg, _ := ocr.FailureFeedback(err)
		return snip.Recognition{}, usermessage.New(msg)
	}
	return imageRecognition(img, result, a.settings())
}

func imageRecognition(img image.Image, result ocr.Text, cfg config.Settings) (snip.Recognition, error) {
	if strings.TrimSpace(result.Text) == "" {
		return snip.Recognition{}, usermessage.New("未识别到文字，请重新框选")
	}
	if err := translate.ValidateInput(result.Text); err != nil {
		return snip.Recognition{}, usermessage.New(translate.UserMessage(err))
	}
	regions := imgtrans.ExtractRegions(img, result)
	found := snip.Recognition{Regions: regions, Text: result.Text}
	if len(regions) > 0 {
		// Keep OCR's full transcript for original copy and the bubble. Only
		// positioned text participates in image translation and auto-direction.
		if req, err := prepareTranslationRequest(imgtrans.JoinedSource(regions), "", "", cfg); err == nil {
			found.Target = req.TargetLang
		}
	}
	return found, nil
}

func (a *application) imageTextFallback(entry *entryTask, shot *snip.Capture) {
	ctx, ok := a.beginOverlayJob(entry)
	if !ok {
		return
	}
	a.overlays.ShowStatus("未识别到文字位置，已切换为纯译文")
	go a.runMinimalTask(ctx, entry, shot.Region, func(ctx context.Context, progress func(string)) translate.Result {
		return a.translateMinimalLanguages(ctx, shot.Text, shot.SourceLang, shot.TargetLang, progress)
	})
}

func (a *application) openImageBubble(task *entryTask, shot *snip.Capture) {
	if !task.Valid() || a.isQuitting() {
		return
	}
	cfg := a.settings()
	if shot.TargetLang != "" {
		cfg.Translation.TargetLanguage = shot.TargetLang
	}
	anchor := &bubble.Anchor{X: shot.Region.X, Y: shot.Region.Y + shot.Region.Height}
	go func() {
		shown := a.bubbles.ShowTask(cfg, "ocr", shot.Text, anchor, bubble.TaskStatus{KeepSourceFocus: true}, task.Valid, task.Cancel)
		if shown.Win != nil && task.Valid() {
			a.runTranslation(shown.Win, bubble.RunReq{ReqID: shown.ReqID, SessionID: shown.ReqID, Text: shot.Text, SourceLang: shot.SourceLang, TargetLang: shot.TargetLang})
		}
	}()
}

const imageInstructions = "每行以 [编号] 开头，请保留编号并逐行输出对应译文，不要合并、拆分或遗漏行。"

func (a *application) runImageTranslation(ctx context.Context, regions []imgtrans.Region, source, target string, publish func([]imgtrans.Region)) error {
	prepared, err := a.prepareMinimalLanguages(ctx, imgtrans.JoinedSource(regions), source, target)
	if err != nil {
		return usermessage.New(translate.UserMessage(err))
	}
	record := prepared.history
	defer record.Done()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if prepared.instance == nil {
			return usermessage.New("请在翻译服务设置中启用自动执行的翻译服务")
		}
		id := prepared.instance.ID
		indexed := config.SupportsTranslationInstructions(id)
		numbered := prepared.settings
		if indexed {
			numbered = numbered.Clone()
			item := numbered.Services.Find(id)
			item.Prompt.Translate = strings.TrimSpace(numbered.TranslationInstructionsFor(id) + "\n" + imageInstructions)
		}
		// Switch providers only before the first accepted batch. Mixing two
		// accounts would make both attribution and alignment unreliable.
		accepted, unsupported := false, false
		run := func(text string, stream func(string)) (string, error) {
			part := prepared.request
			part.Text, part.Original = text, text
			settings := prepared.settings
			if indexed && strings.Contains(text, "\n") {
				settings = numbered
			}
			var final translate.Result
			prepared.instance.Run(ctx, settings, prepared.credentials, part, func(r translate.Result) {
				if r.Streaming {
					stream(r.Text)
				} else {
					final = r
				}
			})
			if err := ctx.Err(); err != nil {
				return "", err
			}
			unsupported = final.UnsupportedDirection
			if final.Err != "" {
				return "", usermessage.New(final.Err)
			}
			if strings.TrimSpace(final.Text) == "" {
				return "", usermessage.New("翻译服务未返回译文，请重试")
			}
			accepted = true
			return final.Text, nil
		}
		result, err := imgtrans.Translate(ctx, regions, indexed, run, publish)
		if unsupported && !accepted && ctx.Err() == nil {
			prepared.tried[id] = service.ErrUnsupportedDirection
			if err := a.pickMinimalProvider(ctx, &prepared); err != nil {
				return usermessage.New(translate.UserMessage(err))
			}
			continue
		}
		if err == nil && record != nil {
			a.recordTranslation(ctx, record, translate.Result{Service: id, Mode: config.Translate, Text: imgtrans.JoinedTranslation(result)})
		}
		return err
	}
}
