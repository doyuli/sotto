package mdict

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"
)

// Scheme is the custom URL scheme that serves an imported dictionary.
const Scheme = "sotto-mdx"

// EntryURL is the URL a bubble WebView loads for word.
func EntryURL(word string) string {
	return Scheme + "://dictionary/entry/" + url.PathEscape(strings.TrimSpace(word))
}

// NewHandler serves entry pages and their assets from the MDX path returned by
// currentPath. The HTML and its scripts are untrusted; pages use an untrusted
// MyGo web view.
func NewHandler(currentPath func() string) http.Handler {
	return &handler{currentPath: currentPath}
}

type handler struct {
	currentPath func() string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := h.currentPath()
	if strings.TrimSpace(path) == "" {
		http.NotFound(w, r)
		return
	}
	set, err := OpenResourceSet(path)
	if err != nil {
		http.Error(w, "无法读取词典："+err.Error(), http.StatusInternalServerError)
		return
	}
	requestPath := r.URL.Path
	switch {
	case strings.HasPrefix(requestPath, "/entry/"):
		word := strings.TrimPrefix(requestPath, "/entry/")
		if word == "" {
			http.NotFound(w, r)
			return
		}
		entry, err := set.Dictionary().Lookup(word)
		if errors.Is(err, ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "无法读取词条："+err.Error(), http.StatusInternalServerError)
			return
		}
		h.serveHTML(w, r, entry)
	case strings.HasPrefix(requestPath, "/sound/"):
		name := strings.TrimPrefix(requestPath, "/sound/")
		h.serveResource(w, r, set, name)
	default:
		name := strings.TrimPrefix(requestPath, "/")
		if name == "" {
			http.NotFound(w, r)
			return
		}
		h.serveAsset(w, r, set, name)
	}
}

func (h *handler) serveHTML(w http.ResponseWriter, r *http.Request, entry *Entry) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		return
	}
	body := renderEntryPage(rewriteLinks(entry.HTML))
	_, _ = w.Write(body)
}

func (h *handler) serveResource(w http.ResponseWriter, r *http.Request, set *ResourceSet, name string) {
	if name == "" {
		http.NotFound(w, r)
		return
	}
	data, _, ok, err := set.LookupResource(name)
	if err != nil {
		http.Error(w, "无法读取词典资源："+err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveBytes(w, r, filepath.Base(strings.ReplaceAll(name, `\`, "/")), data)
}

func (h *handler) serveAsset(w http.ResponseWriter, r *http.Request, set *ResourceSet, name string) {
	if target, ok := externalAsset(set.mdxPath, name); ok {
		f, err := os.Open(target)
		if err == nil {
			defer f.Close()
			info, statErr := f.Stat()
			if statErr == nil && !info.IsDir() {
				w.Header().Set("Content-Type", contentType(name))
				w.Header().Set("X-Content-Type-Options", "nosniff")
				http.ServeContent(w, r, filepath.Base(target), info.ModTime(), f)
				return
			}
		}
	}
	data, _, ok, err := set.LookupResource(name)
	if err != nil {
		http.Error(w, "无法读取词典资源："+err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveBytes(w, r, filepath.Base(strings.ReplaceAll(name, `\`, "/")), data)
}

func serveBytes(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	w.Header().Set("Content-Type", contentType(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func contentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".m4a":
		return "audio/mp4"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	}
	if value := mime.TypeByExtension(filepath.Ext(name)); value != "" {
		return value
	}
	return "application/octet-stream"
}

func externalAsset(mdxPath, name string) (string, bool) {
	base := filepath.Dir(mdxPath)
	clean := pathpkg.Clean("/" + strings.ReplaceAll(name, `\`, "/"))
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" || rel == "." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	target := filepath.Join(base, filepath.FromSlash(rel))
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", false
	}
	if !insideDir(absBase, absTarget) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(absTarget)
	if err == nil && !insideDir(absBase, resolved) {
		return "", false
	}
	info, err := os.Stat(absTarget)
	if err != nil || info.IsDir() {
		return "", false
	}
	return absTarget, true
}

func insideDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func rewriteLinks(html string) string {
	html = strings.ReplaceAll(html, "entry://", "/entry/")
	html = strings.ReplaceAll(html, "sound://", "/sound/")
	html = strings.ReplaceAll(html, "gdau://", "/sound/")
	return html
}

func renderEntryPage(html string) []byte {
	var b strings.Builder
	b.Grow(len(html) + 1200)
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light"><base href="/"><style>html,body{margin:0;padding:0;background:#fff;color-scheme:light}body{padding:8px 10px;overflow-wrap:break-word}a{cursor:pointer}</style></head><body>`)
	b.WriteString(html)
	b.WriteString(`<script>(function(){function play(a){try{var audio=new Audio(a.href);var p=audio.play();if(p&&p.catch)p.catch(function(){});}catch(_){}}document.addEventListener('click',function(e){if(e.defaultPrevented)return;var el=e.target&&e.target.closest?e.target.closest('a[href]'):null;if(!el)return;var href=el.getAttribute('href')||'';if(href.indexOf('/sound/')===0){e.preventDefault();play(el);return}if(href.indexOf('/entry/')===0){e.preventDefault();window.location.href=href}});})();</script></body></html>`)
	return []byte(b.String())
}

func (h *handler) String() string {
	return fmt.Sprintf("mdict handler(%s)", h.currentPath())
}
