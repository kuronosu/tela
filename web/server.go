//go:build !js

package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/gfx/gpu/webjs"
	"github.com/kuronosu/tela/internal/wire"
	"github.com/kuronosu/tela/internal/ws"
)

// HandlerOption configures [Handler].
type HandlerOption func(*handler)

// handler is what Handler returns.
type handler struct {
	base    string // starts and ends with a slash
	site    *site
	render  func(*http.Request) (*Page, error)
	origins []string
	cross   *http.CrossOriginProtection
	proxies []netip.Prefix
	headers map[string]string // of the pages
	policy  map[string][]string
	isolate bool
	pages   *pages
	mux     *http.ServeMux // of Handle, nil without any
	local   bool           // webshell.Site.Local
	// missing has the names of the functions reported to have no handler.
	missing sync.Map
}

// Handler returns the server of an app: its functions, and with [Site] its
// program and its files.
//
//	//go:embed dist
//	var dist embed.FS
//
//	func main() {
//	    files, _ := fs.Sub(dist, "dist") // what "tela build -web" wrote
//	    log.Fatal(web.ListenAndServe(":8080", web.Site(files), web.Pages(App)))
//	}
//
// [Main] does all of it, for an app whose server is no more than that.
// [ListenAndServe] is this handler with a server around it. Beside others, it
// goes in their mux: mux.Handle("/", web.Handler(...)).
//
// Every function of the program that has a handler is served, and nothing else
// is: declaring a function is what makes it reachable. So is asking who calls:
// a function that [Use] puts nothing around answers anyone.
//
// What it does without being told:
//
//   - A page of another origin cannot call the functions, reads and sockets
//     included, with the user's cookies ([TrustOrigins] makes exceptions).
//   - A request has a limit of size and of time ([MaxRequest], [Timeout]); its
//     body must be JSON, or a form that a page of this server has ([SubmitTo]),
//     with the token that the page gave the visitor.
//   - A client that sends nothing of its request, or takes nothing of an answer,
//     for a minute is cut off. A slow one is not, nor a [Stream] that is quiet. A
//     [Socket] whose client is gone without a word ends in less than a minute.
//   - A panic or an unexpected error is logged, and the client gets no more than
//     a reference to it.
//   - Pages have a Content-Security-Policy that runs the app's own scripts and
//     WebAssembly only ([CSP], [Header]) and cannot be framed by others.
//
// It panics when the options cannot work.
func Handler(opts ...HandlerOption) http.Handler {
	h := newOptions(opts)
	h.local = h.site.shell().local
	h.cross = http.NewCrossOriginProtection()
	for _, o := range h.origins {
		if err := h.cross.AddTrustedOrigin(o); err != nil {
			panic(fmt.Sprintf("web.TrustOrigins(%q): %v; an origin is a scheme and a host, such as \"https://app.example.com\"", o, err))
		}
	}
	switch {
	case h.render != nil && h.site == nil:
		panic("web.Render: it fills in the index.html of web.Site, which is not given")
	case h.render != nil && h.pages != nil:
		panic("web.Render: web.Pages makes the pages already; web.Head says what is in their head")
	case h.pages != nil:
		h.pages.start(h)
	}
	funcs := declared()
	middleware.RLock()
	defer middleware.RUnlock()
	for _, u := range middleware.uses {
		if !slices.ContainsFunc(funcs, func(d *decl) bool { return u.matches(d.name) }) {
			panic(fmt.Sprintf("web.Use(%q): no function has such a name, so it would protect nothing; the functions are %s", u.pattern, names(funcs)))
		}
	}
	return h
}

func names(funcs []*decl) string {
	s := make([]string, len(funcs))
	for i, d := range funcs {
		s[i] = d.name
	}
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

// BasePath serves the app under a path: BasePath("/notes/") with
// mux.Handle("/notes/", web.Handler(...)). The page gets a base element with it,
// which is where the browser's program finds the functions.
func BasePath(path string) HandlerOption {
	return func(h *handler) {
		u, err := url.Parse(path)
		if err != nil || !strings.HasPrefix(path, "/") || u.Path != path || strings.Contains(path, "//") {
			panic(fmt.Sprintf("web.BasePath(%q): write it as \"/notes/\"", path))
		}
		h.base = strings.TrimSuffix(path, "/") + "/"
	}
}

// TrustOrigins lets the pages of other origins call the functions, with the
// cookies that their browser sends (those of [Sessions] go to pages of the same
// site only: app.example.com and api.example.com). Such a page calls
// [SetServer].
func TrustOrigins(origins ...string) HandlerOption {
	return func(h *handler) { h.origins = append(h.origins, origins...) }
}

// Handle gives the requests of a pattern, as those of [http.ServeMux], to
// another handler: a webhook, a health check, a download.
//
//	web.Handle("POST /hooks/payments", payments)
//
// None of what this package does for its functions is around it: not [Use], nor
// the check of the origin, nor a limit to how long a client takes to read the
// answer. A body that stops arriving for a minute ends in an error, as theirs.
// The pattern has the whole path, [BasePath] included.
func Handle(pattern string, to http.Handler) HandlerOption {
	return func(h *handler) {
		if h.mux == nil {
			h.mux = http.NewServeMux()
		}
		h.mux.Handle(pattern, to)
	}
}

func (h *handler) ServeHTTP(to http.ResponseWriter, r *http.Request) {
	r = h.withScheme(limitBody(to, r))
	if h.local && !loopback(r.Host) {
		http.Error(to, "This server is for this computer alone: open http://localhost and its port.", http.StatusForbidden)
		return
	}
	if h.mux != nil {
		if _, pattern := h.mux.Handler(r); pattern != "" {
			h.mux.ServeHTTP(to, r)
			return
		}
	}
	w := limitWriter(to, r)
	hd := w.Header()
	hd.Set("X-Content-Type-Options", "nosniff")
	path, ok := strings.CutPrefix(r.URL.Path, h.base)
	if !ok {
		if r.URL.Path+"/" == h.base && (r.Method == "GET" || r.Method == "HEAD") {
			http.Redirect(w, r, h.base, http.StatusMovedPermanently)
			return
		}
		http.NotFound(w, r)
		return
	}
	if name, ok := strings.CutPrefix(path, funcPath); ok {
		h.serveFunc(w, r, name)
		return
	}
	h.serveSite(w, r, path)
}

func (h *handler) serveFunc(w *clientWriter, r *http.Request, name string) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	origin := r.Header.Get("Origin")
	if len(h.origins) > 0 {
		hd.Add("Vary", "Origin")
	}
	if slices.Contains(h.origins, origin) {
		hd.Set("Cross-Origin-Resource-Policy", "cross-origin")
		hd.Set("Access-Control-Allow-Origin", origin)
		hd.Set("Access-Control-Allow-Credentials", "true")
		if r.Method == "OPTIONS" {
			hd.Set("Access-Control-Allow-Methods", "GET, POST")
			hd.Set("Access-Control-Allow-Headers", "Content-Type")
			hd.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
	} else {
		hd.Set("Cross-Origin-Resource-Policy", "same-origin")
	}
	// The check lets a GET pass, since it should change nothing. Nor should
	// another page make this server work for it, or learn how long it took.
	check := r.WithContext(r.Context())
	check.Method = "POST"
	if h.cross.Check(check) != nil {
		writeError(w, http.StatusForbidden, Errorf(Forbidden, "a page of another origin cannot call this server; if it should, name its origin in web.TrustOrigins"))
		return
	}

	d, run, e := h.find(name)
	if ws.Asked(r) {
		h.serveSocket(w, r, name, d, run, e)
		return
	}
	if e != nil {
		writeError(w, 0, e)
		return
	}
	body, status, e := readRequest(w, r, d)
	if e != nil {
		writeError(w, status, e)
		return
	}

	x := newExchange(w, r)
	ctx := withExchange(r.Context(), x)
	if d.kind == kindStream {
		serveStream(ctx, w, r, d, run, x, body)
		return
	}
	out, err := d.invoke(ctx, run, body, link{})
	if err != nil {
		var e *Error
		if errors.As(err, &e) { // else the client left
			writeError(w, 0, e)
		}
		return
	}
	if d.kind == kindQuery && r.Method == "GET" {
		hd.Set("Cache-Control", "private, no-cache")
		if d.maxAge > 0 {
			hd.Set("Cache-Control", "private, max-age="+strconv.Itoa(int(d.maxAge.Seconds())))
		}
		hd.Add("Vary", "Cookie")
		// Weak: the same result, compressed or not.
		tag := `W/"` + hash(out) + `"`
		hd.Set("ETag", tag)
		if hasTag(r.Header.Get("If-None-Match"), tag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	hd.Set("Content-Type", jsonType)
	writeText(w, r, http.StatusOK, out, nil)
}

// find returns the function with a name, inside its middleware, or the error for
// who asks for one that is not here.
func (h *handler) find(name string) (*decl, runner, *Error) {
	d := lookup(name)
	if d == nil {
		return nil, nil, Errorf(Unimplemented, "this server has no function %q; the client may be of another version", name)
	}
	run := d.guarded()
	if run == nil {
		if _, seen := h.missing.LoadOrStore(name, true); !seen {
			slog.Error("web: " + name + " was called and has no handler in this program: link the file that calls its Handle")
		}
		return nil, nil, Errorf(Unimplemented, "this server does not have the handler of %s", name)
	}
	return d, run, nil
}

// newExchange returns the exchange of a request whose body was read.
func newExchange(w http.ResponseWriter, r *http.Request) *exchange {
	in := r.WithContext(r.Context())
	in.Body = http.NoBody
	return &exchange{r: in, secure: secure(r), put: func(c *http.Cookie) error {
		http.SetCookie(w, c)
		return nil
	}}
}

// secure reports whether the browser of r takes a cookie that is only for
// https: always but for a program under development, on http://localhost, where
// not every browser does. A cookie that is not only for https can be set from a
// subdomain too, so nothing that came through a proxy may count as localhost,
// although the proxy hides the scheme and the host. What gives one away is that
// it is on another computer, a header that it adds, or the Origin of a POST,
// which is the browser's own word.
func secure(r *http.Request) bool {
	if r.TLS != nil || !loopback(r.Host) || !loopback(r.RemoteAddr) {
		return true
	}
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Via"} {
		if r.Header[name] != nil {
			return true
		}
	}
	o, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && o.Host != "" && (o.Scheme == "https" || !loopback(o.Host))
}

// loopback reports whether host, with a port or without, is this computer.
func loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// readRequest returns the encoded request of r, or the error and the status for
// it.
func readRequest(w *clientWriter, r *http.Request, d *decl) (body []byte, status int, _ *Error) {
	switch {
	case d.kind == kindSocket:
		w.Header().Set("Upgrade", "websocket")
		return nil, http.StatusUpgradeRequired, notASocket(d.name)
	case r.Method == "POST":
	case r.Method == "GET" && d.kind == kindQuery:
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return nil, 0, Errorf(Invalid, "the URL's query cannot be read")
		}
		if body := q.Get("q"); int64(len(body)) <= d.maxRequest {
			return []byte(body), 0, nil
		}
		return nil, 0, d.tooLarge()
	default:
		allow := "POST"
		if d.kind == kindQuery {
			allow = "GET, POST"
		}
		w.Header().Set("Allow", allow)
		return nil, http.StatusMethodNotAllowed, Errorf(Invalid, "%s takes %s", d.name, allow)
	}
	// A form of another page can send three types, and this is none of them.
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != jsonType {
		return nil, http.StatusUnsupportedMediaType, Errorf(Invalid, "the request must have the Content-Type %s", jsonType)
	}
	if r.Header.Get("Content-Encoding") != "" {
		return nil, http.StatusUnsupportedMediaType, Errorf(Invalid, "the request must not be compressed")
	}
	if r.ContentLength > d.maxRequest {
		return nil, 0, d.tooLarge()
	}
	// net/http's own writer, which it tells that the body is too large.
	body, err := io.ReadAll(http.MaxBytesReader(w.ResponseWriter, r.Body, d.maxRequest))
	if err != nil {
		w.Header().Set("Connection", "close") // and does not wait for the rest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, 0, d.tooLarge()
		}
		return nil, 0, Errorf(Invalid, "the request did not arrive whole")
	}
	return body, 0, nil
}

// writeError answers with e, and the status of its code unless one is given.
func writeError(w http.ResponseWriter, status int, e *Error) {
	if status == 0 {
		status = e.Code.status()
	}
	b, err := wire.Marshal(e)
	if err != nil {
		b = []byte(`{"code":"internal","message":""}`)
	}
	w.Header().Set("Content-Type", jsonType)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

// hasTag reports whether tag is in the list of an If-None-Match, compared as
// that header is: weak or not.
func hasTag(list, tag string) bool {
	if strings.TrimSpace(list) == "*" {
		return true
	}
	tag = strings.TrimPrefix(tag, "W/")
	for t := range strings.SplitSeq(list, ",") {
		if strings.TrimPrefix(strings.TrimSpace(t), "W/") == tag {
			return true
		}
	}
	return false
}

// accepts reports whether the client takes the content encoding enc.
func accepts(r *http.Request, enc string) bool {
	star := false
	for part := range strings.SplitSeq(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		name, params, _ := strings.Cut(part, ";")
		name = strings.TrimSpace(name)
		q := 1.0
		if v, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
			q, _ = strconv.ParseFloat(v, 64)
		}
		if strings.EqualFold(name, enc) {
			return q > 0
		}
		star = star || name == "*" && q > 0
	}
	return star
}

// forOne is the request of a page that is for one visitor alone, which is sent
// compressed only if a page of this server asked for it, or the visitor did.
// A page of another site could open it again and again with an address of its
// choice, and who listens to the network would learn from each length whether
// the words of the address, when the page shows them, are among the visitor's
// own (the BREACH attack). A browser that does not say who asked gets it whole.
func forOne(r *http.Request) *http.Request {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "same-origin" && s != "none" {
		r = r.WithContext(r.Context())
		r.Header = r.Header.Clone()
		r.Header.Del("Accept-Encoding")
	}
	return r
}

var gzips = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(nil, 5); return z }}

// writeText sends a text, compressed when that is worth it: gz is that already,
// unless nil.
func writeText(w http.ResponseWriter, r *http.Request, status int, b, gz []byte) {
	hd := w.Header()
	hd.Add("Vary", "Accept-Encoding")
	if len(b) >= 1400 && accepts(r, "gzip") { // less fits in one packet anyway
		if gz == nil {
			var buf bytes.Buffer
			z := gzips.Get().(*gzip.Writer)
			z.Reset(&buf)
			_, _ = z.Write(b)
			_ = z.Close()
			gzips.Put(z)
			gz = buf.Bytes()
		}
		b = gz
		hd.Set("Content-Encoding", "gzip")
	}
	hd.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
}

// stopping is the key, in the context of a server's connections, of the context
// that ListenAndServe ends when it shuts down: streams and sockets end then, and
// their clients call again.
type stopping struct{}

// serverStops returns that context, one without an end in another server.
func serverStops(r *http.Request) context.Context {
	if c, ok := r.Context().Value(stopping{}).(context.Context); ok {
		return c
	}
	return context.Background()
}

func serveStream(ctx context.Context, w http.ResponseWriter, r *http.Request, d *decl, run runner, x *exchange, body []byte) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	rc := http.NewResponseController(w)
	var mu sync.Mutex
	begun := false
	line := func(parts ...string) error { // mu is held
		if !begun {
			begun = true
			x.begin()
			w.Header().Set("Content-Type", streamType)
			w.Header().Set("X-Accel-Buffering", "no") // nginx: pass each line on
			w.WriteHeader(http.StatusOK)
		}
		_, err := io.WriteString(w, strings.Join(parts, "")+"\n")
		if err == nil {
			if err = rc.Flush(); errors.Is(err, http.ErrNotSupported) {
				err = nil // the writer of a middleware: the lines arrive late
			}
		}
		if err != nil {
			cancel()
			return fmt.Errorf("%w: %w", errLeft, err) // not the handler's failure
		}
		return nil
	}

	down := serverStops(r).Done()
	stopped := false // under mu: the server ends the stream, not its handler
	ended := false   // under mu: the handler returned
	over := make(chan struct{})
	var beat sync.WaitGroup
	beat.Go(func() {
		t := time.NewTicker(heartbeat)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				// Nothing before the middleware let the caller in: the first line
				// tells the client so. A middleware slower than silence is a server
				// that went silent for it, an Unavailable error.
				mu.Lock()
				if begun {
					_ = line()
				}
				mu.Unlock()
			case <-down:
				mu.Lock()
				stopped = true
				mu.Unlock()
				cancel()
				return
			case <-over:
				return
			}
		}
	})
	_, err := d.invoke(ctx, run, body, link{open: func() error {
		mu.Lock()
		defer mu.Unlock()
		return line()
	}, send: func(b []byte) error {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if ended {
			return errors.New("web: send was called after the handler returned")
		}
		return line(`{"event":`, string(b), `}`)
	}})
	close(over)
	beat.Wait()

	mu.Lock()
	defer mu.Unlock()
	ended = true
	var e *Error
	switch {
	case stopped:
		e = Errorf(Unavailable, "the server is restarting")
	case err == nil:
		_ = line(`{"end":true}`)
		return
	case !errors.As(err, &e):
		return // the client left
	}
	if !begun {
		writeError(w, 0, e)
		return
	}
	if b, err := wire.Marshal(e); err == nil {
		_ = line(`{"error":`, string(b), `}`)
	}
}

// Header sets a header of the pages, or takes a default one away with an empty
// value: Header("Permissions-Policy", "camera=()"),
// Header("Strict-Transport-Security", "max-age=31536000"). For the
// Content-Security-Policy, [CSP] adds to the default one.
func Header(name, value string) HandlerOption {
	return func(h *handler) { h.headers[http.CanonicalHeaderKey(name)] = value }
}

// CSP adds sources to a directive of the pages' Content-Security-Policy, which
// by default lets the app load what its own server has and nothing else:
//
//	web.CSP("connect-src", "https://api.example.com") // web.Fetch there
//	web.CSP("img-src", "https:")
func CSP(directive string, sources ...string) HandlerOption {
	return func(h *handler) {
		if directive == "" || len(sources) == 0 || strings.ContainsAny(directive+strings.Join(sources, " "), ";,\r\n") {
			panic(fmt.Sprintf("web.CSP(%q, %q): give a directive and its sources, one each, without semicolons", directive, sources))
		}
		h.policy[directive] = append(h.policy[directive], sources...)
	}
}

// CrossOriginIsolated isolates the pages from those of other origins (COOP and
// COEP), which is what a browser asks for SharedArrayBuffer and precise timers.
// Files of other origins load only if their server allows it then, and a window
// opened by another site does not know its opener.
func CrossOriginIsolated() HandlerOption { return func(h *handler) { h.isolate = true } }

// Site serves the files of a built app, what "tela build -web" writes: an
// index.html, the program, and whatever else the app loads. Give it the files
// of an embed.FS ([fs.Sub]) or of a folder:
//
//	root, err := os.OpenRoot("dist")
//	...
//	web.Site(root.FS())
//
// A file with a .br or .gz beside it is sent compressed to who takes it. One
// with a hash in its name (app.5f3a9c01.wasm: a dot and eight or more
// hexadecimal digits before the extension) is kept by browsers for a year, and
// any other is asked for each time and answered with a few bytes when it did not
// change. A path that is no file and looks like none, such as /notes/3, is a
// screen of the app and gets its page from [Pages], /notes/3.html,
// /notes/3/index.html or, without them, the page that any address of the app
// may have: 404.html, or index.html. A path that looks like a file and is none,
// such as /files/report.pdf, is a screen too when a route that starts with a
// word written out ("files/*") has it, and a 404 otherwise. Files and folders
// whose name starts with a dot are not served, but for .well-known.
//
// An address that the app has no route for is answered with the status 404 and
// the site's 404.html, when the site says which ones it has: what "tela build
// -web" writes does.
func Site(files fs.FS) HandlerOption {
	if files == nil {
		panic("web.Site(nil): pass the files of the built app")
	}
	return func(h *handler) { h.site = &site{files: files} }
}

// Page is what [Render] puts in the index.html of a path.
type Page struct {
	// Status of the answer, 200 when it is 0: 404 for a path that the app
	// shows as not found.
	Status int
	// Title of the page. It replaces that of index.html.
	Title string
	// Head is HTML for the end of the head element: a description, a preview
	// for social networks, styles.
	Head string
	// Body is HTML for the app's place in the page, <div id="tela">: what the
	// page shows until the program's first frame, and all that a search engine
	// reads. Head and Body are written as they are; escape in them what a user
	// wrote (html.EscapeString).
	Body string
}

// Render makes the page of each path of the app on the server from HTML of your
// own; [Pages] does it from the app's screens. f gets the
// request of a page, never of a file, and returns what to put in the site's
// index.html, or nil for nothing. An error that is an [*Error] gives the page its
// status, and any other is logged; both leave the index.html as it is, so that
// the app opens and says it itself.
func Render(f func(r *http.Request) (*Page, error)) HandlerOption {
	return func(h *handler) { h.render = f }
}

// defaultPolicy lets a page run what its own server has. 'wasm-unsafe-eval' is
// what compiling WebAssembly needs, and it does not allow eval; the styles that
// scripts and rendered HTML set are inline ones. securityPolicy adds
// the hashes of the page's own scripts.
var defaultPolicy = map[string][]string{
	"default-src":     {"'self'"},
	"script-src":      {"'self'", "'wasm-unsafe-eval'"},
	"style-src":       {"'self'", "'unsafe-inline'"},
	"img-src":         {"'self'", "data:", "blob:"},
	"font-src":        {"'self'", "data:"},
	"media-src":       {"'self'", "blob:"},
	"worker-src":      {"'self'", "blob:"},
	"object-src":      {"'none'"},
	"base-uri":        {"'self'"},
	"form-action":     {"'self'"},
	"frame-ancestors": {"'self'"},
}

// gpuScript allows the script that the app's GPU renderer adds to its page.
var gpuScript = sync.OnceValue(webjs.Policy)

// securityPolicy returns the policy of a page whose inline scripts have these
// hashes.
func (h *handler) securityPolicy(scripts []string) string {
	p := maps.Clone(defaultPolicy)
	add := func(directive string, sources ...string) {
		from, ok := p[directive]
		if !ok && strings.HasSuffix(directive, "-src") {
			from = p["default-src"] // what the directive had until now
		}
		if slices.Contains(from, "'none'") {
			from = nil
		}
		p[directive] = append(slices.Clone(from), sources...)
	}
	for d, s := range h.policy {
		add(d, s...)
	}
	if !slices.Contains(p["script-src"], "'unsafe-inline'") { // hashes turn it off
		add("script-src", scripts...)
		add("script-src", gpuScript())
	}
	var b strings.Builder
	for _, d := range slices.Sorted(maps.Keys(p)) {
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		b.WriteString(d + " " + strings.Join(p[d], " "))
	}
	return b.String()
}

// pageHeaders sets the headers of a page.
func (h *handler) pageHeaders(hd http.Header, policy string) {
	hd.Set("Content-Security-Policy", policy)
	hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if h.isolate {
		hd.Set("Cross-Origin-Opener-Policy", "same-origin")
		hd.Set("Cross-Origin-Embedder-Policy", "require-corp")
	}
	for k, v := range h.headers {
		if v == "" {
			hd.Del(k)
		} else {
			hd.Set(k, v)
		}
	}
}
