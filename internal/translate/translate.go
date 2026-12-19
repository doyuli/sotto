// Package translate runs several translation services at once and reports
// their results as they arrive.
package translate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/mdict"
	"sotto/internal/usermessage"
)

// Request carries the source and language pair for a translation run.
type Request struct {
	OnlyService     string // empty for automatic dispatch
	Original        string // original input for whole-document tasks
	TranslationErr  error  // cleanup failure isolated from whole-document tasks
	Text            string
	SourceLang      string // app-internal code, "auto" to detect
	TargetLang      string // app-internal code
	PreviewMDict    bool   // include copyable definitions and the first original for a result bubble
	TranslationOnly bool   // require translation without dictionary lookup
}

// Result is one service's answer. Err carries a user-facing message from
// UserMessage when the service failed.
type Result struct {
	Mode         config.PromptMode `json:"mode,omitempty"`
	Dictionary   *DictionaryEntry  `json:"dictionary,omitempty"`
	MDict        *MDictResult      `json:"mdict,omitempty"`
	Streaming    bool              `json:"streaming"` // true until the terminal result
	Service      string            `json:"service"`
	Text         string            `json:"text"`
	DetectedLang string            `json:"detectedLang"`
	Err          string            `json:"err"`
}

// KeyStore reads service credentials, by the names in internal/keys.
type KeyStore interface {
	Get(name string) string
}

// Errors the bubble shows a message for; see UserMessage.
var (
	ErrNotConfigured     = errors.New("service not configured")
	ErrQuota             = errors.New("quota exceeded")
	ErrAuth              = errors.New("invalid credentials")
	ErrAccess            = errors.New("service access denied")
	ErrGenerationTimeout = errors.New("translation generation timed out")
)

// ErrSkip indicates that a service has no result to publish for this request.
var ErrSkip = errors.New("service skipped")

// Translator is one translation service.
type Translator interface {
	Name() string
	Available(k KeyStore, cfg config.Settings) bool
	Translate(ctx context.Context, req Request, k KeyStore, cfg config.Settings) (Result, error)
}

// StreamingTranslator optionally publishes cumulative text before completion.
// Callbacks run synchronously; the returned result settles success or failure.
type StreamingTranslator interface {
	Stream(context.Context, Request, KeyStore, config.Settings, func(Result)) (Result, error)
}

// The configured dictionary joins the same service list used by settings.
// Baidu's free tier allows one query a second, so all runs share its limiter.
func defaultTranslators(library *mdict.Library) []Translator {
	return []Translator{
		IndexTranslate{},
		Google{},
		SiliconFlow{},
		Zhipu{},
		Baidu{Limiter: baiduLimiter},
		Volcengine{},
		DeepL{},
		DeepLX{},
		OpenAI{},
		Tencent{},
		Youdao{},
		YoudaoWeb{},
		Azure{},
		Dictionary{MDict: library},
		Magpie{},
	}
}

func translatorsFor(services config.ServiceSettings, library *mdict.Library) []Translator {
	all := defaultTranslators(library)
	for _, id := range services.OpenAICompatibleIDs() {
		all = append(all, OpenAI{ID: id})
	}
	return all
}

// Run translates req with the explicitly selected service or all automatic services, calling
// emit for each result as it arrives. It blocks until all have reported,
// so callers run it on a goroutine of its own.
func Run(ctx context.Context, cfg config.Settings, k KeyStore, library *mdict.Library, req Request, emit func(Result)) {
	RunWith(ctx, translatorsFor(cfg.Services, library), cfg, k, req, emit)
}

// Configured includes services the user can turn on with the current credentials.
func Configured(cfg config.Settings, k KeyStore) []string {
	out := []string{}
	for _, t := range translatorsFor(cfg.Services, nil) {
		if t.Available(k, cfg) {
			out = append(out, t.Name())
		}
	}
	return out
}

// EnabledProviders lists translation candidates for the minimal overlay in card order.
func EnabledProviders(settings config.ServiceSettings) []Translator {
	return slices.DeleteFunc(runTranslators(translatorsFor(settings, nil), settings, ""), func(service Translator) bool {
		id := service.Name()
		if id == "dictionary" || settings.PromptFor(id).Mode != config.Translate {
			return true
		}
		// A broken relay can show its own error in a bubble. Minimal mode
		// has only one result, so skip it before reading credentials.
		if opts := settings.OpenAIOptionsFor(id); opts != nil {
			_, err := opts.OpenAIEndpoint()
			return err != nil
		}
		if item := settings.Find(id); item != nil {
			switch id {
			case "deepl":
				_, err := item.DeepLEndpoint(false)
				return err != nil
			case "deeplx":
				_, err := item.DeepLXEndpoint()
				return err != nil
			}
		}
		return false
	})
}

// Test runs a fixed translation probe, including for disabled services.
func Test(ctx context.Context, name string, cfg config.Settings, k KeyStore) error {
	for _, t := range translatorsFor(cfg.Services, nil) {
		if t.Name() == name {
			if err := credentialError(k, name); err != nil {
				return err
			}
			if !t.Available(k, cfg) {
				return ErrNotConfigured
			}
			probe := Request{Text: "Hello world", SourceLang: "en", TargetLang: "zh-HANS"}
			if name == "dictionary" {
				probe.Text = "hello"
			}
			if magpie, ok := t.(Magpie); ok {
				_, err := magpie.Stream(ctx, probe, k, cfg, nil)
				return err
			}
			_, err := t.Translate(ctx, probe, k, cfg)
			return err
		}
	}
	return fmt.Errorf("未知的翻译服务")
}

// RunWith runs the configured members of the supplied service list.
func RunWith(ctx context.Context, all []Translator, cfg config.Settings, k KeyStore, req Request, emit func(Result)) {
	// Prepare each input only if a service needs it, sharing the split across translators.
	var chunks, document []string
	translationErr := req.TranslationErr
	var documentErr error
	var wg sync.WaitGroup
	for _, t := range runTranslators(all, cfg.Services, req.OnlyService) {
		id := t.Name()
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
		if err == nil {
			err = credentialError(k, id)
		}
		if err == nil && !t.Available(k, cfg) {
			err = ErrNotConfigured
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
			progress, stopProgress := streamProgressWithPrefix(ctx, publish)
			res, err := translateParts(ctx, t, req, k, cfg, parts, progress)
			// Stop scheduled partials before the terminal result can enable actions.
			stopProgress()
			if errors.Is(err, ErrSkip) {
				// Automatic dictionary misses are silent. An explicit lookup needs an answer.
				if req.OnlyService == "dictionary" {
					publish(Result{Err: "词典没有找到词条"})
				}
				return
			}
			if err != nil {
				res.Err, res.Streaming = UserMessage(err), false
			}
			publish(res)
		})
	}
	wg.Wait()
}

// streamProgressWithPrefix publishes the first text immediately and coalesces later
// snapshots at 25 Hz. A timer flushes a burst even if the server then pauses.
func streamProgressWithPrefix(ctx context.Context, emit func(Result)) (func(string, Result), func()) {
	const interval = 40 * time.Millisecond
	var mu sync.Mutex
	var timer *time.Timer
	var last time.Time
	var pending Result
	var prefix string
	stopped := false
	send := func() {
		if !stopped && ctx.Err() == nil {
			snapshot := pending
			snapshot.Text = prefix + pending.Text
			emit(snapshot)
			last = time.Now()
		}
	}
	progress := func(completed string, res Result) {
		if res.Text == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if stopped || ctx.Err() != nil {
			return
		}
		pending, prefix = res, completed
		if timer != nil {
			return
		}
		if last.IsZero() || time.Since(last) >= interval {
			send()
			return
		}
		timer = time.AfterFunc(interval-time.Since(last), func() {
			mu.Lock()
			defer mu.Unlock()
			send()
			timer = nil
		})
	}
	stop := func() {
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		if timer != nil {
			timer.Stop()
		}
	}
	return progress, stop
}

// translateParts sends the selected source chunks sequentially and joins their
// results, preserving completed output when a later request fails.
func translateParts(ctx context.Context, t Translator, req Request, k KeyStore, cfg config.Settings, parts []string, emit func(string, Result)) (Result, error) {
	if len(parts) > 1 {
		// Even a one-word chunk belongs to the full translation.
		req.TranslationOnly = true
		if magpie, ok := t.(Magpie); ok {
			resolved, err := magpie.Connect(ctx, cfg.Services.MagpieOptions())
			if err != nil {
				return Result{Service: t.Name()}, err
			}
			t = resolved
		}
		if scoped, ok := t.(interface{ forRun() Translator }); ok {
			t = scoped.forRun()
		}
	}
	var completed strings.Builder
	result := Result{Service: t.Name()}
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		r := req
		r.Text = part
		prefix := completed.String()
		if prefix != "" {
			prefix += "\n"
		}
		chunkCtx, cancel := context.WithCancel(ctx)
		var res Result
		var err error
		var oversized bool
		var lastSafe string
		if streaming, ok := t.(StreamingTranslator); ok {
			res, err = streaming.Stream(chunkCtx, r, k, cfg, func(partial Result) {
				if oversized || ctx.Err() != nil {
					return
				}
				if len(partial.Text) > maxResultBytes-len(prefix) {
					oversized = true
					cancel()
					return
				}
				lastSafe = partial.Text
				partial.Service, partial.Streaming = t.Name(), true
				if emit != nil {
					emit(prefix, partial)
				}
			})
		} else {
			res, err = t.Translate(chunkCtx, r, k, cfg)
		}
		cancel()
		if oversized || len(res.Text) > maxResultBytes-len(prefix) {
			if lastSafe != "" {
				result.Text = prefix + lastSafe
			}
			return result, ErrResultLimit
		}
		if len(parts) == 1 {
			result.Text = res.Text
		} else if res.Text != "" {
			if completed.Len() != 0 {
				completed.WriteByte('\n')
			}
			completed.WriteString(res.Text)
			result.Text = completed.String()
		}
		if result.DetectedLang == "" {
			result.DetectedLang = res.DetectedLang
		}
		if res.Dictionary != nil {
			result.Dictionary = res.Dictionary
		}
		if res.MDict != nil {
			result.MDict = res.MDict
		}
		if err != nil {
			if len(parts) > 1 {
				err = fmt.Errorf("第 %d/%d 段：%w", i+1, len(parts), err)
			}
			return result, err
		}
	}
	return result, nil
}

// runTranslators matches configured entries to available implementations.
func runTranslators(all []Translator, services config.ServiceSettings, only string) []Translator {
	out := make([]Translator, 0, len(all))
	for _, item := range services {
		if !item.RunsFor(only) {
			continue
		}
		for _, translator := range all {
			if translator.Name() == item.ID {
				out = append(out, translator)
				break
			}
		}
	}
	return out
}

// UserMessage turns a service error into the message the bubble shows.
func UserMessage(err error) string {
	switch {
	case errors.Is(err, ErrEmptySource):
		return "清理后的原文为空，请修改原文或调整文本处理设置"
	case errors.Is(err, ErrInputLimit):
		return "原文过长，单次最多处理 18000 个字符，请分次提交"
	case errors.Is(err, ErrResultLimit):
		return "结果过长，已停止生成，请缩短原文后重试"
	case errors.Is(err, keys.ErrUnavailable):
		return "系统凭据暂时无法读取，请解锁钥匙串或检查系统凭据后重试"
	case errors.Is(err, ErrQuota):
		return "本月额度已用完"
	case errors.Is(err, ErrAuth):
		return "凭证无效，请检查设置"
	case errors.Is(err, ErrAccess):
		return "请在服务商控制台开通翻译服务并检查调用权限"
	case errors.Is(err, ErrNotConfigured):
		return "未配置"
	case errors.Is(err, ErrGenerationTimeout):
		return "生成超时，请重试"
	case err == nil:
		return ""
	default:
		if message := usermessage.Text(err); message != "" {
			return message
		}
		return "翻译失败，请稍后重试"
	}
}

// unsupported reports a language the service cannot translate to.
func unsupported(service, code string) error {
	return fmt.Errorf("%s: 不支持的目标语言 %q", service, code)
}

func credentialError(k KeyStore, service string) error {
	names := keys.ForServices(service)
	if reader, ok := k.(interface{ Err(...string) error }); ok && len(names) != 0 {
		return reader.Err(names...)
	}
	return nil
}

// RequiresCredential checks one service independently of how it is invoked.
// Simulate the deletion without reading any other credentials.
func RequiresCredential(cfg config.Settings, service, key string) bool {
	for _, t := range translatorsFor(cfg.Services, nil) {
		if t.Name() == service {
			return !t.Available(deletedCredential(key), cfg)
		}
	}
	return false
}

type deletedCredential string

func (d deletedCredential) Get(name string) string {
	if name == string(d) {
		return ""
	}
	return "present"
}
