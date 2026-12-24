//go:build !js

package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/webshell"
)

// site serves the files of a built app.
type site struct {
	files fs.FS
	// tags are the ETags of files without a hash in their name, by path.
	tags sync.Map              // string -> fileTag
	read atomic.Pointer[shell] // what the site says for its server (pages.go)
}

// fileTag is the ETag of a file as it was at a time and with a size.
type fileTag struct {
	mod  time.Time
	size int64
	tag  string
}

// hashed is a name that changes with its content.
var hashed = regexp.MustCompile(`\.[0-9a-f]{8,64}\.[^/]+$`)

// types are the content types of what an app has, the same on every system: the
// tables that package mime reads differ.
var types = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json", ".map": "application/json",
	".wasm": "application/wasm", ".webmanifest": "application/manifest+json",
	".txt": "text/plain; charset=utf-8", ".md": "text/markdown; charset=utf-8", ".xml": "application/xml", ".csv": "text/csv; charset=utf-8", ".pdf": "application/pdf",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac",
	".mp4": "video/mp4", ".webm": "video/webm", ".zip": "application/zip", ".gz": "application/gzip", ".br": "application/octet-stream",
}

func typeOf(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t := types[ext]; t != "" {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// serveSite answers a path that is not a function's: a file, or a page.
func (h *handler) serveSite(w *clientWriter, r *http.Request, name string) {
	form := h.pages != nil && isForm(r) // SubmitTo
	if r.Method != "GET" && r.Method != "HEAD" && !form {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(name, "/") {
		// "//example.com/x" is this server's "/x" to nobody else.
		http.Redirect(w, r, (&url.URL{Path: h.base + strings.TrimLeft(name, `/\`), RawQuery: r.URL.RawQuery}).String(), http.StatusMovedPermanently)
		return
	}
	name = strings.TrimSuffix(name, "/")
	if h.site == nil && h.pages == nil || strings.EqualFold(name, webshell.Name) || name != "" && !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") || hidden(name, runtime.GOOS == "windows") || strings.HasPrefix(name+"/", "_tela/") {
		http.NotFound(w, r)
		return
	}
	if form {
		if ext := path.Ext(name); types[strings.ToLower(ext)] != "" && !isHTML(name) && !h.site.isScreen(name) || h.site.hasPage(name) {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.serveForm(w, r, name)
		return
	}
	if name != "" && !isHTML(name) {
		if h.site != nil && h.site.serveFile(w, r, name) || h.pages != nil && h.pages.serveFile(w, r, name) {
			return
		}
	}
	if ext := path.Ext(name); types[strings.ToLower(ext)] != "" && !isHTML(name) && !h.site.isScreen(name) {
		http.NotFound(w, r) // a file that is not there, and not a screen
		return
	}
	if h.pages != nil && !h.site.hasPage(name) {
		h.pages.servePage(w, r, h, name)
		return
	}
	h.servePage(w, r, name)
}

// fsys returns the files of the site, nil without one.
func (s *site) fsys() fs.FS {
	if s == nil {
		return nil
	}
	return s.files
}

// isScreen reports whether name, which looks like a file, is an address that a
// route of the app asks for by a first part written out: "files/*" takes
// files/report.pdf, when the site has no such file. ":name" or "*" at the start
// does not, or every missing favicon.ico would be a screen.
func (s *site) isScreen(name string) bool {
	return slices.ContainsFunc(s.shell().routes, func(route string) bool {
		first, _, _ := strings.Cut(strings.Trim(route, "/"), "/")
		return first != "" && first != "*" && !strings.HasPrefix(first, ":") && webshell.Matches([]string{route}, name)
	})
}

// hasPage reports whether name is an HTML file that is not one of the app's
// pages: the proof of a search engine that the site is yours, a document.
func (s *site) hasPage(name string) bool {
	if s == nil || !isHTML(name) || strings.EqualFold(path.Base(name), "index.html") || strings.EqualFold(name, notFoundName) {
		return false
	}
	info, err := fs.Stat(s.files, name)
	return err == nil && info.Mode().IsRegular()
}

// isHTML reports whether name is that of a page, in letters of any case: many
// systems open index.html for INDEX.HTML, which as a file like others would
// come without the headers of a page.
func isHTML(name string) bool { return strings.EqualFold(path.Ext(name), ".html") }

// hidden reports whether a part of the path is hidden: a .env or a .git that was
// left in the folder. Windows has another name for them, ENV~1 and GIT~1.
func hidden(name string, windows bool) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") && part != ".well-known" || windows && shortName.MatchString(part) {
			return true
		}
	}
	return false
}

var shortName = regexp.MustCompile(`~[0-9]`)

// serveFile serves a file, compressed if there is a compressed one beside it,
// and reports whether there is such a file.
func (s *site) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	info, err := fs.Stat(s.files, name)
	packed := err != nil && hashed.MatchString(name) // the server of tela build -web has no more than the copies
	if packed {
		info, err = fs.Stat(s.files, name+".gz")
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if shell, err := fs.Stat(s.files, webshell.Name); err == nil && os.SameFile(info, shell) {
		return false // by any of the names that a system has for it
	}
	hd := w.Header()
	from := name
	for _, enc := range []struct{ name, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
		i, err := fs.Stat(s.files, name+enc.ext)
		if err != nil || !i.Mode().IsRegular() {
			continue
		}
		if len(hd.Values("Vary")) == 0 {
			hd.Add("Vary", "Accept-Encoding")
		}
		if from == name && accepts(r, enc.name) {
			from, info = name+enc.ext, i
			hd.Set("Content-Encoding", enc.name)
		}
	}
	if packed && from == name {
		return s.unpack(w, r, name)
	}
	f, err := s.files.Open(from)
	if err != nil {
		hd.Del("Content-Encoding")
		return false
	}
	defer f.Close()
	content, ok := f.(io.ReadSeeker)
	if !ok {
		b, err := io.ReadAll(f)
		if err != nil {
			hd.Del("Content-Encoding")
			return false
		}
		content = bytes.NewReader(b)
	}
	if hashed.MatchString(name) {
		hd.Set("Cache-Control", "public, max-age=31536000, immutable")
		hd.Set("ETag", `"`+path.Base(from)+`"`)
	} else {
		hd.Set("Cache-Control", "no-cache")
		tag, err := s.tag(from, info, content)
		if err != nil {
			hd.Del("Content-Encoding")
			return false
		}
		hd.Set("ETag", tag)
	}
	hd.Set("Content-Type", typeOf(name))
	hd.Set("Cross-Origin-Resource-Policy", "same-origin")
	if strings.HasPrefix(typeOf(name), "image/svg") || strings.Contains(typeOf(name), "xml") {
		// Opened as a page of its own, it would run its scripts.
		hd.Set("Content-Security-Policy", svgPolicy)
	}
	if hd.Get("Content-Encoding") != "" {
		// ServeContent leaves it out, in case the writer compresses; the page
		// shows how much of the program arrived with it.
		hd.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	}
	http.ServeContent(w, r, name, time.Time{}, content)
	return true
}

// unpack serves a file that has only a compressed copy to a client that takes
// none.
func (s *site) unpack(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := s.files.Open(name + ".gz")
	if err != nil {
		return false
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return false
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", typeOf(name))
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Method != "HEAD" {
		_, _ = io.Copy(w, z)
	}
	return true
}

const svgPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

// tag returns the ETag of a file from its content, computed once while its time
// and its size stay.
func (s *site) tag(name string, info fs.FileInfo, content io.ReadSeeker) (string, error) {
	if v, ok := s.tags.Load(name); ok {
		if t := v.(fileTag); t.size == info.Size() && t.mod.Equal(info.ModTime()) {
			return t.tag, nil
		}
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, content); err != nil {
		return "", err
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tag := `"` + base64.RawURLEncoding.EncodeToString(sum.Sum(nil)[:12]) + `"`
	s.tags.Store(name, fileTag{info.ModTime(), info.Size(), tag})
	return tag, nil
}

// servePage answers the path of a screen.
//
// perf: reads, changes and compresses the page each time, about 0.1 ms.
func (h *handler) servePage(w http.ResponseWriter, r *http.Request, name string) {
	doc, status := h.site.page(name)
	if doc == nil {
		http.NotFound(w, r)
		return
	}
	// Of the file, not of what Render adds: a script that got into it with
	// something a user wrote must not run.
	scripts := inlineScripts(doc)
	// The page that works offline is nobody's: Render is not asked for it.
	if h.render != nil && name != webshell.OfflinePage {
		if p := h.rendered(r); p != nil {
			if p.Body != "" {
				if any := h.site.anyPage(); any != nil {
					doc, scripts = any, inlineScripts(any) // index.html may have a screen already
				}
			}
			doc = p.into(doc)
			if p.Status != 0 {
				status = p.Status
			}
		}
	}
	doc = withBase(doc, h.base)
	hd := w.Header()
	h.pageHeaders(hd, h.securityPolicy(scripts))
	hd.Set("Content-Type", types[".html"])
	hd.Set("Cache-Control", "no-cache")
	if h.render != nil {
		hd.Set("Cache-Control", "private, no-cache")
		hd.Add("Vary", "Cookie")
	}
	tag := `W/"` + hash(doc) + `"`
	hd.Set("ETag", tag)
	if status == http.StatusOK && hasTag(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if h.render != nil {
		r = forOne(r)
	}
	writeText(w, r, status, doc, nil)
}

// page returns the HTML for a path: its own, or the app's.
func (s *site) page(name string) (doc []byte, status int) {
	tries := []string{"index.html"}
	if name != "" {
		tries = []string{name + ".html", path.Join(name, "index.html")}
		if isHTML(name) {
			tries = []string{name}
		}
	}
	for _, t := range tries {
		if b, err := fs.ReadFile(s.files, t); err == nil {
			return b, http.StatusOK
		}
	}
	// None of its own: that of the program, which shows any, or the words of a
	// site without a program for an address that it does not have.
	status = http.StatusOK
	doc, err := fs.ReadFile(s.files, notFoundName)
	if routes := s.shell().routes; len(routes) > 0 && !webshell.Matches(routes, name) || isHTML(name) || err == nil && s.anyPage() == nil {
		status = http.StatusNotFound
	}
	if err != nil {
		if doc, err = fs.ReadFile(s.files, "index.html"); err != nil {
			return nil, 0
		}
	}
	return doc, status
}

// rendered calls the function of Render, whose failure is not the page's.
func (h *handler) rendered(r *http.Request) (p *Page) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error("web: rendering "+r.URL.Path+" failed", "panic", fmt.Sprintf("%v\n%s", v, debug.Stack()))
			p = nil
		}
	}()
	p, err := h.render(r)
	if err == nil {
		return p
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return &Page{Status: e.Code.status()}
	}
	if c, ok := errors.AsType[Code](err); ok {
		return &Page{Status: c.status()}
	}
	slog.Error("web: rendering "+r.URL.Path+" failed", "error", err)
	return nil
}

// into puts the page in the HTML of index.html.
func (p *Page) into(doc []byte) []byte {
	if p.Title != "" {
		title := []byte("<title>" + html.EscapeString(p.Title) + "</title>")
		start, after := element(doc, "title")
		if end := indexFold(doc[after:], "</title>"); start >= 0 && end >= 0 {
			doc = splice(doc, start, after+end+len("</title>"), title)
		} else {
			doc = intoHead(doc, title)
		}
	}
	if p.Head != "" {
		if i := indexFold(doc, "</head>"); i >= 0 {
			doc = splice(doc, i, i, []byte(p.Head))
		} else {
			doc = intoHead(doc, []byte(p.Head))
		}
	}
	if p.Body != "" {
		// The program takes it out when it shows its first frame. #tela has
		// the scrollbars that ahead.css of webdist gives a page with a screen.
		body := `<style>#tela{overflow:auto}</style><div id="tela-ahead">` + p.Body + `</div>`
		if app := appElement.FindIndex(doc); app != nil {
			doc = splice(doc, app[0], app[1], []byte(`<div id="tela">`+body))
		} else if start, after := element(doc, "body"); start >= 0 {
			doc = splice(doc, after, after, []byte(p.Body))
		} else {
			doc = append(bytes.Clone(doc), p.Body...)
		}
	}
	return doc
}

// appElement is the element of the app in a page, with the canvas that holds
// its place.
var appElement = regexp.MustCompile(`<div id="?tela"?>\s*(<canvas></canvas>)?`)

// withBase gives a page a base element with the app's base path: what its
// relative URLs are relative to on /notes/3, and where the program finds its
// server. One that the page has stays when it names another place.
func withBase(doc []byte, base string) []byte {
	el := []byte(`<base href="` + html.EscapeString(base) + `">`)
	start, after := element(doc, "base")
	if start < 0 {
		return intoHead(doc, el)
	}
	href := ""
	if m := baseHref.FindSubmatch(doc[start:after]); m != nil {
		href = html.UnescapeString(strings.Trim(string(m[1]), `"'`))
	}
	if href != "/" && (strings.HasPrefix(href, "/") || strings.Contains(href, ":")) {
		return doc
	}
	return splice(doc, start, after, el) // "../", of a site that goes in any folder
}

var baseHref = regexp.MustCompile(`(?i)\shref\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

// intoHead puts b at the start of the head element, before any URL.
func intoHead(doc, b []byte) []byte {
	for _, name := range []string{"head", "html", "!doctype"} {
		if start, after := element(doc, name); start >= 0 {
			return splice(doc, after, after, b)
		}
	}
	return splice(doc, 0, 0, b)
}

func splice(doc []byte, from, to int, b []byte) []byte {
	out := make([]byte, 0, len(doc)-(to-from)+len(b))
	return append(append(append(out, doc[:from]...), b...), doc[to:]...)
}

// element finds the first start tag of an element: where it starts and where
// its content does, or -1. It is no parser of HTML: the document is the app's
// own index.html, and a comment is the only thing in it that could look like a
// tag.
func element(doc []byte, name string) (start, after int) {
	for i := 0; i < len(doc); i++ {
		if doc[i] != '<' {
			continue
		}
		if bytes.HasPrefix(doc[i:], []byte("<!--")) {
			end := bytes.Index(doc[i:], []byte("-->"))
			if end < 0 {
				return -1, 0
			}
			i += end + 2
			continue
		}
		rest := doc[i+1:]
		if len(rest) > len(name) && bytes.EqualFold(rest[:len(name)], []byte(name)) && strings.IndexByte(" \t\r\n/>", rest[len(name)]) >= 0 {
			quote := byte(0)
			for j := len(name); j < len(rest); j++ {
				switch c := rest[j]; {
				case quote != 0:
					if c == quote {
						quote = 0
					}
				case c == '"' || c == '\'':
					quote = c
				case c == '>':
					return i, i + 1 + j + 1
				}
			}
			return -1, 0
		}
	}
	return -1, 0
}

// indexFold finds s, a tag in small letters, in letters of any case: of ASCII, as
// in HTML. Others have another length in bytes in the other case.
func indexFold(doc []byte, s string) int {
next:
	for i := 0; i+len(s) <= len(doc); i++ {
		for j := range len(s) {
			c := doc[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != s[j] {
				continue next
			}
		}
		return i
	}
	return -1
}

// inlineScripts returns the sources for a Content-Security-Policy that allow the
// scripts written in the page, which 'self' does not.
func inlineScripts(doc []byte) (sources []string) {
	for {
		start, after := element(doc, "script")
		if start < 0 {
			return sources
		}
		end := indexFold(doc[after:], "</script")
		if end < 0 {
			return sources
		}
		tag := bytes.ToLower(doc[start:after])
		if code := doc[after : after+end]; len(code) > 0 && !bytes.Contains(tag, []byte(" src=")) && !bytes.Contains(tag, []byte("json")) {
			sources = append(sources, scriptSource(code))
		}
		doc = doc[after+end:]
	}
}

// scriptSource is the source of a Content-Security-Policy that allows a script
// in the page.
func scriptSource(code []byte) string {
	sum := sha256.Sum256(code)
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}
