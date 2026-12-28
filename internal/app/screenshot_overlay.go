package app

import (
	"cmp"
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"sync"
	"time"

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

const overlayIndexedInstruction = "每行均以 [编号] 开头，严格保留相同 [编号] 并逐行一一对应输出译文，不要合并、拆分或遗漏行。"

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

		ocrStart := time.Now()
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
		ocrElapsed := time.Since(ocrStart).Round(time.Millisecond)
		session.SetRecognized(regions)

		// Pass empty target on the initial run so defaultTarget can auto-flip
		// away from the detected dominant script, matching bubble behavior.
		res, err := a.translateOverlayImage(session.Context(), img, regions, "auto", "", session.UpdateProgress)
		if session.Context().Err() != nil {
			return
		}
		if err != nil {
			session.Complete(imgoverlay.Result{}, usermessage.Text(err))
			return
		}
		log.Printf("imgoverlay: ocr=%s regions=%d target=%s", ocrElapsed, len(regions), res.TargetLang)
		session.Complete(res, "")
	}()
}

func (a *application) translateOverlayImage(ctx context.Context, original image.Image, regions []imgtrans.Region, sourceLang, targetLang string, progress func(imgoverlay.Result)) (imgoverlay.Result, error) {
	if err := ctx.Err(); err != nil {
		return imgoverlay.Result{}, err
	}
	started := time.Now()
	cfg := a.settings()
	joined := imgtrans.JoinedSource(regions)
	if strings.TrimSpace(joined) == "" {
		return imgoverlay.Result{}, usermessage.New("未识别到文字，请框选包含文字的区域")
	}

	_, dominant := langdetect.Detect(joined)
	srcLang := cmp.Or(sourceLang, "auto")
	resolvedTarget := resolveTarget(dominant, targetLang, cfg.Translation.TargetLanguage)

	// Resolve provider, credentials, and gateway once for the entire image.
	probeReq := translate.Request{
		Original:        joined,
		Text:            joined,
		SourceLang:      srcLang,
		TargetLang:      resolvedTarget,
		TranslationOnly: true,
	}
	prepared := minimalRequest{request: probeReq, settings: cfg}
	if err := a.pickMinimalProvider(ctx, &prepared); err != nil {
		return imgoverlay.Result{}, usermessage.New(translate.UserMessage(err))
	}
	if prepared.instance == nil {
		return imgoverlay.Result{}, usermessage.New("请在「设置 → 翻译服务」中启用至少一个自动执行的翻译服务")
	}

	var providerMu sync.Mutex
	serviceID := prepared.instance.ID
	indexed := config.SupportsTranslationInstructions(serviceID)
	concurrency := 4
	maxBatchLines := 8
	if serviceID == "baidu" {
		// Baidu enforces a strict 1 QPS rate limit.
		concurrency = 1
		maxBatchLines = 24
	} else if !indexed {
		// Fast machine translators handle larger batches cleanly in one request.
		maxBatchLines = 18
		concurrency = 3
	}

	var renderMu sync.Mutex
	var lastRender time.Time
	const progressInterval = 150 * time.Millisecond

	opts := imgtrans.TranslateOptions{
		Indexed:        indexed,
		MaxConcurrency: concurrency,
		MaxBatchLines:  maxBatchLines,
		MaxBatchRunes:  900,
	}
	if progress != nil {
		opts.OnProgress = func(partial []imgtrans.Region, det, tgt string) {
			renderMu.Lock()
			if !lastRender.IsZero() && time.Since(lastRender) < progressInterval {
				renderMu.Unlock()
				return
			}
			lastRender = time.Now()
			renderMu.Unlock()

			if ctx.Err() != nil {
				return
			}
			if det == "" {
				det = fallbackDetectedLang(dominant)
			}
			img := imgtrans.Render(original, partial)
			progress(imgoverlay.Result{
				Image:        img,
				Bitmap:       ui.NewBitmap(img),
				Regions:      partial,
				DetectedLang: det,
				TargetLang:   resolvedTarget,
			})
		}
	}

	translated, detected, _, err := imgtrans.TranslateRegions(ctx, regions, opts, func(ctx context.Context, batch string, emit func(string)) (imgtrans.TranslateResult, error) {
		res, usedID, err := a.runOverlayBatch(ctx, &providerMu, &prepared, batch, srcLang, resolvedTarget, indexed && strings.Contains(batch, "\n"), emit)
		if err != nil {
			return imgtrans.TranslateResult{}, err
		}
		providerMu.Lock()
		serviceID = usedID
		providerMu.Unlock()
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

	translateElapsed := time.Since(started).Round(time.Millisecond)
	if detected == "" {
		detected = fallbackDetectedLang(dominant)
	}
	renderStart := time.Now()
	rendered := imgtrans.Render(original, translated)
	bitmap := ui.NewBitmap(rendered)
	renderElapsed := time.Since(renderStart).Round(time.Millisecond)
	log.Printf("imgoverlay: service=%s indexed=%t translate=%s render=%s regions=%d", serviceID, indexed, translateElapsed, renderElapsed, len(translated))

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

func (a *application) runOverlayBatch(ctx context.Context, mu *sync.Mutex, prepared *minimalRequest, text, sourceLang, targetLang string, indexed bool, emit func(string)) (translate.Result, string, error) {
	if err := translate.ValidateInput(text); err != nil {
		return translate.Result{}, "", usermessage.New(translate.UserMessage(err))
	}
	req := translate.Request{
		Original:        text,
		Text:            text,
		SourceLang:      sourceLang,
		TargetLang:      targetLang,
		TranslationOnly: true,
	}

	for {
		mu.Lock()
		inst := prepared.instance
		settings := prepared.settings
		creds := prepared.credentials
		mu.Unlock()

		if inst == nil {
			return translate.Result{}, "", usermessage.New("请在「设置 → 翻译服务」中启用至少一个自动执行的翻译服务")
		}
		usedID := inst.ID
		runSettings := settings
		if indexed && config.SupportsTranslationInstructions(usedID) {
			runSettings = withOverlayInstruction(settings, usedID)
		}

		var final translate.Result
		var partial string
		inst.Run(ctx, runSettings, creds, req, func(res translate.Result) {
			if res.Streaming {
				if res.Text != partial && strings.TrimSpace(res.Text) != "" {
					partial = res.Text
					if emit != nil {
						emit(partial)
					}
				}
				return
			}
			final = res
		})
		if !final.UnsupportedDirection || ctx.Err() != nil {
			if ctx.Err() != nil {
				return translate.Result{}, "", ctx.Err()
			}
			if final.Err != "" {
				return translate.Result{}, "", errors.New(final.Err)
			}
			final.Text = strings.TrimSpace(final.Text)
			if final.Text == "" {
				final.Text = strings.TrimSpace(partial)
			}
			if final.Text == "" {
				return translate.Result{}, "", usermessage.New("翻译服务未返回译文，请重试")
			}
			return final, usedID, nil
		}

		mu.Lock()
		if prepared.instance != nil && prepared.instance.ID == usedID {
			prepared.tried[usedID] = service.ErrUnsupportedDirection
			if err := a.pickMinimalProvider(ctx, prepared); err != nil {
				mu.Unlock()
				return translate.Result{}, "", usermessage.New(translate.UserMessage(err))
			}
		}
		mu.Unlock()
	}
}

func withOverlayInstruction(cfg config.Settings, id string) config.Settings {
	next := cfg.Clone()
	item := next.Services.Find(id)
	if item == nil {
		return next
	}
	base := next.TranslationInstructionsFor(id)
	if base == "" {
		item.Prompt.Translate = overlayIndexedInstruction
	} else {
		item.Prompt.Translate = base + "\n" + overlayIndexedInstruction
	}
	return next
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
