package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/MoeForge/moejs"

	"sotto/internal/usermessage"
)

// No cookies or persistent connections cross task boundaries. Authorization
// is checked against each installation before the transport is reached.
var pluginHTTP = &http.Client{
	Transport:     &http.Transport{DialContext: dial, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var denied = usermessage.New("插件无权访问此地址，请在插件页检查网络权限")
var failed = usermessage.New("插件网络请求失败，请检查地址和网络")
var tooLarge = usermessage.New("插件数据超过限制")

const (
	maxRequestBytes  = 32 << 20
	maxResponseBytes = 4 << 20
)

// Only options come from the JS object. Neither a field in options nor a
// plugin-supplied getter may override the checked destination or stream mode.
type request struct {
	url                  string
	mode                 streamMode
	Method, Body, Base64 string
	JSON                 json.RawMessage
	Headers, Form        map[string]string
	Timeout              float64
}

func (h *host) httpAPI(rt *moejs.Runtime, source Source) map[string]any {
	method := func(verb string, mode streamMode) moejs.NativeFunc {
		return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			cb := moejs.Arg(args, 2)
			r, err := h.prepare(rt, moejs.Arg(args, 0), moejs.Arg(args, 1), verb)
			if err != nil {
				// Even a denied request must be catchable with Promise.catch.
				h.problem = err
				reason, ok := rt.ThrownValue(err)
				if !ok {
					return moejs.Undefined(), err
				}
				promise, _, reject := rt.NewPromise()
				return promise, reject(reason)
			}
			if mode == sseEvents || (source == SourceBob && !cb.IsUndefined()) {
				r.mode = mode
			}
			if r.Method == "" {
				r.Method = http.MethodGet
				if r.mode == sseEvents {
					r.Method = http.MethodPost
				}
			}
			return h.send(r, cb), nil
		}
	}
	return map[string]any{
		"get": method(http.MethodGet, noStream), "post": method(http.MethodPost, noStream),
		"request": method("", rawChunks), "sse": method("", sseEvents),
	}
}

func (h *host) prepare(rt *moejs.Runtime, address, options moejs.Value, verb string) (request, error) {
	var r request
	h.requests++
	if h.requests > 64 || h.pending >= 4 {
		return r, tooLarge
	}
	if !address.IsString() {
		return r, denied
	}
	r.url = address.String()
	u, err := url.Parse(r.url)
	if err != nil {
		return r, denied
	}
	origin, err := originOf(u)
	if err != nil {
		return r, denied
	}
	if !options.IsUndefined() {
		err = rt.UnmarshalWith(options, &r, moejs.DecodeOptions{MaxBytes: maxRequestBytes})
		if errors.Is(err, moejs.ErrTooLarge) || errors.Is(err, moejs.ErrMemoryLimit) {
			return r, tooLarge
		}
		if err != nil {
			return r, failed
		}
	}
	if verb != "" {
		r.Method = verb
	}
	h.bytes += len(r.url) + len(r.Method) + len(r.Body) + len(r.JSON) + len(r.Base64)
	for k, v := range r.Headers {
		h.bytes += len(k) + len(v)
	}
	for k, v := range r.Form {
		h.bytes += len(k) + len(v)
	}
	if h.bytes > maxRequestBytes || h.pending >= 4 {
		return r, tooLarge
	}
	h.timeout.extendBatch(r.Timeout)
	if err := h.authorize(origin); err != nil {
		return r, err
	}
	return r, nil
}

func (h *host) send(r request, cb moejs.Value) moejs.Value {
	promise, settle := h.loop.NewPromise()
	h.pending++
	h.work.Go(func() {
		data, err := h.fetch(r, cb)
		settle(func(rt *moejs.Runtime) (moejs.Value, error) {
			h.pending--
			if err != nil {
				h.problem = err
				return moejs.Undefined(), err
			}
			if text, ok := data["text"].(string); ok {
				value, err := responseValue(rt, text)
				if err != nil {
					return moejs.Undefined(), err
				}
				data["data"] = value
			}
			return rt.FromGo(data)
		})
	})
	return promise
}

func responseValue(rt *moejs.Runtime, text string) (moejs.Value, error) {
	v, err := rt.ParseJSONString(text)
	if err != nil && !errors.Is(err, moejs.ErrMemoryLimit) && !errors.As(err, new(*moejs.InterruptedError)) {
		return moejs.String(text), nil
	}
	return v, err
}

func (h *host) fetch(r request, cb moejs.Value) (map[string]any, error) {
	ctx := h.ctx
	if r.Timeout > 0 && r.Timeout < StreamTimeout.Seconds() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(r.Timeout*float64(time.Second)))
		defer cancel()
	}
	data, err := h.doRequest(ctx, r, cb)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return nil, context.DeadlineExceeded
	}
	return data, err
}

func (h *host) doRequest(ctx context.Context, r request, cb moejs.Value) (map[string]any, error) {
	body := []byte(r.Body)
	if r.JSON != nil {
		body = r.JSON
	}
	if r.Base64 != "" {
		var err error
		body, err = base64.StdEncoding.DecodeString(r.Base64)
		if err != nil {
			return nil, failed
		}
	}
	if r.Form != nil {
		values := url.Values{}
		for k, v := range r.Form {
			values.Set(k, v)
		}
		body = []byte(values.Encode())
	}
	if r.Method != "POST" && r.Method != "GET" {
		return nil, failed
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.url, bytes.NewReader(body))
	if err != nil {
		return nil, failed
	}
	if r.JSON != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	if r.Form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, failed
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, denied
	}
	headers := map[string]any{}
	for k := range resp.Header {
		headers[k] = resp.Header.Get(k)
	}
	out := map[string]any{"status": resp.StatusCode, "headers": headers}
	reader := io.LimitReader(resp.Body, maxResponseBytes+1)
	if r.mode != noStream {
		if r.mode == sseEvents && resp.StatusCode >= 400 {
			return nil, failed
		}
		err := readStream(reader, r.mode, func(data string) error { return h.deliver(ctx, cb, r.mode, data) })
		return out, err
	}
	b, err := io.ReadAll(reader)
	if err != nil {
		return nil, failed
	}
	if len(b) > maxResponseBytes {
		return nil, tooLarge
	}
	out["text"] = string(b)
	out["base64"] = base64.StdEncoding.EncodeToString(b)
	return out, nil
}
