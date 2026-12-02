package mdict

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sotto/internal/mdict/mdicttest"
)

func TestLookupMDX(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(CloseAll)
	path := filepath.Join(dir, "dict.mdx")
	if err := mdicttest.WriteMDX(path, []mdicttest.Entry{
		{Key: "apple", Data: []byte("<p>apple</p>")},
		{Key: "apples", Data: []byte("@@@LINK=apple")},
		{Key: "a r", Data: []byte("<p>a r</p>")},
		{Key: "classical", Data: []byte("<p>classical</p>")},
	}); err != nil {
		t.Fatal(err)
	}
	dict, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := dict.Lookup("  Apple ")
	if err != nil || entry.Key != "apple" || entry.HTML != "<p>apple</p>" {
		t.Fatalf("lookup apple = %+v, %v", entry, err)
	}
	if _, err := dict.Lookup("a-r"); err != nil {
		t.Fatalf("strip-key lookup = %v", err)
	}
	if entry, err := dict.Lookup("apples"); err != nil || entry.Key != "apple" || entry.HTML != "<p>apple</p>" {
		t.Fatalf("redirected lookup = %+v, %v", entry, err)
	}
	if _, err := dict.Lookup("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing lookup = %v", err)
	}
}

func TestLookupMDDResource(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(CloseAll)
	path := filepath.Join(dir, "dict.mdd")
	if err := mdicttest.WriteMDD(path, []mdicttest.Entry{
		{Key: `\apple.mp3`, Data: []byte("sound")},
		{Key: `\css\style.css`, Data: []byte("body{}")},
	}); err != nil {
		t.Fatal(err)
	}
	dict, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, key, err := dict.LookupResource("apple.mp3")
	if err != nil || string(data) != "sound" || key != `\apple.mp3` {
		t.Fatalf("lookup sound = %q %q %v", data, key, err)
	}
	data, _, err = dict.LookupResource("css/style.css")
	if err != nil || string(data) != "body{}" {
		t.Fatalf("lookup css = %q %v", data, err)
	}
}

func TestHandlerServesEntryAndAssets(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(CloseAll)
	mdxPath := filepath.Join(dir, "dict.mdx")
	mddPath := filepath.Join(dir, "dict.mdd")
	if err := mdicttest.WriteMDX(mdxPath, []mdicttest.Entry{
		{Key: "apple", Data: []byte(`<p>apple</p><a href="entry://classical">classical</a><a href="sound://apple.mp3">sound</a><img src="images/pic.png">`)},
		{Key: "classical", Data: []byte(`<p>classical</p>`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := mdicttest.WriteMDD(mddPath, []mdicttest.Entry{
		{Key: `\apple.mp3`, Data: bytes.Repeat([]byte("a"), 128)},
		{Key: `\images\pic.png`, Data: []byte("png")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "style.css"), []byte("body{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(func() string { return mdxPath })

	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	rec := request("/entry/apple")
	if rec.Code != http.StatusOK {
		t.Fatalf("entry status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<base href="/">`) ||
		!strings.Contains(body, `/entry/classical`) || !strings.Contains(body, `/sound/apple.mp3`) {
		t.Fatalf("entry links were not rewritten: %s", body)
	}
	if rec := request("/entry/missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing entry status = %d", rec.Code)
	}
	if rec := request("/style.css"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/css; charset=utf-8" {
		t.Fatalf("external asset = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := request("/images/pic.png"); rec.Code != http.StatusOK || rec.Body.String() != "png" {
		t.Fatalf("mdd asset = %d %q", rec.Code, rec.Body.String())
	}
	sound := httptest.NewRequest(http.MethodGet, "/sound/apple.mp3", nil)
	sound.Header.Set("Range", "bytes=0-9")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, sound)
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 10 {
		t.Fatalf("range = %d %d", rec.Code, rec.Body.Len())
	}
	if rec := request("/../outside.txt"); rec.Code != http.StatusNotFound {
		t.Fatalf("traversal status = %d", rec.Code)
	}
}

func TestResourceSetFindsCompanionMDD(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(CloseAll)
	mdxPath := filepath.Join(dir, "dict.mdx")
	if err := mdicttest.WriteMDX(mdxPath, []mdicttest.Entry{{Key: "apple", Data: []byte("apple")}}); err != nil {
		t.Fatal(err)
	}
	if err := mdicttest.WriteMDD(filepath.Join(dir, "dict.1.mdd"), []mdicttest.Entry{
		{Key: `\second.mp3`, Data: []byte("second")},
	}); err != nil {
		t.Fatal(err)
	}
	set, err := OpenResourceSet(mdxPath)
	if err != nil {
		t.Fatal(err)
	}
	data, key, ok, err := set.LookupResource("second.mp3")
	if err != nil || !ok || string(data) != "second" || key != `\second.mp3` {
		t.Fatalf("companion = %q %q %t %v", data, key, ok, err)
	}
}
