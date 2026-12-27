package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf8"

	"sotto/internal/ocr/pipeline"
)

const manifest = `{"id":"test","name":"测试","version":"1.0.1","apiVersion":1,"capabilities":["translate"]}`

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for k, v := range files {
		header := &zip.FileHeader{Name: k, Method: zip.Deflate}
		if k == "link.js" {
			header.SetMode(os.ModeSymlink | 0777)
		}
		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func install(t *testing.T, files map[string]string, network string) Binding {
	t.Helper()
	p, err := parse(archive(t, files), SourceSotto, "0.4.5")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.compile(); err != nil {
		t.Fatal(err)
	}
	Publish(p.Prefix(), p, network)
	t.Cleanup(Close)
	return p.Bind("")
}

func native(t *testing.T, script, network string) Binding {
	t.Helper()
	return install(t, map[string]string{"manifest.json": manifest, "index.js": script}, network)
}

func TestArchiveAndModuleBoundary(t *testing.T) {
	// Reject malformed updates before changing the active code or its grant.
	current := native(t, `export function translate(){return "original"}`, "")
	dir := t.TempDir()
	p := current.Package("translate")
	if err := p.Store(dir); err != nil {
		t.Fatal(err)
	}
	installed := Installation{Metadata: p.Metadata()}
	file := filepath.Join(dir, "update.sottoplugin")
	reject := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(file, "0.9.0"); err == nil {
			t.Fatal("bad package accepted")
		}
	}
	reject([]byte("broken"))
	// Only users can opt into unrestricted destinations.
	for _, pattern := range []string{"*", "*.example.com", "https://*.example.com:8443"} {
		m := strings.Replace(manifest, "{", fmt.Sprintf(`{"permissions":{"network":[%q]},`, pattern), 1)
		reject(archive(t, map[string]string{"manifest.json": m, "index.js": `export function translate(){}`}))
	}
	for _, bad := range []string{"../x", "x/../index.js", "/abs", "C:/x", "a\\b", "NUL.js", "link.js", "INDEX.JS", "bad./a.js"} {
		reject(archive(t, map[string]string{"manifest.json": manifest, "index.js": `export function translate(){}`, bad: "x"}))
	}
	for _, m := range []string{"{}", strings.Replace(manifest, "test", "../bad", 1), strings.Replace(manifest, "Version\":1", "Version\":2", 1), strings.Replace(manifest, "{", `{"minSottoVersion":"0.10.0",`, 1)} {
		reject(archive(t, map[string]string{"manifest.json": m, "index.js": `export function translate(){}`}))
	}
	for _, spec := range []string{"/test.js", "./missing.js", "../test.js", "https://example.org", "node:fs", "npm"} {
		reject(archive(t, map[string]string{"manifest.json": manifest, "index.js": fmt.Sprintf("import %q;export function translate(){}", spec)}))
	}
	reject(archive(t, map[string]string{"manifest.json": manifest}))
	reject(archive(t, map[string]string{"manifest.json": manifest, "index.js": strings.Repeat(" ", (2<<20)+1) + `export function translate(){}`}))
	many := map[string]string{"manifest.json": manifest, "index.js": `export function translate(){}`}
	for i := range 255 {
		many[fmt.Sprint(i)] = ""
	}
	reject(archive(t, many))
	if _, err := installed.Load(dir, "dev"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, archiveName(p.Digest, SourceSotto)), archive(t, many), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := installed.Load(dir, "dev"); err == nil {
		t.Fatal("modified archive loaded")
	}
	got, err := current.Run(t.Context(), "translate", nil, nil, nil)
	if err != nil || got.Text != "original" {
		t.Fatal(got, err)
	}
}

// A typo in optional fields used to silently change the permissions or
// credential requirements shown to the installer.
func TestNativeManifestFieldNames(t *testing.T) {
	for _, tc := range []struct{ field, extra string }{
		{"source", `"source":"bob"`},
		{"limits", `"limits":{"tts":{"maxChars":150}}`},
		{"api_version", `"api_version":1`},
		{"minSottoversion", `"minSottoversion":"9.0.0"`},
		{"Network", `"permissions":{"Network":["api.example"]}`},
		{"requried", `"settings":{"token":{"type":"secret","label":"Token","requried":true}}`},
		{"Value", `"settings":{"mode":{"type":"select","label":"Mode","options":[{"Value":"fast"}]}}`},
	} {
		raw := archive(t, map[string]string{
			"manifest.json": strings.Replace(manifest, "{", "{"+tc.extra+",", 1),
			"index.js":      "export function translate(){}",
		})
		if _, err := parse(raw, SourceSotto, "1.0.0"); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("expected a diagnostic for %q, got %v", tc.field, err)
		}
	}
}

// The archive format owns the namespace. Persisted IDs must remain stable
// even if the display names of the two sources change.
func TestPluginArchiveSource(t *testing.T) {
	dir := t.TempDir()
	prefixes := map[Source]string{
		SourceSotto: "plugin-78465208df44af3f4dfd8c5cdecd730a-",
		SourceBob:   "plugin-4e996796a245a29840a7c888430065a2-",
	}
	for source, files := range map[Source]map[string]string{
		SourceSotto: {
			"manifest.json": manifest,
			"index.js":      "export function translate(){}",
		},
		SourceBob: {
			"info.json": `{"identifier":"test","name":"Demo","version":"1","category":"translate","source":"sotto"}`,
			"main.js":   "function translate(){}",
		},
	} {
		p, err := parse(archive(t, files), source, "dev")
		if err != nil || p.Source != source {
			t.Fatalf("wrong archive source for %s: %v", source, err)
		}
		if p.Prefix() != prefixes[source] || !p.Bind("").Valid(prefixes[source]+strings.Repeat("A", 26)) {
			t.Fatalf("account IDs for %s no longer match their saved binding", source)
		}
		if err := p.Store(dir); err != nil {
			t.Fatal(err)
		}
		g := Installation{Metadata: p.Metadata()}
		if loaded, err := g.Load(dir, "dev"); err != nil || loaded.Metadata() != p.Metadata() {
			t.Fatalf("cannot reload %s: %v", source, err)
		}
		g.Source = "unknown"
		if _, err := g.Load(dir, "dev"); err == nil {
			t.Fatal("unknown source selected an installed archive")
		}
	}
}

func TestModulesAndIsolation(t *testing.T) {
	// A cached module must not retain mutable state or another account's key.
	b := install(t, map[string]string{
		"manifest.json":  strings.Replace(manifest, "{", `{"settings":{"key":{"label":"Key","type":"secret"}},`, 1),
		"index.js":       `export {translate} from "./lib/request.js"`,
		"lib/request.js": `import {format} from "../utils.js";let count=0;export async function translate({text},ctx){return {text:await format(text,ctx.settings,++count),detectedLang:"en"}}`,
		"utils.js":       `export async function format(t,s,n){return [t,s.key,n,typeof s.foreign,typeof require].join("|")}`,
		"unused.js":      "invalid syntax !!!",
	}, "")
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			key := fmt.Sprint(i)
			r, err := b.Run(t.Context(), "translate", map[string]any{"text": "你好🌍"}, map[string]string{"key": key, "foreign": "secret"}, nil)
			if err != nil || r.Text != "你好🌍|"+key+"|1|undefined|undefined" || r.DetectedLang != "en" {
				t.Errorf("%+v %v", r, err)
			}
		})
	}
	wg.Wait()
	newer := native(t, `export function translate(){return "updated"}`, "")
	if _, err := b.Run(t.Context(), "translate", nil, nil, nil); err == nil {
		t.Fatal("stale code ran")
	}
	if r, err := newer.Run(t.Context(), "translate", nil, nil, nil); err != nil || r.Text != "updated" {
		t.Fatal(r, err)
	}
}

func TestRuntimeLimits(t *testing.T) {
	for _, body := range []string{`return eval("1")`, `throw Error("private")`, `return "x".repeat(262145)`, `return new ArrayBuffer(120*1024*1024)`, `return await import("./other.js")`} {
		b := native(t, "export async function translate(){"+body+"}", "")
		if _, err := b.Run(t.Context(), "translate", nil, nil, nil); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal(body, err)
		}
	}
	b := native(t, `export function translate(){for(;;){}}`, "")
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer cancel()
	if _, err := b.Run(ctx, "translate", nil, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// The probe skips layout, so the host must reject results the screenshot
// pipeline cannot process before reporting success.
func TestOCRLineLimit(t *testing.T) {
	b := install(t, map[string]string{
		"manifest.json": strings.Replace(manifest, "translate", "ocr", 1),
		"index.js":      `export function ocr({count}) { return {lines: Array.from({length: count}, () => ({text: "line"}))} }`,
	}, "")
	run := func(count int) (Result, error) {
		return b.Run(t.Context(), "ocr", map[string]any{"count": count}, nil, nil)
	}
	if result, err := run(pipeline.MaxLayoutLines); err != nil || len(result.Lines) != pipeline.MaxLayoutLines {
		t.Fatalf("at limit: %d lines, %v", len(result.Lines), err)
	}
	if _, err := run(pipeline.MaxLayoutLines + 1); !errors.Is(err, tooLarge) {
		t.Fatalf("above limit: %v", err)
	}
}

func TestHTTPAndStreaming(t *testing.T) {
	// Approval applies to exact origins and never follows a redirect, even to
	// another path on an allowed server.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/leak", 302)
		case "/post":
			if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Key") != "key" {
				t.Error("request damaged")
			}
			io.WriteString(w, `{"value":"ok"}`)
		case "/sse":
			io.WriteString(w, "data: {\"delta\":\"你\"}\r\n\r\ndata: {\"delta\":\"好\"}\n\ndata: [DONE]\n\n")
		case "/big":
			io.WriteString(w, strings.Repeat("x", (4<<20)+1))
		default:
			t.Error("unexpected destination")
		}
	}))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){
 if (!url.endsWith("/sse"))return (await ctx.http.get(url)).text
 const res=await ctx.http.post(url.replace("/sse","/post"),{json:{hello:1},headers:{"X-Key":"key"}})
 ctx.emit(res.data.value)
 await ctx.http.sse(url,{json:{}},event=>ctx.emit(event.delta))
 }`, server.URL)
	for _, path := range []string{"https://unauthorized.example", "http://127.0.0.1:1", server.URL + "/redirect", server.URL + "/big"} {
		if _, err := b.Run(t.Context(), "translate", map[string]any{"url": path}, nil, nil); err == nil {
			t.Fatal(path)
		}
	}
	var updates []string
	r, err := b.Run(t.Context(), "translate", map[string]any{"url": server.URL + "/sse"}, nil, func(text string) { updates = append(updates, text) })
	if err != nil || r.Text != "ok你好" || !slices.Equal(updates, []string{"ok", "ok你", "ok你好"}) || calls.Load() != 4 {
		t.Fatal(r, err, updates, calls.Load())
	}
}

func TestRevokeInFlight(t *testing.T) {
	// Revoking a plugin must cancel the transport, not just ignore its result.
	started, closed := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(closed)
	}))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){return (await ctx.http.get(url)).text}`, server.URL)
	done := make(chan error, 1)
	go func() {
		_, err := b.Run(t.Context(), "translate", map[string]any{"url": server.URL}, nil, nil)
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	Publish(b.Prefix(), nil, "")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	<-closed
}

func exampleFiles(t *testing.T, name string) map[string]string {
	t.Helper()
	dir := filepath.Join("..", "..", "examples", "plugins", name)
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		files[filepath.ToSlash(name)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Bing varies the page ID prefix and may expire a session mid-translation.
func TestMicrosoftExample(t *testing.T) {
	first := strings.Repeat("🌍", 999)
	var sessions, posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/translator":
			fmt.Fprintf(w, `IG:"ABC", data-iid="SERP.5023" var params_AbusePreventionHelper = [123,"token%d",3600000];`, sessions.Add(1))
		case "/ttranslatev3":
			if r.URL.Query().Get("IID") != "SERP.5023" || r.URL.Query().Get("IG") != "ABC" || r.PostFormValue("fromLang") != "auto-detect" || r.PostFormValue("to") != "zh-Hans" || r.PostFormValue("key") != "123" {
				t.Error("invalid Bing request")
			}
			switch posts.Add(1) {
			case 1:
				io.WriteString(w, `{"statusCode":205}`)
				return
			case 2:
				if r.PostFormValue("text") != first {
					t.Error("invalid first segment")
				}
			case 3:
				if r.PostFormValue("text") != "hello" {
					t.Error("missing final segment")
				}
			default:
				t.Error("unexpected extra request")
			}
			if r.PostFormValue("token") != "token2" {
				t.Error("stale token")
			}
			io.WriteString(w, `[{"translations":[{"text":"你好"}],"detectedLanguage":{"language":"en"}}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	files := exampleFiles(t, "microsoft")
	files["index.js"] = strings.ReplaceAll(files["index.js"], "https://cn.bing.com", server.URL)
	b := install(t, files, server.URL)
	res, err := b.Run(t.Context(), "translate", map[string]any{"text": first + "\nhello", "from": "auto", "to": "zh-HANS"}, nil, nil)
	if err != nil || res.Text != "你好\n你好" || res.DetectedLang != "en" {
		t.Fatal(res, err)
	}
}

// Exercise the documented packages through the same bridge as imported ZIPs.
func TestExamples(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing test authorization")
		}
		body := string(data)
		switch {
		case strings.Contains(body, `"stream":true`):
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: [DONE]\n\n")
		case strings.Contains(body, `"stream":false`):
			io.WriteString(w, `{"choices":[{"message":{"content":"你好"}}]}`)
		case strings.Contains(body, "data:image/png;base64,YWJj"):
			io.WriteString(w, `{"choices":[{"message":{"content":"first\nsecond"}}]}`)
		default:
			t.Error("invalid example payload")
		}
	}))
	defer server.Close()
	for _, capability := range []string{"translate", "ocr"} {
		files := exampleFiles(t, capability)
		b := install(t, files, server.URL)
		for _, stream := range []string{"true", "false"} {
			input := map[string]any{"text": "hello", "from": "auto", "to": "zh-HANS"}
			settings := map[string]string{"endpoint": server.URL}
			want := "你好"
			if capability == "ocr" {
				input = map[string]any{"image": map[string]any{"mimeType": "image/png", "base64": "YWJj"}}
				want = "first\nsecond"
			} else {
				settings["stream"] = stream
			}
			b = b.WithValues(Encode(settings))
			res, err := b.Run(t.Context(), capability, input, map[string]string{"apiKey": "test"}, nil)
			if err != nil || res.Text != want {
				t.Fatal(capability, stream, res, err)
			}
			if capability == "ocr" {
				break
			}
		}
	}
}

func TestOptionalHooks(t *testing.T) {
	b := native(t, `export function languages(){return ["en","ja"]}
 export async function validate(ctx){return ctx.settings !== undefined}
 export function translate(){return "ok"}`, "")
	if handled, err := b.Probe(t.Context(), "translate", nil); !handled || err != nil {
		t.Fatal(handled, err)
	}
	if _, err := b.Run(t.Context(), "translate", map[string]any{"from": "en", "to": "fr"}, nil, nil); err != ErrDirection {
		t.Fatal(err)
	}
}

func TestOriginRules(t *testing.T) {
	for _, url := range []string{"http://example.com", "https://user:pass@example.com", "*example.com", "https://169.254.169.254", "https://example.com/path", "file:///tmp/path"} {
		if _, err := Origins(url); err == nil {
			t.Fatal("allowed", url)
		}
	}
	origins, err := Origins("API.example.com, http://localhost:1234, http://192.168.1.2:1234")
	if err != nil || !slices.Equal(origins, []string{"https://api.example.com", "http://localhost:1234", "http://192.168.1.2:1234"}) {
		t.Fatal(origins, err)
	}
}

// Cancellation from the first update must stop later publications, while
// keeping the already visible text for the incomplete result.
func TestCancelStreaming(t *testing.T) {
	b := native(t, `export function translate(_,ctx){ctx.emit("first");ctx.emit("second");return "final"}`, "")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var updates []string
	res, err := b.Run(ctx, "translate", nil, nil, func(s string) { updates = append(updates, s); cancel() })
	if !errors.Is(err, context.Canceled) || res.Text != "first" || !slices.Equal(updates, []string{"first"}) {
		t.Fatal(res, updates, err)
	}
}

// A failed response must not appear as a partial translation, and an exception
// raised by a stream handler must reject the request instead of losing the error.
func TestStreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/denied" {
			w.WriteHeader(http.StatusForbidden)
		}
		io.WriteString(w, "data: first\n\ndata: second\n\n")
	}))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx) {
		await ctx.http.sse(url, {}, text=>{
			ctx.emit(text)
			if (url.endsWith("/throw")) throw Error("private")
		})
		return "done"
	}`, server.URL)
	for _, tc := range []struct{ path, want string }{{"/denied", ""}, {"/throw", "first"}} {
		var published string
		r, err := b.Run(t.Context(), "translate", map[string]any{"url": server.URL + tc.path}, nil, func(text string) { published = text })
		if err == nil || strings.Contains(err.Error(), "private") || published != tc.want || r.Text != tc.want {
			t.Errorf("%s: published %q, final %q, error %v", tc.path, published, r.Text, err)
		}
	}
}

// Options must never override the validated URL, and callers must be able
// to use .catch even if the request fails before a transport is started.
func TestHTTPOptionsAndRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/form":
			if string(body) != "k=a+b" || r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Error("wrong form", string(body))
			}
		case "/binary":
			if string(body) != "abc" || r.Method != "POST" {
				t.Error("wrong binary request")
			}
		case "/text":
			if string(body) != "body" || r.Method != "POST" {
				t.Error("wrong text request")
			}
		default:
			t.Error("unapproved URL", r.URL.Path)
		}
		io.WriteString(w, "plain")
	}))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx) {
		const blocked = await ctx.http.get("https://unauthorized.example").catch(()=>"denied")
		const form = await ctx.http.post(url+"/form",{url:url+"/override",method:"GET",form:{k:"a b"}})
		const data = await ctx.http.request(url+"/binary",{method:"POST",base64:"YWJj"})
		const text = await ctx.http.post(url+"/text",{body:"body"})
		return [blocked,form.data,data.base64,text.text].join("|")
	}`, server.URL)
	res, err := b.Run(t.Context(), "translate", map[string]any{"url": server.URL}, nil, nil)
	if err != nil || res.Text != "denied|plain|cGxhaW4=|plain" {
		t.Fatal(res, err)
	}
}

func TestStreamFraming(t *testing.T) {
	// Arbitrary read boundaries may split a rune or a CRLF. Bob needs the
	// original framing while native callbacks expect one value per event.
	const payload = ": 忽略\r\ndata:  你\r\ndata: 好\r\n\r\ndata: [DONE]\n\ndata: 尾"
	for _, mode := range []streamMode{sseEvents, rawChunks} {
		var parts []string
		err := readStream(iotest.OneByteReader(strings.NewReader(payload)), mode, func(s string) error {
			if !utf8.ValidString(s) {
				t.Error("split rune")
			}
			parts = append(parts, s)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if mode == sseEvents && !slices.Equal(parts, []string{" 你\n好", "尾"}) || mode == rawChunks && strings.Join(parts, "") != payload {
			t.Fatal(mode, parts)
		}
	}
}

// An update of the authorization alone must retire a whole job, even when
// it is waiting between chunks and no runtime is currently in use.
func TestNetworkChangeCancelsWholeJob(t *testing.T) {
	b := native(t, `export function translate(){return "ok"}`, "api.example.com")
	ctx, stop := Watch(t.Context(), b.Prefix()+"account")
	defer stop()
	other, end := Watch(t.Context(), (Manifest{Source: SourceSotto, ID: "other"}).Prefix()+"account")
	defer end()
	p := b.Package("translate")
	Publish(b.Prefix(), p, "")
	if ctx.Err() != context.Canceled || other.Err() != nil || p.NetworkAllowed() {
		t.Fatal("wrong job canceled")
	}
}

// Discovery may discard ZIP contents. The first call must verify the actual
// bytes it compiles, even if the replacement has the same plugin identity.
func TestInstalledArchiveChangedBeforeFirstUse(t *testing.T) {
	dir := t.TempDir()
	first := native(t, `export function translate(){return "first"}`, "").Package("translate")
	if err := first.Store(dir); err != nil {
		t.Fatal(err)
	}
	g := Installation{Metadata: first.Metadata()}
	loaded, err := g.Load(dir, "dev")
	if err != nil {
		t.Fatal(err)
	}
	Publish(g.Prefix(), loaded, "")
	b := loaded.Bind("")
	other := archive(t, map[string]string{"manifest.json": manifest, "index.js": `export function translate(){return "other"}`})
	if err := os.WriteFile(filepath.Join(dir, archiveName(g.Digest, SourceSotto)), other, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Run(t.Context(), "translate", nil, nil, nil); err == nil || got.Text != "" {
		t.Fatalf("changed archive accepted: %v, %v", got, err)
	}
}

// A single entry must never turn into multiple permissions or credentials
// when it is converted to the comparable representation.
func TestPluginArrayBoundaries(t *testing.T) {
	for _, network := range []string{
		`"api.example"`,
		`["api.example, cdn.example"]`,
		`["api.example, *"]`,
		`["https://api.example/path?token=private"]`,
	} {
		raw := fmt.Sprintf(`{"source":"bob","id":"test","digest":%q,"network":%s}`, strings.Repeat("a", 64), network)
		var g Installation
		if err := json.Unmarshal([]byte(raw), &g); err == nil {
			t.Errorf("accepted invalid grant %s", raw)
		}
	}
	for _, raw := range []string{
		`{"secrets":"apiKey"}`,
		`{"secrets":["apiKey token"]}`,
		`{"secrets":[""]}`,
	} {
		var b Binding
		if err := json.Unmarshal([]byte(raw), &b); err == nil {
			t.Errorf("accepted invalid credential names %s", raw)
		}
	}
}

// Account equality controls credential reuse, so decoding an existing
// profile must preserve identity while editing a clone must isolate it.
func TestBindingSnapshots(t *testing.T) {
	p := &Package{Digest: strings.Repeat("a", 64), Manifest: Manifest{Source: SourceSotto, ID: "test", Name: "Demo", Version: "1", Settings: map[string]Field{"model": {Type: "text"}, "key": {Type: "secret"}}}}
	initial := p.Bind(Encode(map[string]string{"model": "small"}))
	id := p.Prefix() + strings.Repeat("A", 26)
	raw := fmt.Sprintf(`{"id":"test","source":"sotto","name":"Demo","version":"1","digest":%q,"secrets":["key"],"values":{"model":"small"}}`, p.Digest)
	var restored Binding
	if err := json.Unmarshal([]byte(raw), &restored); err != nil || restored != initial || !restored.Valid(id) {
		t.Fatal("account changed after restore", err)
	}
	edited := restored.WithValues(Encode(map[string]string{"model": "large"}))
	if edited == restored || restored.Data().Values.Map()["model"] != "small" || !edited.Valid(id) {
		t.Fatal("edit was not isolated")
	}
	if edited.WithValues(Encode(map[string]string{"key": "secret"})).Valid(id) {
		t.Fatal("allowed a secret in ordinary settings")
	}
}

func TestSpeechResults(t *testing.T) {
	// URL results must go through the same grant check as requests initiated by a script.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/clip", 302)
			return
		}
		io.WriteString(w, "ID3sample")
	}))
	defer server.Close()
	b := install(t, map[string]string{
		"manifest.json": strings.Replace(manifest, `["translate"]`, `["translate","ocr","tts"]`, 1),
		"index.js": `export function translate(){};export function ocr(){}
 export function languages(){return ["en"]}
 export function voices(ctx){return [{id:"x",name:"Test",lang:"en"}]}
 export function tts({text,voice,rate}){
 if(voice!=="x"||rate!==1.2)throw Error()
 if(text==="large")return {type:"base64",value:"SUQz"+"YWFh".repeat(400000)}
 if(text==="invalid")return {type:"base64",value:"YmFkIQ=="}
 return {type:"url",value:text}
 }`,
	}, "")
	run := func(text, lang string) (Result, error) {
		return b.Run(t.Context(), "tts", map[string]any{"text": text, "lang": lang, "voice": "x", "rate": 1.2}, nil, nil)
	}
	if _, err := run(server.URL, "en"); err == nil || calls.Load() != 0 {
		t.Fatal("unapproved audio download")
	}
	p := b.Package("tts")
	Publish(p.Prefix(), p, server.URL)
	for _, input := range []string{server.URL + "/redirect", "invalid"} {
		if _, err := run(input, "en"); err == nil {
			t.Fatal("accepted invalid clip", input)
		}
	}
	if _, err := run(server.URL, "fr"); err == nil {
		t.Fatal("unsupported language")
	}
	r, err := run(server.URL, "en")
	if err != nil || string(r.Audio) != "ID3sample" || calls.Load() != 2 {
		t.Fatal(err, calls.Load(), string(r.Audio))
	}
	r, err = run("large", "en")
	if err != nil || len(r.Audio) != 1200003 {
		t.Fatal("truncated audio", len(r.Audio), err)
	}
	r, err = b.Run(t.Context(), "tts", map[string]any{"voices": true}, nil, nil)
	if err != nil || len(r.Voices) != 1 || r.Voices[0].ID != "x" || !p.HasVoices() {
		t.Fatal(r.Voices, err)
	}
}

func TestElevenLabsExample(t *testing.T) {
	// The sample must pass raw MP3 through the host even when the body isn't valid UTF-8.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") != "example" {
			t.Error("missing key")
		}
		switch r.URL.Path {
		case "/v2/voices":
			io.WriteString(w, `{"voices":[{"voice_id":"alice","name":"Alice"}]}`)
		case "/v1/text-to-speech/alice":
			body, _ := io.ReadAll(r.Body)
			if !bytes.Contains(body, []byte(`"speed":1.2`)) || !bytes.Contains(body, []byte("hello")) {
				t.Error("missing speed or text")
			}
			w.Write([]byte{0xff, 0xfb, 0x90, 0x44})
		default:
			t.Error("wrong path", r.URL.Path)
		}
	}))
	defer server.Close()
	files := exampleFiles(t, "elevenlabs")
	files["index.js"] = strings.ReplaceAll(files["index.js"], "https://api.elevenlabs.io", server.URL)
	b := install(t, files, server.URL)
	credentials := map[string]string{"apiKey": "example"}
	list, err := b.Run(t.Context(), "tts", map[string]any{"voices": true}, credentials, nil)
	if err != nil || len(list.Voices) != 1 {
		t.Fatal(err, list.Voices)
	}
	res, err := b.Run(t.Context(), "tts", map[string]any{"text": "hello", "voice": list.Voices[0].ID, "rate": 2.0}, credentials, nil)
	if err != nil || !bytes.Equal(res.Audio, []byte{0xff, 0xfb, 0x90, 0x44}) {
		t.Fatal(res.Audio, err)
	}
}

func TestManifestCapabilities(t *testing.T) {
	// Object and shorthand declarations must resolve identically, even when reloaded from disk.
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`["translate","ocr","tts"]`, 400},
		{`{"tts":{},"ocr":{},"translate":{}}`, 400},
		{`{"translate":{},"ocr":{},"tts":{"maxChars":150}}`, 150},
		{`{"translate":{},"ocr":{},"tts":{"maxChars":1}}`, 1},
		{`{"translate":{},"ocr":{},"tts":{"maxChars":400}}`, 400},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			doc := strings.Replace(manifest, `["translate"]`, tc.raw, 1)
			b := install(t, map[string]string{
				"manifest.json": doc,
				"index.js":      `export function translate(){} export function ocr(){} export function tts(){}`,
			}, "")
			p := b.Package("tts")
			if p == nil || b.Package("translate") != p || b.Package("ocr") != p || p.Capabilities.TTS.MaxChars != tc.want {
				t.Fatal("incorrect capabilities after installation")
			}
			dir := t.TempDir()
			if err := p.Store(dir); err != nil {
				t.Fatal(err)
			}
			inst := Installation{Metadata: p.Metadata()}
			reloaded, err := inst.Load(dir, "dev")
			if err != nil || !reloaded.Has("tts") || reloaded.Capabilities.TTS.MaxChars != tc.want {
				t.Fatalf("lost speech limit on reload: %v", err)
			}
		})
	}
}

func TestInvalidManifestCapabilities(t *testing.T) {
	// Never ignore a typo, a null option or a duplicate that could change the effective limit.
	for _, raw := range []string{
		`[]`, `{}`, `null`, `"tts"`, `["tts","tts"]`, `["unknown"]`, `["tts",{}]`, `[{"tts":{}}]`,
		`{"tts":{},"tts":{}}`, `{"unknown":{}}`, `{"TTS":{}}`, `{"tts":true}`, `{"tts":[]}`, `{"ocr":{},"tts":null}`,
		`{"translate":{"maxChars":7}}`, `{"ocr":{"maxChars":7}}`, `{"tts":{"maxChars":0}}`,
		`{"tts":{"maxChars":401}}`, `{"tts":{"maxChars":1.5}}`, `{"tts":{"maxChars":null}}`,
		`{"tts":{"maxChars":"1"}}`, `{"tts":{"maxChars":1,"maxChars":2}}`,
	} {
		doc := strings.Replace(manifest, `["translate"]`, raw, 1)
		if _, err := parse(archive(t, map[string]string{"manifest.json": doc, "index.js": ""}), SourceSotto, "dev"); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestCapabilityOptionTypo(t *testing.T) {
	// Report the actual misspelled option even through the custom decoder.
	doc := strings.Replace(manifest, `["translate"]`, `{"tts":{"maxChar":2}}`, 1)
	_, err := parse(archive(t, map[string]string{"manifest.json": doc, "index.js": ""}), SourceSotto, "dev")
	if err == nil || !strings.Contains(err.Error(), "maxChar") {
		t.Fatalf("missing diagnostic for maxChar: %v", err)
	}
}

func TestCapabilityExports(t *testing.T) {
	// An object declaration must require every named export before installation.
	doc := strings.Replace(manifest, `["translate"]`, `{"translate":{},"tts":{"maxChars":50}}`, 1)
	p, err := parse(archive(t, map[string]string{"manifest.json": doc, "index.js": "export function translate(){}"}), SourceSotto, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if p.compile() == nil {
		t.Fatal("missing tts export accepted")
	}
}
