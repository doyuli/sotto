package plugin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"

	"sotto/internal/plugin/bob"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

var slots = make(chan struct{}, 4)

type host struct {
	ctx                      context.Context
	loop                     *eventloop.Loop
	installation             *catalogEntry
	timeout                  *callTimer
	once                     []string
	client                   *http.Client
	work                     sync.WaitGroup
	requests, pending, bytes int
	problem                  error
	partial                  string
	final                    Result
}

type Result struct {
	Audio              []byte `json:"-"`
	Voices             []synthesis.Voice
	Text, DetectedLang string
	Lines              []struct {
		Text string
		Box  []float64
	}
}

const maxText = 256 << 10

var ErrDirection = usermessage.New("插件不支持此翻译方向")

var executionError = usermessage.New("插件执行失败，请检查配置或插件兼容性")

// Probe returns false when the caller should run the ordinary service sample.
func (b Binding) Probe(ctx context.Context, capability string, credentials map[string]string) (bool, error) {
	p := b.Package(capability)
	if p == nil || p.Source == SourceBob {
		return false, nil
	}
	if err := p.compile(); err != nil {
		return true, err
	}
	if !slices.Contains(p.module.Exports(), "validate") {
		return false, nil
	}
	_, err := b.Run(ctx, capability, map[string]any{"probe": true}, credentials, nil)
	return true, err
}

func (b Binding) Run(ctx context.Context, capability string, input map[string]any, credentials map[string]string, emit func(string)) (Result, error) {
	i := b.installation(capability)
	if i == nil {
		return Result{}, usermessage.New("插件未安装或已更改，请重新导入")
	}
	ctx, timer, cancel := newCallTimer(ctx, capability)
	defer cancel()
	if timer.stream {
		// This absolute ceiling also covers scripts that emit forever.
		var stopRun context.CancelFunc
		ctx, stopRun = context.WithTimeout(ctx, StreamTimeout)
		defer stopRun()
	}
	stop := context.AfterFunc(i.ctx, cancel)
	defer stop()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return Result{}, context.Cause(ctx)
	}
	if err := context.Cause(ctx); err != nil {
		return Result{}, err
	}
	if i.ctx.Err() != nil {
		return Result{}, context.Canceled
	}
	h := host{ctx: ctx, installation: i, client: pluginHTTP, timeout: timer}
	result, err := h.run(i.pkg, b.Data().Values, capability, input, credentials, emit)
	if i.ctx.Err() != nil {
		return Result{}, context.Canceled
	}
	return result, err
}

func (h *host) run(p *Package, values Values, capability string, input map[string]any, credentials map[string]string, emit func(string)) (result Result, err error) {
	defer func() {
		if recover() != nil {
			err = executionError
		}
	}()
	v := values.Map()
	if err = p.validateValues(v); err != nil {
		return
	}
	if err = p.compile(); err != nil {
		return
	}
	settings := make(map[string]any, len(p.Settings))
	for k, f := range p.Settings {
		switch f.Type {
		case "secret":
			settings[k] = credentials[k]
		case "boolean":
			settings[k] = f.Value(v, k) == "true"
		default:
			settings[k] = f.Value(v, k)
		}
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.ctx = ctx
	defer h.work.Wait()
	defer cancel()
	rt := moejs.NewRuntime(moejs.Options{DisableDynamicCode: true, MemoryLimit: 96 << 20})
	h.loop, err = eventloop.New(rt, eventloop.Options{})
	if err != nil {
		return result, executionError
	}
	defer h.loop.Terminate()
	stop := context.AfterFunc(ctx, func() { h.loop.Interrupt(ctx.Err()) })
	defer stop()
	var promise moejs.Value
	err = h.loop.Run(func(rt *moejs.Runtime) error {
		var callErr error
		promise, callErr = h.start(rt, p, capability, input, settings, emit)
		return callErr
	})
	// A late completion cannot replace the last visible update after cancellation.
	result.Text = h.partial
	if ctx.Err() != nil {
		return result, context.Cause(ctx)
	}
	state, out, ok := moejs.PromiseResult(promise)
	if state == moejs.PromiseRejected && out.IsString() && out.String() == "unsupportedLanguage" {
		if capability == "tts" {
			return result, usermessage.New("插件不支持此朗读语言")
		}
		return result, ErrDirection
	}
	if errors.Is(err, moejs.ErrMemoryLimit) {
		return result, tooLarge
	}
	if err != nil || !ok || state != moejs.PromiseFulfilled {
		if h.problem != nil {
			return result, h.problem
		}
		if p.Source == SourceBob {
			return result, bob.ErrExecution
		}
		return result, executionError
	}
	if capability == "tts" && input["probe"] != true {
		if input["voices"] == true {
			if len(h.final.Voices) == 0 || len(h.final.Voices) > 2000 {
				return result, usermessage.New("插件未返回可用的音色列表")
			}
			for _, v := range h.final.Voices {
				if v.ID == "" || v.Name == "" || len(v.ID) > 512 || len(v.Name) > 256 || len(v.Lang) > 64 {
					return result, executionError
				}
			}
		} else if len(h.final.Audio) == 0 {
			return result, usermessage.New("插件未返回可用的音频")
		}
		return h.final, nil
	}
	if h.final.Text == "" && len(h.final.Lines) == 0 {
		return result, usermessage.New("插件未返回可用的文本")
	}
	return h.final, nil
}

func (p *Package) HasVoices() bool {
	return p.Source != SourceBob && p.Has("tts") && p.compile() == nil && slices.Contains(p.module.Exports(), "voices")
}
