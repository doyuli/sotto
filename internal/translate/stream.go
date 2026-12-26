package translate

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"sotto/internal/plugin"
	"sotto/internal/providers/magpie"
	"sotto/internal/service"
)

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
func translateParts(ctx context.Context, t service.Translator, req Request, conn service.Connection, parts []string, emit func(string, Result)) (Result, error) {
	if len(parts) > 1 {
		// A long document shares one ceiling across sequential plugin calls.
		if !conn.Plugin.IsZero() {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, plugin.StreamTimeout)
			defer cancel()
		}
		// Even a one-word chunk belongs to the full translation.
		req.TranslationOnly = true
		if gateway, ok := t.(magpie.Provider); ok {
			resolved, err := gateway.Connect(ctx, magpie.Options{Port: conn.Port, Model: conn.Model})
			if err != nil {
				return Result{Service: conn.InstanceID}, err
			}
			t = resolved
		}
		if scoped, ok := t.(interface{ ForRun() service.Translator }); ok {
			t = scoped.ForRun()
		}
	}
	var completed strings.Builder
	result := Result{Service: conn.InstanceID}
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		r := req.protocol(part)
		prefix := completed.String()
		if prefix != "" {
			prefix += "\n"
		}
		chunkCtx, cancel := context.WithCancel(ctx)
		var res Result
		var err error
		var oversized bool
		var lastSafe string
		if streaming, ok := t.(service.StreamingTranslator); ok {
			res, err = streaming.Stream(chunkCtx, r, conn, func(partial Result) {
				if oversized || ctx.Err() != nil {
					return
				}
				if len(partial.Text) > maxResultBytes-len(prefix) {
					oversized = true
					cancel()
					return
				}
				lastSafe = partial.Text
				partial.Service, partial.Streaming = conn.InstanceID, true
				if emit != nil {
					emit(prefix, partial)
				}
			})
		} else {
			res, err = t.Translate(chunkCtx, r, conn)
		}
		cancel()
		if oversized || len(res.Text) > maxResultBytes-len(prefix) {
			if lastSafe != "" {
				result.Text = prefix + lastSafe
			}
			return result, ErrResultLimit
		}
		// Some streams return an empty terminal error after publishing text.
		if err != nil && res.Text == "" {
			res.Text = lastSafe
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
