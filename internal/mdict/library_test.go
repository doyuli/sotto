package mdict

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/adler32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf16"
)

func TestLibraryServesOriginalEntriesAndSplitResources(t *testing.T) {
	// A reader only stores selected paths. Word redirects and asset names
	// with literal hash characters must keep resolving after app restart.
	dir := t.TempDir()
	manifest := filepath.Join(dir, "paths.json")
	source := filepath.Join(dir, "book.mdx")
	writeMDictFixture(t, source, false, "Sample Book", []string{"two words", "word"},
		[]string{"@@@LINK=word", `<link href="book.css"><p>definition<a href="entry://another entry#sense">link</a><a href="sound://clip#1.mp3">play</a><a href="#sense">on page</a></p>`})
	writeMDictFixture(t, filepath.Join(dir, "book.2.mdd"), true, "Resources",
		[]string{`\clip#1.mp3`}, []string{"ID3 audio bytes"})
	if err := os.WriteFile(filepath.Join(dir, "book.css"), []byte(".definition{color:red}"), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := OpenLibrary(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Add(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	lib.Close()
	lib, err = OpenLibrary(manifest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lib.Close)
	if books := lib.Books(); len(books) != 1 || books[0].Path != source {
		t.Fatalf("loaded books = %+v", books)
	}
	book := lib.Books()[0]
	response := serve(t, lib, EntryURL(book.ID, "two words"), "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `href="/?word=another+entry#sense"`) ||
		!strings.Contains(response.Body.String(), `href="/__audio/clip%231.mp3"`) ||
		!strings.Contains(response.Body.String(), `href="#sense"`) || !strings.Contains(response.Body.String(), `href="book.css"`) {
		t.Fatalf("dictionary page response = %d %s", response.Code, response.Body.String())
	}
	// The page canvas and its defaults used to stay light in a dark bubble.
	if body := response.Body.String(); !strings.Contains(body, `<meta name="color-scheme" content="light dark">`) ||
		!strings.Contains(body, `@media (prefers-color-scheme:dark)`) {
		t.Fatal("dictionary page did not opt into system appearance")
	}
	if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "object-src 'none'") || strings.Contains(policy, "https:") {
		t.Fatalf("dictionary content policy = %q", policy)
	}
	if audio := serve(t, lib, Scheme+"://"+book.ID+"/__audio/clip%231.mp3", "bytes=0-2"); audio.Code != http.StatusPartialContent || audio.Body.String() != "ID3" {
		t.Fatalf("audio response = %d %q", audio.Code, audio.Body.String())
	}
	if css := serve(t, lib, Scheme+"://"+book.ID+"/book.css", ""); css.Code != http.StatusOK || !strings.Contains(css.Body.String(), "color:red") {
		t.Fatalf("stylesheet response = %d %q", css.Code, css.Body.String())
	}

	if err := lib.Remove(book.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("removal touched source: %v", err)
	}
	if response := serve(t, lib, EntryURL(book.ID, "word"), ""); response.Code != http.StatusNotFound {
		t.Fatalf("lookup after removal = %d", response.Code)
	}
}

func TestEntryLinksAndAudioWithParentheses(t *testing.T) {
	// Quoted URLs carry the entire headword and filename through navigation.
	dir := t.TempDir()
	source := filepath.Join(dir, "links.mdx")
	writeMDictFixture(t, source, false, "Links", []string{"start", "term (noun)"},
		[]string{`<a href="entry://term (noun)#sense%202">next</a>`, `<a id="sense 2" href='sound://clip (UK).mp3'>play</a>`})
	writeMDictFixture(t, filepath.Join(dir, "links.mdd"), true, "Audio", []string{`\clip (UK).mp3`}, []string{"recording"})
	lib, err := OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	if err := lib.Add(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	origin := Scheme + "://" + lib.Books()[0].ID
	lookup := "/?word=term+%28noun%29"
	if page := serve(t, lib, origin+"/?word=start", ""); !strings.Contains(page.Body.String(), lookup+"#sense%202") {
		t.Fatal(page.Body.String())
	}
	audio := "/__audio/clip%20%28UK%29.mp3"
	if page := serve(t, lib, origin+lookup, ""); !strings.Contains(page.Body.String(), audio) {
		t.Fatal(page.Body.String())
	}
	if res := serve(t, lib, origin+audio, ""); res.Body.String() != "recording" {
		t.Fatal(res.Body.String())
	}
}

func TestEditionNameFromFilename(t *testing.T) {
	// Both Bing editions declare the same title. Keep the edition visible on cards and in history.
	book := Book{Title: "简明英汉必应版", Path: "简明英汉必应版-去音标.mdx"}
	if got := book.DisplayName(); got != "简明英汉必应版-去音标" {
		t.Fatal(got)
	}
}

func TestCaseSensitiveHeadwords(t *testing.T) {
	// A case-sensitive dictionary must not resolve an absent spelling to its lowercase neighbor.
	source := filepath.Join(t.TempDir(), "terms.mdx")
	writeMDictFixture(t, source, false, "Terms", []string{"Go", "go"}, []string{"language", "verb"}, `KeyCaseSensitive="Yes"`)
	a, err := Open(t.Context(), source, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for word, want := range map[string]string{"Go": "language", "go": "verb", "GO": ""} {
		entries, err := a.articles(t.Context(), word)
		if err != nil || strings.Join(entries, ",") != want {
			t.Errorf("lookup %q = %v, %v", word, entries, err)
		}
	}
}

func TestPlainTextPreservesDictionaryLayout(t *testing.T) {
	// Copy and history should preserve headings, table cells and literal comparisons.
	entry := `<h2 class="head">word</h2><p data-hint="x > y">2 < 3 and 4 > 1<br />another sense</p><table><tr><td>noun</td><td>water</td></tr></table><b>ü</b>ber<script>ignore()</script>`
	if got, want := PlainText([]string{entry}), "word\n2 < 3 and 4 > 1\nanother sense\nnoun water\nüber"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLibraryExpiresUnusedVolumesWhileLookingUpWords(t *testing.T) {
	// Looking up words repeatedly must not keep audio archives open forever.
	dir := t.TempDir()
	source := filepath.Join(dir, "book.mdx")
	writeMDictFixture(t, source, false, "Sample", []string{"word"}, []string{"definition"})
	writeMDictFixture(t, filepath.Join(dir, "book.mdd"), true, "Audio", []string{`\word.mp3`}, []string{"recording"})
	lib, err := OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		defer lib.Close()
		if err := lib.Add(t.Context(), source); err != nil {
			t.Fatal(err)
		}
		id := lib.Books()[0].ID
		b := lib.reader(id)
		index := b.source.file
		audio := Scheme + "://" + id + "/word.mp3"
		if response := serve(t, lib, audio, ""); response.Body.String() != "recording" {
			t.Fatal(response.Body.String())
		}
		volume := b.archives[b.volumes[0]].file
		time.Sleep(indexIdle / 2)
		lookup := func() {
			t.Helper()
			entries, err := lib.Articles(t.Context(), id, "word")
			if err != nil || len(entries) != 1 || entries[0] != "definition" {
				t.Fatalf("lookup = %v, %v", entries, err)
			}
		}
		lookup()
		time.Sleep(indexIdle / 2)
		synctest.Wait()
		if _, err := volume.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("idle volume still open: %v", err)
		}
		if _, err := index.Stat(); err != nil {
			t.Fatalf("active dictionary closed: %v", err)
		}
		time.Sleep(indexIdle / 2)
		synctest.Wait()
		if _, err := index.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("idle index still open: %v", err)
		}
		lookup()
		if response := serve(t, lib, audio, ""); response.Body.String() != "recording" {
			t.Fatal("could not reopen audio after idle release")
		}
	})
}

func TestLibraryReimportAndRemoveReleaseOriginalFiles(t *testing.T) {
	// Reimport replaces a warm index. Neither it nor a removed book should
	// keep a handle that prevents the user's dictionary from being replaced.
	dir := t.TempDir()
	source := filepath.Join(dir, "book.mdx")
	writeMDictFixture(t, source, false, "Sample", []string{"word"}, []string{"definition"})
	lib, err := OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	add := func() *os.File {
		t.Helper()
		if err := lib.Add(t.Context(), source); err != nil {
			t.Fatal(err)
		}
		return lib.reader(bookID(source)).source.file
	}
	first := add()
	second := add()
	if _, err := first.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("replaced file still open: %v", err)
	}
	if err := lib.Remove(bookID(source)); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("removed file still open: %v", err)
	}
	add()
	lib.Close()
	if err := lib.Add(t.Context(), source); !errors.Is(err, os.ErrClosed) || lib.HasBooks() {
		t.Fatalf("closed library accepted a new reader: %v", err)
	}
}

func TestLinkedEntryUsesSiblingVolumeOnMiss(t *testing.T) {
	// An English link in the reverse dictionary belongs to the forward MDX.
	// Its relative assets must resolve under the same mounted book.
	dir := t.TempDir()
	forward, reverse := filepath.Join(dir, "definitions.mdx"), filepath.Join(dir, "index.mdx")
	writeMDictFixture(t, forward, false, "Definitions", []string{"shared", "water"}, []string{"sibling definition", `<link href="book.css"><p id="test">Forward definition</p>`})
	writeMDictFixture(t, filepath.Join(dir, "definitions.mdd"), true, "Resources", []string{`\book.css`}, []string{".entry{}"})
	writeMDictFixture(t, reverse, false, "Index", []string{"shared", "水"}, []string{"local definition", `<a href="entry://water#test">water</a>`})
	lib, err := OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	outside := filepath.Join(t.TempDir(), "other.mdx")
	writeMDictFixture(t, outside, false, "Other", []string{"elsewhere"}, []string{"other definition"})
	for _, path := range []string{reverse, forward, outside} {
		if err := lib.Add(t.Context(), path); err != nil {
			t.Fatal(err)
		}
	}
	host := lib.Books()[0].ID
	if page := serve(t, lib, EntryURL(host, "shared"), ""); !strings.Contains(page.Body.String(), "local definition") {
		t.Fatal("a sibling shadowed the local entry")
	}
	if page := serve(t, lib, EntryURL(host, "elsewhere"), ""); page.Code != http.StatusNotFound {
		t.Fatal("link resolved outside the current dictionary folder")
	}
	if page := serve(t, lib, Scheme+"://"+host+volumePrefix+bookID(outside)+"/?word=elsewhere", ""); page.Code != http.StatusNotFound {
		t.Fatal("explicit volume path escaped the dictionary folder")
	}
	page := serve(t, lib, EntryURL(host, "水"), "")
	if !strings.Contains(page.Body.String(), `href="/?word=water#test"`) {
		t.Fatalf("reverse link = %q", page.Body.String())
	}
	jump := serve(t, lib, Scheme+"://"+host+"/?word=water", "")
	if jump.Code != http.StatusOK || !strings.Contains(jump.Body.String(), "Forward definition") {
		t.Fatalf("forward response = %d %q", jump.Code, jump.Body.String())
	}
	scope := volumePrefix + lib.Books()[1].ID
	if !strings.Contains(jump.Body.String(), `<base href="`+scope+`/?word=water">`) {
		t.Fatal("relative resources should resolve under the matching volume")
	}
	if response := serve(t, lib, Scheme+"://"+host+scope+"/book.css", ""); response.Body.String() != ".entry{}" {
		t.Fatalf("sibling stylesheet: %d %q", response.Code, response.Body.String())
	}
}

func TestLZOBlockDecoding(t *testing.T) {
	// Literal plus a short backreference, followed by the LZO1X end marker.
	encoded := []byte{20, 'a', 'b', 'c', 0x48, 0, 17, 0, 0}
	if result, err := decompressLZO(encoded, 6); err != nil || string(result) != "abcabc" {
		t.Fatalf("LZO decode = %q, %v", result, err)
	}
	if _, err := decompressLZO(encoded, 5); err == nil {
		t.Fatal("accepted a block that expands past its declared size")
	}
}

func TestKeyBlockLookupJoinsRecordsAtBlockBoundaries(t *testing.T) {
	// A record can have keys in consecutive blocks. Its length ends at the
	// next distinct offset, even when the next block starts with an alias.
	type item struct {
		name   string
		offset uint64
	}
	f, err := os.CreateTemp(t.TempDir(), "key-blocks-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a := Archive{file: f, recordBytes: 24}
	for _, items := range [][]item{
		{{"zebra", 0}, {"term", 6}},
		{{"term", 6}, {"alias", 6}},
		{{"case", 18}, {"Case", 21}},
	} {
		var raw []byte
		for _, item := range items {
			raw = binary.BigEndian.AppendUint64(raw, item.offset)
			raw = append(raw, item.name...)
			raw = append(raw, 0)
		}
		block := append(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, adler32.Checksum(raw)), raw...)
		if _, err := f.Write(block); err != nil {
			t.Fatal(err)
		}
		a.keyBlocks = append(a.keyBlocks, keyBlock{start: a.size, compressed: int64(len(block)), raw: int64(len(raw)), count: int64(len(items))})
		a.size += int64(len(block))
	}
	if err := a.indexKeys(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	matches, err := a.find(t.Context(), "term")
	if err != nil || len(matches) != 2 || matches[0].end != 18 || matches[1].end != 18 {
		t.Fatalf("matches across blocks = %+v, %v", matches, err)
	}
	matches, err = a.find(t.Context(), "Case")
	if err != nil || len(matches) != 1 || matches[0].offset != 21 || matches[0].end != 24 {
		t.Fatalf("exact spelling match = %+v, %v", matches, err)
	}

	// Some editions list keys in a different order from the records.
	a.keyBlocks[0], a.keyBlocks[2] = a.keyBlocks[2], a.keyBlocks[0]
	if err := a.indexKeys(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	matches, err = a.find(t.Context(), "term")
	if err != nil || len(matches) != 2 || matches[0].end != 18 || matches[1].end != 18 {
		t.Fatalf("unordered record aliases = %+v, %v", matches, err)
	}
}

func serve(t *testing.T, lib *Library, address, ranges string) *httptest.ResponseRecorder {
	t.Helper()
	if _, err := url.Parse(address); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", address, nil).WithContext(t.Context())
	if ranges != "" {
		req.Header.Set("Range", ranges)
	}
	w := httptest.NewRecorder()
	lib.ServeHTTP(w, req)
	return w
}

func writeMDictFixture(t *testing.T, path string, wide bool, title string, keys, values []string, attributes ...string) {
	t.Helper()
	be := func(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }
	number := func(b *bytes.Buffer, n int) { b.Write(be(uint64(n))) }
	encode := func(s string, w bool) []byte {
		if !w {
			return []byte(s)
		}
		var b []byte
		for _, unit := range utf16.Encode([]rune(s)) {
			b = binary.LittleEndian.AppendUint16(b, unit)
		}
		return b
	}
	checksummed := func(b []byte) []byte {
		return append(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, adler32.Checksum(b)), b...)
	}
	var data, keyData, index, out, records bytes.Buffer
	for i, k := range keys {
		number(&keyData, data.Len())
		keyData.Write(encode(k+"\x00", wide))
		data.WriteString(values[i])
	}
	keyBlock := checksummed(keyData.Bytes())
	number(&index, len(keys))
	width := 1
	if wide {
		width = 2
	}
	for _, key := range []string{keys[0], keys[len(keys)-1]} {
		encoded := encode(key+"\x00", wide)
		index.Write(binary.BigEndian.AppendUint16(nil, uint16(len(encoded)/width-1)))
		index.Write(encoded)
	}
	number(&index, len(keyBlock))
	number(&index, keyData.Len())
	keyIndex := checksummed(index.Bytes())
	header := encode(`<Dictionary GeneratedByEngineVersion="2.0" Encrypted="No" Encoding="UTF-8" Title="`+title+`" `+strings.Join(attributes, " ")+`/>`, true)
	out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(header))))
	out.Write(header)
	out.Write(binary.LittleEndian.AppendUint32(nil, adler32.Checksum(header)))
	start := out.Len()
	for _, n := range []int{1, len(keys), index.Len(), len(keyIndex), len(keyBlock)} {
		number(&out, n)
	}
	out.Write(binary.BigEndian.AppendUint32(nil, adler32.Checksum(out.Bytes()[start:])))
	out.Write(keyIndex)
	out.Write(keyBlock)
	split := data.Len() / 2
	parts := [][]byte{data.Bytes()[:split], data.Bytes()[split:]}
	for _, part := range parts {
		number(&records, len(part)+8)
		number(&records, len(part))
	}
	for _, n := range []int{len(parts), len(keys), records.Len(), data.Len() + 16} {
		number(&out, n)
	}
	out.Write(records.Bytes())
	for _, part := range parts {
		out.Write(checksummed(part))
	}
	if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
