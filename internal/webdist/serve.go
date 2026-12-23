package webdist

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// types are the content types of a site's files: the system's own table may
// lack them or have others (the Windows registry).
var types = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".json": "application/json",
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".wasm": "application/wasm",
	".ttf":  "font/ttf",
	".otf":  "font/otf",

	".webmanifest": "application/manifest+json",
}

// Files serves the site in dir as a good static host does: a compressed copy
// (name.br, name.gz) to a browser that takes it, the program cached forever
// (its name has its hash) and the rest checked on each visit, the page of a
// route (about/index.html), and for another address, which is no file, the
// page that any may have: 404.html.
func Files(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = PageName
		}
		if serveFile(w, r, dir, name) || serveFile(w, r, dir, path.Join(name, PageName)) {
			return
		}
		if path.Ext(name) == "" || strings.Contains(r.Header.Get("Accept"), "text/html") {
			if _, err := os.Stat(filepath.Join(dir, ManifestName)); err != nil {
				w = &notFound{ResponseWriter: w} // a site without a program
			}
			if serveFile(w, r, dir, NotFoundName) || serveFile(w, r, dir, PageName) {
				return
			}
		}
		http.NotFound(w, r)
	})
}

// notFound answers a page with the status 404.
type notFound struct{ http.ResponseWriter }

func (w *notFound) WriteHeader(code int) {
	if code == http.StatusOK {
		code = http.StatusNotFound
	}
	w.ResponseWriter.WriteHeader(code)
}

// serveFile answers with the file name of dir and reports whether there is
// one.
func serveFile(w http.ResponseWriter, r *http.Request, dir, name string) bool {
	local, err := filepath.Localize(name)
	if err != nil {
		return false
	}
	full := filepath.Join(dir, local)
	if st, err := os.Stat(full); err != nil || !st.Mode().IsRegular() {
		return false
	}
	h := w.Header()
	if t := types[path.Ext(name)]; t != "" {
		h.Set("Content-Type", t)
	}
	if builtFile.MatchString(path.Base(name)) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	h.Add("Vary", "Accept-Encoding")
	for _, c := range [][2]string{{"br", ".br"}, {"gzip", ".gz"}} {
		if !accepts(r.Header.Get("Accept-Encoding"), c[0]) {
			continue
		}
		f, err := os.Open(full + c[1])
		if err != nil {
			continue
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		h.Set("Content-Encoding", c[0])
		h.Set("Content-Length", strconv.FormatInt(st.Size(), 10))
		if r.Method != http.MethodHead {
			io.Copy(w, f)
		}
		return true
	}
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	http.ServeContent(w, r, name, st.ModTime(), f) // not ServeFile, which redirects index.html
	return true
}

// accepts reports whether an Accept-Encoding header takes the encoding.
func accepts(header, encoding string) bool {
	for f := range strings.SplitSeq(header, ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(f), ";")
		if strings.TrimSpace(name) == encoding {
			q = strings.ReplaceAll(q, " ", "")
			return q != "q=0" && q != "q=0.0"
		}
	}
	return false
}
