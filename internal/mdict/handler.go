package mdict

import (
	"bytes"
	"crypto/rand"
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
	"slices"
	"strings"
	"time"

	"sotto/internal/ui/shared"
)

const Scheme = "sotto-mdict"

const entryPrefix = "/?word="
const audioPrefix = "/__audio/"
const volumePrefix = "/__volume/"

func EntryURL(id, word string) string {
	return Scheme + "://" + id + entryPrefix + url.QueryEscape(word)
}

// PreparePreview makes the opening GET consume this lookup. If its reader
// was replaced, the normal entry URL loads the new text and resources together.
func (entry Entry) PreparePreview() (string, func()) {
	s := entry.library
	address := EntryURL(entry.reader.book.ID, entry.word)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.books, entry.reader) {
		return address, nil
	}
	token := rand.Text()
	if s.previews == nil {
		s.previews = make(map[string]Entry)
	}
	s.previews[token] = entry
	return address + "&preview=" + token, func() {
		s.mu.Lock()
		delete(s.previews, token)
		s.mu.Unlock()
	}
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
	if rest, ok := strings.CutPrefix(resourcePath, volumePrefix); ok {
		id, name, ok := strings.Cut(rest, "/")
		target := s.reader(id)
		if !ok || target == nil || filepath.Dir(target.book.Path) != filepath.Dir(book.book.Path) {
			http.NotFound(w, r)
			return
		}
		book, resourcePath, scope = target, "/"+name, volumePrefix+id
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

func (s *Library) serveEntry(w http.ResponseWriter, r *http.Request, book *bookReader, scope, word string) {
	var entries []string
	if token := r.URL.Query().Get("preview"); token != "" && scope == "" {
		s.mu.Lock()
		if opening, ok := s.previews[token]; ok && opening.reader == book && opening.word == word {
			entries = opening.Articles
			if r.Method == http.MethodGet {
				delete(s.previews, token)
			}
		}
		s.mu.Unlock()
	}
	var err error
	if len(entries) == 0 {
		entries, err = book.articles(r.Context(), word)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("MDict article: %v", err)
		http.Error(w, "无法读取词条", http.StatusInternalServerError)
		return
	}
	// An entry link can point into another imported volume in the same folder.
	// Try siblings only on a miss, preserving the current book on collisions.
	base := ""
	if len(entries) == 0 {
		for _, candidate := range s.Books() {
			if candidate.ID == book.book.ID || filepath.Dir(candidate.Path) != filepath.Dir(book.book.Path) {
				continue
			}
			if r.Context().Err() != nil {
				return
			}
			entry, err := s.Lookup(r.Context(), candidate.ID, word)
			if err == nil && len(entry.Articles) > 0 {
				entries = entry.Articles
				scope = volumePrefix + candidate.ID
				base = `<base href="` + scope + entryPrefix + html.EscapeString(url.QueryEscape(word)) + `">`
				break
			}
		}
	}
	if len(entries) == 0 {
		http.Error(w, "没有找到词条", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.WriteString(w, documentHead+base+dictionaryPageStart); err != nil {
		return
	}
	for _, entry := range entries {
		if _, err := io.WriteString(w, "<section data-sotto-entry>"); err != nil {
			return
		}
		if _, err := io.WriteString(w, rewriteLinks(entry, scope)); err != nil {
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
		content = strings.NewReader(rewriteLinks(string(data), scope))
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

const documentHead = `<!doctype html><html><head>`

const dictionaryPageStart = `<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<style>
:where(:root){background:` + shared.MDictPreviewLight + `;color:#222}
@media (prefers-color-scheme:dark){:where(:root){background:` + shared.MDictPreviewDark + `;color:` + shared.AppTextDark + `}}
html,body{margin:0;padding:0}
html{overflow-y:hidden}
body{padding:8px 12px;overflow-wrap:break-word}
img{max-width:100%}
section+section{margin-top:1.25em}
</style>
<script>
document.addEventListener('click',function(e){
 if(e.defaultPrevented)return;
 var a=e.target.closest&&e.target.closest('a[href]');
 if(!a)return;
 if(a.pathname.includes('/__audio/')){
  e.preventDefault();
  if(window.sottoAudio)window.sottoAudio.pause();
  window.sottoAudio=new Audio(a.href);
  window.sottoAudio.play().catch(function(){});
  return;
 }
 if(e.button!==0||e.metaKey||e.ctrlKey||e.shiftKey||e.altKey||!a.hash)return;
 var href=a.getAttribute('href').trim();
 // Treat fragment-only links as local even when a companion volume sets <base>.
 if(href[0]!=='#'&&(a.protocol!==location.protocol||a.host!==location.host||
    a.pathname!==location.pathname||a.search!==location.search))return;
 var id=a.hash.slice(1);
 try{id=decodeURIComponent(id);}catch(_){}
 var target=document.getElementById(id)||document.getElementsByName(id)[0];
 e.preventDefault();
 if(target){
  window.sottoEntryAnchor=target;
  window.dispatchEvent(new Event('sotto-entry-anchor'));
 }
});
</script></head><body>`

// Quoted URLs may contain parentheses, including the last character of a
// headword. An unquoted CSS url() instead ends at its closing parenthesis.
const dictionaryScheme = `(?:entry|bword|sound|gdau)://`

var dictionaryLink = regexp.MustCompile(`(?i)(?:` +
	`"` + dictionaryScheme + `[^"\r\n]*"|` +
	`'` + dictionaryScheme + `[^'\r\n]*'|` +
	dictionaryScheme + `[^\t\r\n"'<>)\x60]*)`)

var assetBase = regexp.MustCompile(`(?is)<base\b[^>]*>`)

func rewriteLinks(source, scope string) string {
	if assetBase.MatchString(source) {
		source = assetBase.ReplaceAllString(source, "")
	}
	if !strings.Contains(source, "://") {
		return source
	}
	return dictionaryLink.ReplaceAllStringFunc(source, func(link string) string {
		if link[0] == '\'' || link[0] == '"' {
			return link[:1] + dictionaryTarget(link[1:len(link)-1], scope) + link[:1]
		}
		return dictionaryTarget(link, scope)
	})
}

func dictionaryTarget(link, scope string) string {
	scheme, value, _ := strings.Cut(link, "://")
	value = strings.TrimSpace(html.UnescapeString(value))
	if strings.EqualFold(scheme, "entry") || strings.EqualFold(scheme, "bword") {
		word, fragment, _ := strings.Cut(value, "#")
		if decoded, err := url.PathUnescape(word); err == nil {
			word = decoded
		}
		target := scope + entryPrefix + url.QueryEscape(word)
		if fragment != "" {
			if decoded, err := url.PathUnescape(fragment); err == nil {
				fragment = decoded
			}
			if word == "" {
				return "#" + url.PathEscape(fragment)
			}
			// The bubble reveals the target after layout. A URL fragment would
			// also scroll the WebView before the bubble has measured the page.
			target += "&anchor=" + url.QueryEscape(fragment)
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
}

// Match comments and non-visible elements as a whole. The tag alternative
// keeps literal comparisons and quoted '>' characters in attributes intact.
var markupTag = regexp.MustCompile(`(?is)<!--.*?-->|<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>|</?[a-z][a-z0-9:.-]*\b(?:[^'"<>]|"[^"]*"|'[^']*')*>`)

// PlainText extracts definitions for native fallback and copying.
func PlainText(articles []string) string {
	var text strings.Builder
	for i, entry := range articles {
		if i > 0 {
			text.WriteString("\n\n")
		}
		entry = markupTag.ReplaceAllStringFunc(entry, func(tag string) string {
			if strings.HasPrefix(tag, "<!--") {
				return ""
			}
			name := strings.TrimLeft(tag, "</")
			if i := strings.IndexAny(name, " />\t\n\r"); i >= 0 {
				name = name[:i]
			}
			switch strings.ToLower(name) {
			case "br", "p", "div", "li", "tr", "section", "article", "header", "h1", "h2", "h3", "h4", "h5", "h6", "dt", "dd":
				return "\n"
			case "td", "th":
				return " "
			}
			return ""
		})
		separator := ""
		for line := range strings.SplitSeq(html.UnescapeString(entry), "\n") {
			for word := range strings.FieldsSeq(line) {
				text.WriteString(separator)
				text.WriteString(word)
				separator = " "
			}
			if separator != "" {
				separator = "\n"
			}
		}
	}
	return strings.TrimSpace(text.String())
}
