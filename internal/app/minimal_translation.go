package app

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/capture"
	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/keys"
	"sotto/internal/platform"
	"sotto/internal/selection"
	"sotto/internal/translate"
	"sotto/internal/ui/overlay"
	"sotto/internal/ui/snip"
)

const minimalLoadingDelay = 300 * time.Millisecond

type minimalJob struct {
	ctx       context.Context
	cancel    context.CancelFunc
	workspace uint64
	result    *overlay.Result
}

type minimalRunner func(context.Context, func(string)) translate.Result

// The worker waits for the UI to retire the loading window before it can paste.
func (a *application) runMinimalTask(ctx context.Context, task *entryTask, bounds mygo.Rectangle, run minimalRunner) string {
	id := task.id
	source := task.overlaySource(bounds)
	progress := func(text string) {
		mygo.RunOnMain(func() {
			job := a.minimalJobs[id]
			if job == nil || job.ctx != ctx || !a.canPresentMinimalJob(job) {
				return
			}
			if job.result == nil {
				job.result = a.overlays.ShowPending(source, text, func() { a.finishMinimalJob(id) })
			} else if text != "" {
				job.result.Progress(text)
			}
		})
	}
	complete := func(result translate.Result) bool {
		accepted := false
		mygo.RunOnMain(func() {
			job := a.minimalJobs[id]
			if job == nil || job.ctx != ctx {
				return
			}
			accepted = a.finishMinimalJob(id)
			switch {
			case !accepted || result.Text == "" && result.Err == "":
				if job.result != nil {
					job.result.Close()
				}
			case job.result != nil:
				job.result.Complete(result.Text, result.Err)
			default:
				a.overlays.Show(source, result.Text, result.Err)
			}
		})
		return accepted
	}
	return task.runMinimalJob(ctx, run, progress, complete)
}

// Only an accepted replacement returns text to the editor. The loading timer
// covers translation, never the paste or its clipboard restoration grace period.
func (t *entryTask) runMinimalJob(ctx context.Context, run minimalRunner, progress func(string), complete func(translate.Result) bool) string {
	timer := time.AfterFunc(minimalLoadingDelay, func() {
		if ctx.Err() == nil {
			progress("")
		}
	})
	replace := t.action == "translateReplace"
	result := run(ctx, func(text string) {
		if !replace && ctx.Err() == nil {
			timer.Stop()
			progress(text)
		}
	})
	timer.Stop()
	if !replace {
		complete(result)
		return ""
	}
	// Interrupted streams can carry partial text. Show only the error.
	if complete(translate.Result{Err: result.Err}) && result.Err == "" {
		return result.Text
	}
	return ""
}

// Acquisition is exclusive. Once it hands off its input on the main thread,
// OCR and translation can outlive that entry without canceling other results.
func (a *application) beginMinimalJob(task *entryTask) (context.Context, bool) {
	if !task.Valid() || !task.minimal || a.isQuitting() {
		return nil, false
	}
	if _, exists := a.minimalJobs[task.id]; exists {
		return nil, false
	}
	if a.minimalJobs == nil {
		a.minimalJobs = make(map[int64]*minimalJob)
	}
	parent := context.Background()
	if task.action == "translateReplace" {
		// A new entry must revoke a pending edit even with auto-hide off.
		parent = task.Context()
	}
	ctx, cancel := context.WithCancel(parent)
	a.minimalJobs[task.id] = &minimalJob{ctx: ctx, cancel: cancel, workspace: task.workspace}
	return ctx, true
}

func (a *application) finishMinimalJob(id int64) bool {
	job, pending := a.minimalJobs[id]
	if !pending {
		return false
	}
	delete(a.minimalJobs, id)
	defer job.cancel()
	return a.canPresentMinimalJob(job)
}

func (a *application) canPresentMinimalJob(job *minimalJob) bool {
	return job.ctx.Err() == nil && job.workspace == platform.WorkspaceGeneration() && !a.isQuitting()
}

func (a *application) stopMinimalJobs() {
	for _, job := range a.minimalJobs {
		job.cancel()
	}
	clear(a.minimalJobs)
	a.overlays.Close()
}

func (a *application) cancelStaleMinimalJobs() {
	workspace := platform.WorkspaceGeneration()
	for id, job := range a.minimalJobs {
		if job.workspace != workspace {
			job.cancel()
			delete(a.minimalJobs, id)
		}
	}
	a.overlays.CloseStale(workspace)
}

func (a *application) showMinimalEntryError(task *entryTask, bounds mygo.Rectangle, message string) {
	mygo.RunOnMain(func() {
		if task.Valid() && !a.isQuitting() {
			a.overlays.Show(task.overlaySource(bounds), "", message)
		}
	})
}

func (t *entryTask) overlaySource(bounds mygo.Rectangle) overlay.Source {
	source := overlay.Source{EntryID: t.id, Bounds: bounds, Workspace: t.workspace}
	if t.action == "translateReplace" {
		// Only failures leave a result visible after a replacement attempt.
		source.DismissAfter = 2 * time.Second
	}
	return source
}

func (a *application) minimalScreenshot(ctx context.Context, shot *snip.Capture, progress func(string)) translate.Result {
	defer shot.OCR.Cancel()
	img, err := shot.Crop(ctx)
	if err != nil {
		log.Printf("capture: %v", err)
		return translate.Result{Err: capture.UserMessage(err)}
	}
	text, status := recognizeScreenshot(ctx, img, shot.OCR, true)
	if text == "" {
		return translate.Result{Err: status.Message}
	}
	return a.minimalTranslation(ctx, text, progress)
}

func (a *application) replaceTranslation(task *entryTask, source mygo.Rectangle, target *selection.Replacement, original, translated string) {
	err := task.applyTranslation(original, translated, func(ctx context.Context, text string) error {
		if target == nil {
			return selection.ErrPasteUnavailable
		}
		return target.Apply(ctx, text, a.settings().Selection.ProtectClipboard)
	})
	if err == nil || !task.Valid() {
		return
	}
	log.Printf("replace selection: %v", err)
	if message := selection.AutomaticReplacementMessage(err); message != "" {
		mygo.RunOnMain(func() {
			if task.Valid() && !a.isQuitting() {
				a.overlays.ShowUnapplied(task.overlaySource(source), translated, message)
			}
		})
	}
}

// The visual job has ended. The entry still owns the edit until the next shortcut.
func (t *entryTask) applyTranslation(original, translated string, apply func(context.Context, string) error) error {
	if translated == "" || !t.Valid() {
		return nil
	}
	if t.writeValid != nil && !t.writeValid() {
		return selection.ErrSourceChanged
	}
	// Keep the original BOM, indentation and trailing line breaks.
	body := strings.TrimSpace(strings.TrimPrefix(original, "\ufeff"))
	return apply(t.Context(), strings.Replace(original, body, translated, 1))
}

func (a *application) minimalTranslation(ctx context.Context, text string, progress func(string)) translate.Result {
	prepared, err := a.prepareMinimalRequest(ctx, text)
	record := prepared.history
	if ctx.Err() != nil {
		record.Done()
		return translate.Result{}
	}
	if err != nil {
		return translate.Result{Err: translate.UserMessage(err)}
	}
	if prepared.instance == nil {
		record.Done()
		return translate.Result{Err: "请在「设置 → 翻译服务」中启用至少一个自动执行的翻译服务"}
	}
	var final translate.Result
	var partial string
	prepared.instance.Run(ctx, prepared.settings, prepared.credentials, prepared.request, func(result translate.Result) {
		if result.Streaming {
			if result.Text != partial && strings.TrimSpace(result.Text) != "" {
				partial = result.Text
				progress(partial)
			}
			return
		}
		final = result
	})
	if ctx.Err() != nil {
		record.Done()
		return translate.Result{}
	}
	final.Text = strings.TrimSpace(final.Text)
	if final.Text == "" {
		final.Text = strings.TrimSpace(partial)
		if final.Err == "" {
			final.Err = "翻译服务未返回完整译文，请重试"
		}
	}
	if record != nil {
		// Completing the visual job cancels its context after accepting the result.
		// That must not cancel the independent write of an already complete result.
		go func() {
			defer record.Done()
			a.recordTranslation(context.WithoutCancel(ctx), record, final)
		}()
	}
	return final
}

type minimalRequest struct {
	request     translate.Request
	settings    config.Settings
	credentials keys.Snapshot
	instance    *translate.Instance
	history     *history.Request
}

func (a *application) prepareMinimalRequest(ctx context.Context, text string) (_ minimalRequest, err error) {
	cfg := a.settings()
	if err := ctx.Err(); err != nil {
		return minimalRequest{}, err
	}
	request, err := prepareTranslationRequest(text, "", "", cfg)
	if err != nil {
		return minimalRequest{}, err
	}
	request.TranslationOnly = true
	// Snapshot recording before a keyring read can delay the dispatch past a
	// clear or recording toggle. The direction belongs to this original input.
	record := a.beginHistory(request, cfg.Services)
	defer func() {
		if err != nil {
			record.Done()
		}
	}()
	service, credentials, err := a.pickMinimalProvider(ctx, &cfg)
	if err != nil {
		return minimalRequest{}, err
	}
	return minimalRequest{request: request, settings: cfg, credentials: credentials, instance: service, history: record}, nil
}

func (a *application) pickMinimalProvider(ctx context.Context, cfg *config.Settings) (*translate.Instance, keys.Snapshot, error) {
	tried := make(map[string]bool)
	// Rebuild the remaining candidates after a settings write or a failed probe.
	next := func() (*translate.Instance, []string) {
		*cfg = a.settings()
		for _, service := range translate.EnabledProviders(cfg.Services) {
			if !tried[service.ID] {
				return &service, keys.ForServices(service.ID)
			}
		}
		return nil, nil
	}
	var discoveryErr error
	for ctx.Err() == nil {
		service, names := next()
		var credentials keys.Snapshot
		if len(names) != 0 {
			// A writer may have changed the first provider while we waited for the keyring.
			a.configWriteMu.Lock()
			service, names = next()
			if len(names) != 0 && ctx.Err() == nil {
				credentials = a.keys.Snapshot(names)
			}
			a.configWriteMu.Unlock()
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			if credentials != nil {
				if err := credentials.Err(names...); err != nil {
					return nil, nil, err
				}
			}
		}
		if service == nil {
			if cfg.Services.IsEnabled("magpie") {
				return nil, nil, discoveryErr
			}
			return nil, nil, nil
		}
		tried[service.ID] = true
		if !translate.Available(service.ID, credentials, *cfg) {
			continue
		}
		if err := service.PrepareMagpie(ctx, cfg.Services); err != nil {
			discoveryErr = err
			continue
		}
		return service, credentials, nil
	}
	return nil, nil, ctx.Err()
}
