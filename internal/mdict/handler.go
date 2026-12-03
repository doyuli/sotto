package mdict

import (
	"bytes"
	"errors"
	"html"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const Scheme = "sotto-mdict"

const entryPrefix = "/?word="
const audioPrefix = "/__audio/"
const oxfordForwardScope = "/__forward"

func EntryURL(id, word string) string {
	return Scheme + "://" + id + entryPrefix + url.QueryEscape(word)
}

// ServeHTTP reads resources on behalf of the untrusted dictionary page.
func (s *Library) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", dictionaryContentPolicy)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.ToLower(r.URL.Hostname())
	book := s.reader(id)
	if book == nil {
		http.NotFound(w, r)
		return
	}
	resourcePath, scope := r.URL.Path, ""
	if rest, ok := strings.CutPrefix(resourcePath, oxfordForwardScope+"/"); ok {
		book = s.oxfordForward(book)
		if book == nil {
			http.NotFound(w, r)
			return
		}
		resourcePath, scope = "/"+rest, oxfordForwardScope
	}
	if word := r.URL.Query().Get("word"); resourcePath == "/" && word != "" {
		s.serveEntry(w, r, book, scope, word)
		return
	}
	name := strings.TrimPrefix(resourcePath, "/")
	if sound, ok := strings.CutPrefix(resourcePath, audioPrefix); ok {
		name = sound
	}
	name = strings.ReplaceAll(name, "\\", "/")
	typ := assetType(name)
	if typ == "" || name == "." || !fs.ValidPath(name) || strings.Contains(name, ":") {
		http.NotFound(w, r)
		return
	}
	if file, err := book.sidecar(name); err == nil {
		defer file.Close()
		w.Header().Set("Content-Type", typ)
		if !rewriteAsset(typ) {
			http.ServeContent(w, r, path.Base(name), time.Time{}, file)
			return
		}
		data, err := io.ReadAll(io.LimitReader(file, maxBlock+1))
		if err != nil || len(data) > maxBlock {
			http.NotFound(w, r)
			return
		}
		serveAsset(w, r, name, typ, data, scope)
		return
	}
	data, err := book.asset(r.Context(), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveAsset(w, r, name, typ, data, scope)
}

func (s *Library) oxfordForward(reverse *bookReader) *bookReader {
	if !strings.HasPrefix(reverse.book.Title, "OALDPEX En-Cn 精装版反查") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, book := range s.books {
		if filepath.Dir(book.book.Path) == filepath.Dir(reverse.book.Path) &&
			strings.EqualFold(filepath.Base(book.book.Path), "oaldpex.mdx") {
			return book
		}
	}
	return nil
}

func (s *Library) serveEntry(w http.ResponseWriter, r *http.Request, book *bookReader, scope, word string) {
	entries, err := s.Articles(r.Context(), book.book.ID, word)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("MDict article: %v", err)
		http.Error(w, "无法读取词条", http.StatusInternalServerError)
		return
	}
	if len(entries) == 0 {
		http.Error(w, "没有找到词条", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.WriteString(w, dictionaryPageStart); err != nil {
		return
	}
	entryScope := scope
	if s.oxfordForward(book) != nil {
		entryScope = oxfordForwardScope
	}
	for _, entry := range entries {
		if _, err := io.WriteString(w, "<section>"); err != nil {
			return
		}
		if _, err := io.WriteString(w, rewriteLinks(entry, scope, entryScope)); err != nil {
			return
		}
		if _, err := io.WriteString(w, "</section>"); err != nil {
			return
		}
	}
	_, _ = io.WriteString(w, "</body></html>")
}

func serveAsset(w http.ResponseWriter, r *http.Request, name, typ string, data []byte, scope string) {
	w.Header().Set("Content-Type", typ)
	var content io.ReadSeeker = bytes.NewReader(data)
	if rewriteAsset(typ) {
		content = strings.NewReader(rewriteLinks(string(data), scope, scope))
	}
	http.ServeContent(w, r, path.Base(name), time.Time{}, content)
}

func rewriteAsset(typ string) bool {
	return strings.HasPrefix(typ, "text/html") || strings.HasPrefix(typ, "text/css") || strings.HasPrefix(typ, "text/javascript")
}

func assetType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".mp3":
		return "audio/mpeg"
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".ico", ".bmp", ".tif", ".tiff",
		".wav", ".m4a", ".aac", ".ogg", ".opus", ".flac", ".mp4", ".webm", ".vtt",
		".woff", ".woff2", ".ttf", ".otf", ".ttc", ".eot":
		if kind := mime.TypeByExtension(ext); kind != "" {
			return kind
		}
		return "application/octet-stream"
	}
	return ""
}

// Preserve original markup and relative URLs while keeping active content in
// the dictionary origin. MyGo also disables its native bridge for these pages.
const dictionaryContentPolicy = "default-src 'self' sotto-mdict:; script-src 'self' sotto-mdict: 'unsafe-inline' 'unsafe-eval'; style-src 'self' sotto-mdict: 'unsafe-inline'; img-src 'self' sotto-mdict: data: blob:; font-src 'self' sotto-mdict: data:; media-src 'self' sotto-mdict: blob: data:; connect-src 'self' sotto-mdict:; object-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'self' sotto-mdict:"

const dictionaryPageStart = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>html,body{margin:0;padding:0;background:#fff;color:#222}body{padding:8px 12px;overflow-wrap:break-word}img{max-width:100%}section+section{margin-top:1.25em}</style>
<script>
document.addEventListener('click',function(e){
 if(e.defaultPrevented)return;
 var a=e.target.closest&&e.target.closest('a[href]');
 if(!a||!a.pathname.includes('/__audio/'))return;
 e.preventDefault();
 if(window.sottoAudio)window.sottoAudio.pause();
 window.sottoAudio=new Audio(a.href);
 window.sottoAudio.play().catch(function(){});
});
</script></head><body>`

var dictionaryLink = regexp.MustCompile(`(?i)(?:entry|bword|sound|gdau)://[^\t\r\n"'<>)` + "`" + `]*`)
var assetBase = regexp.MustCompile(`(?is)<base\b[^>]*>`)

func rewriteLinks(source, scope, entryScope string) string {
	if assetBase.MatchString(source) {
		source = assetBase.ReplaceAllString(source, "")
	}
	if !strings.Contains(source, "://") {
		return source
	}
	return dictionaryLink.ReplaceAllStringFunc(source, func(link string) string {
		scheme, value, _ := strings.Cut(link, "://")
		value = strings.TrimSpace(html.UnescapeString(value))
		if strings.EqualFold(scheme, "entry") || strings.EqualFold(scheme, "bword") {
			word, fragment, _ := strings.Cut(value, "#")
			if decoded, err := url.PathUnescape(word); err == nil {
				word = decoded
			}
			target := entryScope + entryPrefix + url.QueryEscape(word)
			if fragment != "" {
				target += "#" + url.PathEscape(fragment)
				if word == "" {
					target = "#" + url.PathEscape(fragment)
				}
			}
			return target
		}
		if decoded, err := url.PathUnescape(value); err == nil {
			value = decoded
		}
		parts := strings.Split(strings.ReplaceAll(value, "\\", "/"), "/")
		for i, part := range parts {
			parts[i] = url.PathEscape(part)
		}
		return scope + audioPrefix + strings.TrimLeft(strings.Join(parts, "/"), "/")
	})
}

var ignoredMarkup = regexp.MustCompile(`(?is)<!--.*?-->|<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>`)
var markupTag = regexp.MustCompile(`(?s)<[^<>]+>`)

// PlainText supplies the standard copy/history text without sending the full
// HTML, scripts and resources through the translation result.
func PlainText(articles []string) string {
	var definitions []string
	for _, entry := range articles {
		entry = ignoredMarkup.ReplaceAllString(entry, "")
		entry = markupTag.ReplaceAllStringFunc(entry, func(tag string) string {
			switch strings.TrimLeft(strings.ToLower(tag), "</") {
			case "br>", "br/>", "p>", "div>", "li>", "tr>":
				return "\n"
			}
			return ""
		})
		var lines []string
		for line := range strings.SplitSeq(html.UnescapeString(entry), "\n") {
			if line = strings.Join(strings.Fields(line), " "); line != "" {
				lines = append(lines, line)
			}
		}
		definitions = append(definitions, strings.Join(lines, "\n"))
	}
	return strings.TrimSpace(strings.Join(definitions, "\n\n"))
}
