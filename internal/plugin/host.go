package plugin

import (
	"encoding/base64"
	"errors"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"

	"sotto/internal/ocr/pipeline"
	"sotto/internal/service/synthesis"
)

// Keep await and finally in the realm: timers and unawaited requests must
// stop when the exported function settles, even on a synchronous throw.
const invoke = `(async (fn, {input, ctx, hooks}) => {
  const { validate, languages } = hooks
  ctx.signal = { get aborted() { return hooks.aborted() } }
  try {
    if (validate) {
      if (await validate(ctx) === false) throw Error()
      return hooks.complete("ok")
    }
    if (hooks.voices) return hooks.complete({voices: await fn(ctx)})
    if (languages) {
      const allowed = await languages()
      if (hooks.tts) {
        if (!allowed.includes(input.lang)) throw "unsupportedLanguage"
      } else if (!allowed.includes(input.to) || (input.from !== "auto" && !allowed.includes(input.from))) throw "unsupportedLanguage"
    }
    const result = await fn(input, ctx)
    if (!hooks.tts) return hooks.complete(result)
    if (result.format && result.format !== "mp3") throw Error()
    if (result.type === "url") {
      const response = await ctx.http.get(result.value)
      if (response.status !== 200) throw Error()
      return hooks.complete(response.base64)
    }
    if (result.type !== "base64") throw Error()
    hooks.complete(result.value)
  } finally {
    hooks.stop()
  }
})`

var bridge = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("host-call", invoke) })

func (h *host) start(rt *moejs.Runtime, p *Package, capability string, input, settings map[string]any, emit func(string)) (moejs.Value, error) {
	script, err := bridge()
	if err != nil {
		return moejs.Undefined(), err
	}
	call, err := rt.RunScript(script)
	if err != nil {
		return moejs.Undefined(), err
	}
	var fn moejs.Value
	voices := capability == "tts" && input["voices"] == true
	audio := capability == "tts" && !voices && input["probe"] != true
	hooks := map[string]any{
		"tts": audio, "voices": voices,
		"stop": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			h.loop.StopNoWait()
			return moejs.Undefined(), nil
		}),
		"aborted": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.Bool(h.ctx.Err() != nil), nil
		}),
		"complete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			value := moejs.Arg(args, 0)
			var err error
			if audio {
				err = h.completeAudio(value)
			} else {
				err = h.complete(rt, value)
			}
			if err != nil {
				h.problem = err
			}
			return moejs.Undefined(), err
		}),
	}
	if p.Source == SourceBob {
		fn, err = p.bobProgram.Load(rt, resolve)
		if err != nil {
			return moejs.Undefined(), err
		}
	} else {
		if err := rt.Load(p.module); err != nil {
			return moejs.Undefined(), err
		}
		fn, _ = rt.Export(capability)
		if voices {
			fn, _ = rt.Export("voices")
		} else if input["probe"] == true {
			hooks["validate"], _ = rt.Export("validate")
		} else if capability == "translate" || audio {
			hooks["languages"], _ = rt.Export("languages")
		}
	}
	ctx := map[string]any{
		"settings": settings,
		"http":     h.httpAPI(rt, p.Source),
		"emit":     h.publisher(emit, capability == "translate", p.Source == SourceBob),
		"log": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		}),
	}
	if p.Source == SourceBob && (capability == "ocr" || capability == "tts") {
		ctx["batchTimeout"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if v := moejs.Arg(args, 0); v.IsNumber() {
				h.timeout.extendBatch(v.AsNumber())
			}
			return moejs.Undefined(), nil
		})
	}
	args, err := rt.FromGo(map[string]any{"input": input, "ctx": ctx, "hooks": hooks})
	if err != nil {
		return moejs.Undefined(), err
	}
	return rt.CallFunction(call, moejs.Undefined(), fn, args)
}

// Native plugins emit deltas. Bob supplies a complete snapshot on each update.
func (h *host) publisher(emit func(string), translating, snapshots bool) moejs.NativeFunc {
	var text strings.Builder
	var updates int
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if !translating || h.ctx.Err() != nil {
			return moejs.Undefined(), nil
		}
		value := moejs.Arg(args, 0)
		if !value.IsString() {
			return moejs.Undefined(), executionError
		}
		update := value.String()
		updates++
		if updates > 8192 || text.Len()+len(update) > maxText {
			h.problem = tooLarge
			return moejs.Undefined(), tooLarge
		}
		// Preserve whitespace between tokens, but don't let a heartbeat or
		// repeated Bob snapshot extend the wait or erase a visible result.
		if snapshots {
			if trimmed := strings.TrimSpace(update); trimmed == "" || trimmed == strings.TrimSpace(h.partial) {
				return moejs.Undefined(), nil
			}
		} else {
			text.WriteString(update)
			if strings.TrimSpace(update) == "" {
				return moejs.Undefined(), nil
			}
			update = text.String()
		}
		h.timeout.progress()
		h.partial = update
		if emit != nil {
			emit(update)
		}
		return moejs.Undefined(), nil
	}
}

// Decode inside the interruptible call since getters and toJSON can run script.
// Only replace an already published partial after the full result is valid.
func (h *host) complete(rt *moejs.Runtime, value moejs.Value) error {
	switch {
	case value.IsNull() || value.IsUndefined():
		h.final.Text = h.partial
	case value.IsString():
		h.final.Text = value.String()
	default:
		err := rt.UnmarshalWith(value, &h.final, moejs.DecodeOptions{MaxBytes: 1 << 20})
		if errors.Is(err, moejs.ErrTooLarge) || errors.Is(err, moejs.ErrMemoryLimit) {
			return tooLarge
		}
		if err != nil {
			return executionError
		}
	}
	if len(h.final.Text) > maxText || len(h.final.Lines) > pipeline.MaxLayoutLines {
		return tooLarge
	}
	return nil
}

// Decode only the audio string. It may exceed the text and OCR result budgets.
func (h *host) completeAudio(value moejs.Value) error {
	if !value.IsString() {
		return executionError
	}
	encoded := value.String()
	if len(encoded) > base64.StdEncoding.EncodedLen(maxResponseBytes) {
		return tooLarge
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return executionError
	}
	if len(data) > maxResponseBytes {
		return tooLarge
	}
	h.final.Audio, err = synthesis.MP3(data)
	return err
}
