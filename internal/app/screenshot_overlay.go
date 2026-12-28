package app

import (
	"cmp"
	"context"
	"errors"
	"image"
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/capture"
	"sotto/internal/config"
	"sotto/internal/imgtrans"
	"sotto/internal/langdetect"
	"sotto/internal/languages"
	"sotto/internal/ocr"
	"sotto/internal/service"
	"sotto/internal/translate"
	"sotto/internal/ui/imgoverlay"
	"sotto/internal/ui/snip"
	"sotto/internal/usermessage"
)

func (a *application) startScreenshotOverlay(entry *entryTask, shot *snip.Capture) {
	go func() {
		defer shot.OCR.Cancel()
		img, err := shot.Grab()
		if !entry.Valid() {
			return
		}
		if err != nil {
			log.Printf("capture: %v", err)
			a.imageStatus(capture.UserMessage(err))
			return
		}

		origBitmap := ui.NewBitmap(img)
		defaultTarget := a.settings().Translation.TargetLanguage
		var session *imgoverlay.Session
		mygo.RunOnMain(func() {
			if !entry.Valid() || a.isQuitting() {
				return
			}
			session = a.imgOverlays.Show(img, origBitmap, shot.Region, defaultTarget, entry.workspace)
		})
		if session == nil {
			return
		}

		ocrCtx, cancel := context.WithTimeout(session.Context(), shot.OCR.Timeout())
		recognized, err := shot.OCR.Recognize(ocrCtx, img)
		cancel()
		if session.Context().Err() != nil {
			return
		}
		if err != nil {
			log.Printf("ocr: %v", err)
			message, _ := ocr.FailureFeedback(err)
			session.Fail(message)
			return
		}

		regions := imgtrans.ExtractRegions(img, recognized)
		if len(regions) == 0 {
			session.Fail("未识别到文字，请框选包含文字的区域")
			return
		}
		session.SetRecognized(regions)

		// Pass empty target on the initial run so defaultTarget can auto-flip
		// away from the detected dominant script, matching bubble behavior.
		res, err := a.translateOverlayImage(session.Context(), img, regions, "auto", "")
		if session.Context().Err() != nil {
			return
		}
		if err != nil {
			session.Complete(imgoverlay.Result{}, usermessage.Text(err))
			return
		}
		session.Complete(res, "")
	}()
}

func (a *application) translateOverlayImage(ctx context.Context, original image.Image, regions []imgtrans.Region, sourceLang, targetLang string) (imgoverlay.Result, error) {
	if err := ctx.Err(); err != nil {
		return imgoverlay.Result{}, err
	}
	cfg := a.settings()
	joined := imgtrans.JoinedSource(regions)
	if strings.TrimSpace(joined) == "" {
		return imgoverlay.Result{}, usermessage.New("未识别到文字，请框选包含文字的区域")
	}

	_, dominant := langdetect.Detect(joined)
	srcLang := cmp.Or(sourceLang, "auto")
	resolvedTarget := resolveTarget(dominant, targetLang, cfg.Translation.TargetLanguage)

	var serviceID string
	translated, detected, _, err := imgtrans.TranslateRegions(ctx, regions, func(ctx context.Context, batch string) (imgtrans.TranslateResult, error) {
		res, usedService, err := a.translateOverlayBatch(ctx, batch, srcLang, resolvedTarget)
		if err != nil {
			return imgtrans.TranslateResult{}, err
		}
		if serviceID == "" {
			serviceID = usedService
		}
		return imgtrans.TranslateResult{
			Text:         res.Text,
			DetectedLang: res.DetectedLang,
			TargetLang:   resolvedTarget,
		}, nil
	})
	if err != nil {
		return imgoverlay.Result{}, err
	}
	if ctx.Err() != nil {
		return imgoverlay.Result{}, ctx.Err()
	}

	if detected == "" {
		detected = fallbackDetectedLang(dominant)
	}
	rendered := imgtrans.Render(original, translated)
	bitmap := ui.NewBitmap(rendered)

	if serviceID != "" {
		a.recordOverlayHistory(ctx, cfg, joined, imgtrans.JoinedTranslation(translated), srcLang, resolvedTarget, serviceID, detected)
	}

	return imgoverlay.Result{
		Image:        rendered,
		Bitmap:       bitmap,
		Regions:      translated,
		DetectedLang: detected,
		TargetLang:   resolvedTarget,
	}, nil
}

func (a *application) translateOverlayBatch(ctx context.Context, text, sourceLang, targetLang string) (translate.Result, string, error) {
	cfg := a.settings()
	req := translate.Request{
		Original:        text,
		Text:            text,
		SourceLang:      sourceLang,
		TargetLang:      targetLang,
		TranslationOnly: true,
	}
	if err := translate.ValidateInput(text); err != nil {
		return translate.Result{}, "", usermessage.New(translate.UserMessage(err))
	}
	prepared := minimalRequest{request: req, settings: cfg}
	if err := a.pickMinimalProvider(ctx, &prepared); err != nil {
		return translate.Result{}, "", usermessage.New(translate.UserMessage(err))
	}

	var final translate.Result
	var usedID string
	for {
		if prepared.instance == nil {
			return translate.Result{}, "", usermessage.New("请在「设置 → 翻译服务」中启用至少一个自动执行的翻译服务")
		}
		usedID = prepared.instance.ID
		var partial string
		prepared.instance.Run(ctx, prepared.settings, prepared.credentials, prepared.request, func(res translate.Result) {
			if res.Streaming {
				if strings.TrimSpace(res.Text) != "" {
					partial = res.Text
				}
				return
			}
			final = res
		})
		if !final.UnsupportedDirection || ctx.Err() != nil {
			break
		}
		prepared.tried[prepared.instance.ID] = service.ErrUnsupportedDirection
		final = translate.Result{}
		if err := a.pickMinimalProvider(ctx, &prepared); err != nil {
			return translate.Result{}, "", usermessage.New(translate.UserMessage(err))
		}
		if partial != "" {
			partial = ""
		}
	}
	if ctx.Err() != nil {
		return translate.Result{}, "", ctx.Err()
	}
	if final.Err != "" {
		return translate.Result{}, "", errors.New(final.Err)
	}
	final.Text = strings.TrimSpace(final.Text)
	if final.Text == "" {
		return translate.Result{}, "", usermessage.New("翻译服务未返回译文，请重试")
	}
	return final, usedID, nil
}

func (a *application) recordOverlayHistory(ctx context.Context, cfg config.Settings, source, translated, sourceLang, targetLang, serviceID, detected string) {
	if a.history == nil || strings.TrimSpace(source) == "" || strings.TrimSpace(translated) == "" {
		return
	}
	req := translate.Request{
		Original:        source,
		Text:            source,
		SourceLang:      sourceLang,
		TargetLang:      targetLang,
		TranslationOnly: true,
	}
	record := a.beginHistory(req, cfg.Services)
	if record == nil {
		return
	}
	res := translate.Result{
		Service:      serviceID,
		Mode:         cfg.Services.PromptFor(serviceID).Mode,
		Text:         translated,
		DetectedLang: detected,
	}
	go func() {
		defer record.Done()
		a.recordTranslation(context.WithoutCancel(ctx), record, res)
	}()
}

func fallbackDetectedLang(dominant string) string {
	switch dominant {
	case "zh":
		return "zh-HANS"
	case "latin":
		return "en"
	default:
		if languages.Valid(dominant) {
			return dominant
		}
		return ""
	}
}
