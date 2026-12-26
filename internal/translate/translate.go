// Package translate runs several translation services at once and reports
// their results as they arrive.
package translate

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"

	"sotto/internal/config"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/providers/dictionary"
	"sotto/internal/service"
)

const NoSupportedDirection = "当前启用的服务均不支持该翻译方向"

// Request holds dispatch policy and both forms of the input.
type Request struct {
	OnlyService     string // empty for automatic dispatch
	RetryOrigin     string // a previously refused address, scoped to OnlyService
	Original        string // original input for whole-document tasks
	TranslationErr  error  // cleanup failure isolated from whole-document tasks
	Text            string
	SourceLang      string // app-internal code, "auto" to detect
	TargetLang      string // app-internal code
	PreviewMDict    bool   // include copyable definitions and the first original for a result bubble
	TranslationOnly bool   // require translation without dictionary lookup
}

// Only the selected input and language pair cross the protocol boundary.
func (r Request) protocol(text string) service.Request {
	return service.Request{
		Text: text, SourceLang: r.SourceLang, TargetLang: r.TargetLang,
		PreviewMDict: r.PreviewMDict, TranslationOnly: r.TranslationOnly,
	}
}

// Keep the result vocabulary shared by the bubble, history and application.
type Result = service.Result
type DictionaryEntry = service.DictionaryEntry
type Definition = service.DictionaryDefinition
type Pronunciation = service.Pronunciation
type Example = service.Example
type MDictHit = service.MDictHit
type MDictResult = service.MDictResult

func AllowsMDictLookup(req Request, library *mdict.Library) bool {
	return dictionary.AllowsMDictLookup(req.protocol(req.Text), library)
}

func AllowsEnglishLookup(text, lang string) bool {
	return (service.Request{Text: text, SourceLang: lang}).AllowsEnglishLookup()
}

// Run translates req with the explicitly selected service or all automatic services, calling
// emit for each result as it arrives. It blocks until all have reported,
// so callers run it on a goroutine of its own.
func Run(ctx context.Context, cfg config.Settings, k KeyStore, library *mdict.Library, req Request, emit func(Result)) {
	NewPlan(cfg.Services, library, req).Run(ctx, cfg, k, emit)
}

// RunWith runs the configured members of the supplied service list.
func RunWith(ctx context.Context, all []service.Translator, cfg config.Settings, k KeyStore, req Request, emit func(Result)) {
	buildPlan(all, cfg.Services, req).Run(ctx, cfg, k, emit)
}

func runInstances(ctx context.Context, jobs []Instance, cfg config.Settings, k KeyStore, req Request, emit func(Result)) {
	// Prepare each input only if a service needs it, sharing the split across translators.
	var chunks, document []string
	translationErr := req.TranslationErr
	var documentErr error
	var wg sync.WaitGroup
	for _, t := range jobs {
		id := t.ID
		mode := cfg.Services.PromptFor(id).Mode
		var parts []string
		var err error
		if mode == config.Translate {
			if chunks == nil && translationErr == nil {
				chunks, translationErr = prepareParts(req.Text)
			}
			parts, err = chunks, translationErr
		} else {
			if document == nil {
				document = []string{cmp.Or(req.Original, req.Text)}
				documentErr = ValidateInput(document[0])
			}
			parts, err = document, documentErr
		}
		var conn service.Connection
		if err == nil {
			conn, err = prepareConnection(cfg, id, k)
		}
		// Keep streamed snapshots, failures and terminal results tied to the same task.
		publish := func(result Result) {
			if ctx.Err() == nil {
				result.Service, result.Mode = id, mode
				emit(result)
			}
		}
		if err != nil {
			publish(Result{Err: UserMessage(err)})
			continue
		}
		wg.Go(func() {
			runCtx := ctx
			if !conn.Plugin.IsZero() {
				var stop func()
				runCtx, stop = plugin.Watch(ctx, id)
				defer stop()
				if id == req.OnlyService && req.RetryOrigin != "" {
					runCtx = plugin.WithNetworkRetry(runCtx, req.RetryOrigin)
				}
			}
			progress, stopProgress := streamProgressWithPrefix(runCtx, publish)
			res, err := translateParts(runCtx, t.provider, req, conn, parts, progress)
			// Stop scheduled partials before the terminal result can enable actions.
			stopProgress()
			if runCtx.Err() != nil {
				publish(Result{Err: "插件服务已更改，请重试"})
				return
			}
			if errors.Is(err, service.ErrSkip) {
				// Automatic dictionary misses are silent. An explicit lookup needs an answer.
				if req.OnlyService == "dictionary" {
					publish(Result{Err: "词典没有找到词条"})
				}
				return
			}
			if err != nil {
				res.Err, res.Streaming = UserMessage(err), false
				if denied, ok := errors.AsType[*plugin.NetworkDenied](err); ok {
					res.DeniedOrigin = denied.Origin
				}
				// A partial translation is an incomplete result, never a reason to
				// hide the card or send the whole document to another service.
				res.UnsupportedDirection = errors.Is(err, service.ErrUnsupportedDirection) && strings.TrimSpace(res.Text) == ""
			}
			publish(res)
		})
	}
	wg.Wait()
}

// UserMessage turns a service error into the message the bubble shows.
func UserMessage(err error) string {
	switch {
	case errors.Is(err, ErrEmptySource):
		return "清理后的原文为空，请修改原文或调整「文本与复制」设置"
	case errors.Is(err, ErrInputLimit):
		return "原文过长，单次最多处理 18000 个字符，请分次提交"
	case errors.Is(err, ErrResultLimit):
		return "结果过长，已停止生成，请缩短原文后重试"
	case errors.Is(err, keys.ErrUnavailable):
		return "系统凭据暂时无法读取，请解锁钥匙串或检查系统凭据后重试"
	default:
		return service.UserMessage(err)
	}
}
