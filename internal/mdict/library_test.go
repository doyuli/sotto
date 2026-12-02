package mdict

import (
	"bytes"
	"encoding/binary"
	"hash/adler32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "object-src 'none'") || strings.Contains(policy, "https:") {
		t.Fatalf("dictionary content policy = %q", policy)
	}
	if audio := serve(t, lib, Scheme+"://"+book.ID+"/__audio/clip%231.mp3", "bytes=0-2"); audio.Code != http.StatusPartialContent || audio.Body.String() != "ID3" {
		t.Fatalf("audio response = %d %q", audio.Code, audio.Body.String())
	}
	if css := serve(t, lib, Scheme+"://"+book.ID+"/book.css", ""); css.Code != http.StatusOK || !strings.Contains(css.Body.String(), "color:red") {
		t.Fatalf("stylesheet response = %d %q", css.Code, css.Body.String())
	}

	reader := lib.reader(book.ID)
	reader.mu.Lock()
	reader.deadline = time.Now().Add(-time.Second)
	reader.mu.Unlock()
	reader.expire()
	reader.mu.Lock()
	cleared := reader.source == nil && len(reader.archives) == 0
	reader.mu.Unlock()
	if !cleared {
		t.Fatal("expired reader kept an archive open")
	}
	if response := serve(t, lib, EntryURL(book.ID, "word"), ""); response.Code != http.StatusOK {
		t.Fatalf("lookup after idle expiry = %d", response.Code)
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

func TestOxfordReverseLinksAddressForwardDictionary(t *testing.T) {
	// An English link in the reverse dictionary belongs to the forward MDX.
	// Its relative assets must resolve under the same mounted book.
	dir := t.TempDir()
	forward, reverse := filepath.Join(dir, "oaldpex.mdx"), filepath.Join(dir, "oaldZhEn.mdx")
	writeMDictFixture(t, forward, false, "OALDPEX En-Cn 精装版 Vsample", []string{"water"}, []string{`<link href="book.css"><p id="test">Forward definition</p>`})
	writeMDictFixture(t, reverse, false, "OALDPEX En-Cn 精装版反查 Vsample", []string{"水"}, []string{`<a href="entry://water#test">water</a>`})
	lib, err := OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	for _, path := range []string{reverse, forward} {
		if err := lib.Add(t.Context(), path); err != nil {
			t.Fatal(err)
		}
	}
	host := lib.Books()[0].ID
	page := serve(t, lib, EntryURL(host, "水"), "")
	if !strings.Contains(page.Body.String(), `href="/__forward/?word=water#test"`) {
		t.Fatalf("reverse link = %q", page.Body.String())
	}
	jump := serve(t, lib, Scheme+"://"+host+"/__forward/?word=water", "")
	if jump.Code != http.StatusOK || !strings.Contains(jump.Body.String(), "Forward definition") {
		t.Fatalf("forward response = %d %q", jump.Code, jump.Body.String())
	}
	if response := serve(t, lib, Scheme+"://"+host+"/__forward/../oaldpex.mdx", ""); response.Code != http.StatusNotFound {
		t.Fatalf("original archive exposed: %d", response.Code)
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

func writeMDictFixture(t *testing.T, path string, wide bool, title string, keys, values []string) {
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
	header := encode(`<Dictionary GeneratedByEngineVersion="2.0" Encrypted="No" Encoding="UTF-8" Title="`+title+`"/>`, true)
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
