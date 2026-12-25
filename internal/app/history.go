package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/history"
	"sotto/internal/keys"
	"sotto/internal/platform"
	"sotto/internal/selection"
	"sotto/internal/service"
	"sotto/internal/translate"
	"sotto/internal/ui/history"
	"sotto/internal/usermessage"
)

const historyMinWidth, historyMinHeight = 560, 360

func historyPolicy(cfg config.HistorySettings) history.Policy {
	return history.Policy{Enabled: cfg.Enabled, Days: cfg.RetentionDays}
}

func (a *application) startHistory(cfg config.HistorySettings) {
	policy := historyPolicy(cfg)
	if a.cfgPath == "" {
		// A request begun before we know the user's recording preference must stay unrecorded.
		policy = history.Policy{}
	}
	s := history.New(policy, time.Now)
	a.history = s
	ctx, cancel := context.WithCancel(context.Background())
	a.historyCtx, a.stopHistory = ctx, cancel
	go func() {
		if err := a.initializeHistory(ctx); err != nil && ctx.Err() == nil {
			log.Printf("translation history unavailable: %v", err)
		}
		timer := time.NewTicker(24 * time.Hour)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.Changes():
				mygo.RunOnMain(func() {
					if a.refreshHistory != nil {
						a.refreshHistory()
					}
				})
			case <-timer.C:
				if err := s.Cleanup(ctx); err != nil && !errors.Is(err, history.ErrUnavailable) && ctx.Err() == nil {
					log.Print("translation history: scheduled cleanup failed")
				}
			}
		}
	}()
}

func (a *application) initializeHistory(ctx context.Context) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if a.history.Initialized() {
		return nil
	}
	if a.cfgPath != "" {
		return a.history.Initialize(ctx, filepath.Dir(a.cfgPath), historyPolicy(a.settings().History))
	}
	// Recover the database under its own retention and recording policy, never the fallback defaults.
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return fmt.Errorf("locate history settings: %w", err)
	}
	recovered, err := config.Load(filepath.Join(dir, "settings.json"))
	if err != nil {
		return fmt.Errorf("load history settings: %w", err)
	}
	if err := a.history.Initialize(ctx, dir, historyPolicy(recovered.History)); err != nil {
		return err
	}
	a.mu.Lock()
	a.cfg.History = recovered.History
	cfg, view := a.cfg, a.settingsView
	a.mu.Unlock()
	if view != nil {
		view.ApplyExternalSettings(cfg)
	}
	return nil
}

func (a *application) closeHistory() {
	if a.stopHistory != nil {
		a.stopHistory()
	}
	if a.history != nil {
		if err := a.history.Close(); err != nil {
			log.Print("translation history: could not close database")
		}
	}
}

func (a *application) updateHistorySettings(settings config.HistorySettings, approved int64) error {
	if a.cfgPath == "" {
		return usermessage.New("本次启动未能读取用户设置，请重启后再修改历史设置")
	}
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	cfg := a.settings()
	cfg.History = settings
	saved := false
	err := a.history.UpdatePolicy(context.Background(), historyPolicy(settings), approved, func() error {
		if err := a.persistSettings(cfg); err != nil {
			return err
		}
		saved = true
		return nil
	})
	if saved {
		a.applySettings(cfg)
	}
	return err
}

func (a *application) clearHistory() error {
	return a.history.Clear(context.Background())
}

func (a *application) beginHistory(request translate.Request, services config.ServiceSettings) *history.Request {
	if a.history == nil {
		return nil
	}
	// Preserve the exact source for whole-document retries. Translation-only
	// runs keep grouping selections that differ only in surrounding whitespace.
	original := request.Original
	if request.TranslationOnly || !usesOriginalText(services, "") {
		original = strings.TrimSpace(original)
	}
	return a.history.Begin(history.Key{Text: original, SourceLang: request.SourceLang, TargetLang: request.TargetLang}, services.IDs())
}

func (a *application) recordTranslation(ctx context.Context, request *history.Request, result translate.Result) {
	if request == nil || ctx.Err() != nil {
		return
	}
	text, resultType := completedHistoryResult(result)
	a.writeHistoryResult(ctx, request, history.Task{Provider: result.Service, Mode: result.Mode}, text, resultType)
}

func (a *application) writeHistoryResult(ctx context.Context, request *history.Request, task history.Task, text string, resultType history.ResultType) {
	if _, err := a.history.Record(ctx, request, task, text, resultType); err != nil &&
		!errors.Is(err, history.ErrUnavailable) && ctx.Err() == nil {
		log.Print("translation history: could not save completed translation")
	}
}

func completedHistoryResult(result translate.Result) (string, history.ResultType) {
	if result.Streaming || result.Err != "" {
		return "", 0
	}
	if result.MDict != nil {
		return mdictHistoryText(result.MDict.Hits), history.ResultDictionary
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", 0
	}
	if result.Dictionary != nil {
		return result.Text, history.ResultDictionary
	}
	return result.Text, history.ResultText
}

// Imported entries keep their full definitions in the bubble. History only needs
// the shared headword and the display names of the matching books, in lookup order.
func mdictHistoryText(hits []translate.MDictHit) string {
	if len(hits) == 0 {
		return ""
	}
	word := strings.TrimSpace(hits[0].Word)
	if word == "" {
		return ""
	}
	var titles []string
	seen := make(map[string]bool, len(hits))
	for _, hit := range hits {
		title := strings.Join(strings.Fields(hit.Title), " ")
		if title != "" && !seen[title] {
			titles = append(titles, title)
			seen[title] = true
		}
	}
	summary := word + "\n" + history.LocalDictionaryLabel
	if len(titles) > 0 {
		summary += "：" + strings.Join(titles, "、")
	}
	return summary
}

func (a *application) toggleHistory() {
	a.toggleHistoryWindow(a.historyWin != nil && a.historyWin.IsVisible(), a.showHistory, a.dismissHistory)
}

func (a *application) toggleHistoryWindow(visible bool, show, dismiss func()) {
	if a.isQuitting() || a.history == nil {
		return
	}
	if visible && dismiss != nil {
		dismiss()
		return
	}
	show()
}

func (a *application) showHistory() {
	if a.isQuitting() || a.history == nil {
		return
	}
	a.clearTrayAutoDismiss()
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	if a.historyWin != nil {
		a.focusHistory(work)
		return
	}
	var w *mygo.Window
	actions := historyview.Actions{
		OpenStore:    a.initializeHistory,
		Post:         func(f func()) { w.Update(f) },
		Copy:         func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) },
		Speak:        a.speaker.Speak,
		Close:        func() { w.Close() },
		OpenServices: func() { a.showServiceSettings(w) },
		GetSettings:  a.settings,
		DictionaryEligible: func(entry history.Entry) bool {
			_, err := prepareHistoryRequest(entry, "dictionary", a.settings(), a.mdict)
			return err == nil
		},
		Retry: func(entry history.Entry, task history.Task) (historyview.RetryResult, error) {
			// Translation can finish recording after the transient window closes.
			return a.retranslateHistory(a.historyCtx, entry, task)
		},
	}
	view := historyview.New(a.history, actions, time.Now)
	w = mygo.NewWindow(platform.HistoryWindow(mygo.WindowOptions{
		Title: "翻译历史", Content: ui.View(view.Render), Width: historyview.DefaultWidth, Height: historyview.DefaultHeight,
		MinWidth: historyMinWidth, MinHeight: historyMinHeight, Hidden: true, SkipTaskbar: true,
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true,
		StateKey: "translation-history", BackgroundColor: design.AppPanelBackground,
	}))
	a.historyWin = w
	var returnFocus func()
	a.focusHistory = func(work mygo.Rectangle) {
		if !w.IsFocused() {
			returnFocus = platform.HistoryFocusReturn()
		}
		fitWindowToWorkArea(w, work, historyMinWidth, historyMinHeight)
		view.Open()
		w.Invalidate()
		w.Show()
	}
	a.refreshHistory = func() {
		view.Refresh()
		w.Invalidate()
	}
	a.dismissHistory = view.Dismiss
	dismissOnLeave := func(outsideNonactivatingPanel bool, press selection.PrimaryPress) {
		// Blur can arrive during a native focus transition. Check the current
		// window and any popup it owns when the transition has settled.
		w.Update(func() {
			if a.historyWin != w || !w.IsVisible() {
				return
			}
			if outsideNonactivatingPanel || (!w.IsFocused() && !selection.WindowOwnsForeground(w.NativeHandle())) {
				a.recordTrayAutoDismiss(config.TrayActionHistory, press)
				view.Dismiss()
			}
		})
	}
	w.OnBlur(func() { dismissOnLeave(false, selection.CapturePrimaryPress()) })
	var stopWatching func()
	w.OnShow(func() {
		w.Update(func() {
			if a.historyWin != w || !w.IsVisible() || stopWatching != nil {
				return
			}
			var err error
			stopWatching, err = selection.WatchWindowLeave(w.NativeHandle(), func(press selection.PrimaryPress) {
				// AppKit can leave a nonactivating panel key after an outside click.
				// The monitor has already excluded clicks inside the panel and its menus.
				dismissOnLeave(runtime.GOOS == "darwin", press)
			})
			if err != nil && !errors.Is(err, selection.ErrUnsupported) {
				log.Printf("watch translation history window: %v", err)
			}
		})
	})
	w.OnClose(func(*mygo.CloseEvent) {
		if !a.isQuitting() && w.IsFocused() && returnFocus != nil {
			returnFocus()
		}
	})
	w.OnHide(view.StopPlayback)
	w.OnClosed(func() {
		view.Dispose()
		a.historyWin, a.focusHistory, a.refreshHistory, a.dismissHistory = nil, nil, nil, nil
		if stopWatching != nil {
			stopWatching()
		}
	})
	a.focusHistory(work)
}

func prepareHistoryRequest(entry history.Entry, provider string, cfg config.Settings, library *mdict.Library) (translate.Request, error) {
	request, err := prepareServiceRequest(entry.Text, entry.SourceLang, entry.TargetLang, cfg, provider)
	if err != nil {
		return translate.Request{}, errors.New(translate.UserMessage(err))
	}
	if provider == "dictionary" && !translate.AllowsEnglishLookup(request.Text, request.SourceLang) && !translate.AllowsMDictLookup(request, library) {
		if library.HasBooks() {
			return translate.Request{}, errors.New("本地词典支持查询 100 个字符以内的单行词条")
		}
		return translate.Request{}, errors.New("内置词典仅支持查询单个英文单词")
	}
	return request, nil
}

func (a *application) retranslateHistory(ctx context.Context, selected history.Entry, task history.Task) (historyview.RetryResult, error) {
	provider := task.Provider
	cfg := a.settings()
	if !slices.Contains(cfg.Services.ActiveIDs(), provider) {
		return historyview.RetryResult{}, errors.New("请在设置里启用此翻译源后重试")
	}
	entry, record, err := a.history.BeginForEntry(ctx, selected.ID, cfg.Services.IDs())
	if err != nil {
		return historyview.RetryResult{}, err
	}
	defer record.Done()
	// The saved pair is fixed, so reject unsupported retries before reading secrets.
	if task.Mode == config.Translate && !config.TranslationDefinition(provider).CanTranslate(entry.SourceLang, entry.TargetLang) {
		return historyview.RetryResult{}, errors.New(translate.UserMessage(service.ErrUnsupportedDirection))
	}
	credentials, err := a.translationCredentials(ctx, &cfg, func() []string {
		if !cfg.Services.IsEnabled(provider) {
			return nil
		}
		return keys.ForServices(provider)
	})
	if err != nil {
		return historyview.RetryResult{}, errors.New(translate.UserMessage(err))
	}
	if !a.settings().Services.IsEnabled(provider) || !cfg.Services.IsEnabled(provider) {
		return historyview.RetryResult{}, errors.New("请在设置里启用此翻译源后重试")
	}
	// Resolve the saved task once against the settings paired with its credentials.
	cfg.Services = cfg.Services.Clone()
	cfg.Services.Find(provider).Prompt.Mode = task.Mode
	request, err := prepareHistoryRequest(entry, provider, cfg, a.mdict)
	if err != nil {
		return historyview.RetryResult{}, err
	}
	var final translate.Result
	translate.Run(ctx, cfg, credentials, a.mdict, request, func(result translate.Result) {
		if !result.Streaming {
			final = result
		}
	})
	if ctx.Err() != nil {
		return historyview.RetryResult{}, ctx.Err()
	}
	if final.Err != "" {
		return historyview.RetryResult{}, errors.New(final.Err)
	}
	text, resultType := completedHistoryResult(final)
	if text == "" {
		return historyview.RetryResult{}, errors.New("该服务未返回完整结果")
	}
	if saved, err := a.history.Record(ctx, record, task, text, resultType); saved && err == nil {
		return historyview.RetryResult{}, nil
	}
	if _, err := a.history.Entry(ctx, entry.ID); errors.Is(err, history.ErrMissing) {
		return historyview.RetryResult{}, err
	}
	if ctx.Err() != nil {
		return historyview.RetryResult{}, ctx.Err()
	}
	return historyview.RetryResult{Text: text, Type: resultType, Notice: "本次结果未写入翻译历史"}, nil
}
