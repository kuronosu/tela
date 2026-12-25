//go:build !js

package web

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"container/list"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/internal/webshell"
)

// Pages makes the pages of the app on the server, one for each request:
// the screen of the address as HTML, with what its [UseQuery] calls
// answer to whoever asks. [Main] has it already.
//
//	web.ListenAndServe(":8080", web.Site(files), web.Pages(App))
//
// The browser shows the page at once, a search engine reads it, and the
// program, when there is one to load, starts with the answers that the page
// has: it does not ask for them again and shows no loading state. A page that
// needs no program is sent without one, also when its content came from a
// database: text, links, images and the forms of [SubmitTo] do not, what has a
// handler or an effect does. Without a [Site] there is no program for any.
//
// What runs on the server is the first build of the components and the functions
// of UseQuery, with the cookies of the request, so that [Use] and [Sessions]
// know who asks. Effects do not run, nor does tela.UseAsync, whose place is the
// user's computer: what it loads shows as loading until the program runs. A
// function that takes more than three seconds shows so too, and the page is not
// kept.
//
// The page of an app with catalogs of package i18n is in the visitor's
// language, from the request's Accept-Language (i18n.UseLocale), unless the
// app chose one, and is kept for each language apart.
//
// [Head] gives a page its title, its description and its status, and lets it be
// kept for others to get. router.Navigate is a redirect, and an address without
// a route is answered with the status 404.
//
// Components are built one at a time in a program, whatever the requests, so a
// Build must not wait for anything: that is what a [Query] is for.
func Pages(app tela.App) HandlerOption {
	if app.Root == nil {
		panic("web.Pages(tela.App{...}): the App has no Root, which is what the pages show")
	}
	return func(h *handler) { h.pages = &pages{app: app, wait: pageWait, slots: make(chan struct{}, maxPages)} }
}

const (
	// pageWait is how long a page waits for its functions.
	pageWait = 3 * time.Second
	// maxPages is how many pages are made at once, most of them waiting for
	// their functions; for one more the program is sent alone.
	maxPages = 256
	// keptBytes is the memory of the pages that are kept (Head.MaxAge), and
	// fileBytes that of the images that pages refer to.
	keptBytes = 32 << 20
	fileBytes = 64 << 20
)

// pages makes the pages of an app.
type pages struct {
	app   tela.App
	base  string
	root  core.Node
	r     *webhtml.Renderer
	wait  time.Duration
	slots chan struct{}
	files store[*pageFile]
	kept  store[*madePage]
	// mark is where the token of a visitor goes in the pages. It is random and
	// never sent: a text of somebody else that had it, such as the address of an
	// image, would get the token.
	mark string
	// said are the messages that the log has: every page makes the app anew.
	said  sync.Map
	spoke atomic.Int32
}

// start is called when the options of the handler are known.
func (p *pages) start(h *handler) {
	p.base = h.base
	p.mark = rand.Text()
	p.files.max, p.kept.max = fileBytes, keptBytes
	p.root = core.NodeOf(p.app.Root)
	theme, scheme := p.app.Theme, p.app.ColorScheme
	if v, ok := p.app.Root.(tela.Preview); ok { // as tela.Run
		theme = cmp.Or(v.Theme, theme)
		if v.ColorScheme == tela.Light || v.ColorScheme == tela.Dark {
			scheme = v.ColorScheme
		}
	}
	fonts := make([]core.Font, len(p.app.Fonts))
	for i, f := range p.app.Fonts {
		fonts[i] = core.Font(f)
	}
	// Those of tela.FontURL are for the browser alone: the pages name them.
	here := slices.DeleteFunc(slices.Clone(fonts), func(f core.Font) bool {
		_, _, ok := f.Fetched()
		return ok
	})
	if err := core.CheckFonts(here); err != nil {
		panic("web.Pages: " + err.Error())
	}
	// For the text of the canvases only. Never the server's own fonts.
	coll, _ := core.NewFontCollection(here, nil, nil)
	p.r = webhtml.New(webhtml.Options{
		Config: core.Config{
			RootClass: p.app.RootClass, ColorScheme: scheme, Theme: (*core.Theme)(theme), ClassAliases: p.app.ClassAliases,
			IgnoreTextScale: p.app.IgnoreTextScale, Dev: core.ResolveDev(p.app.Dev), Debug: core.DebugOff, Fonts: coll,
			Log: func(msg string) { p.say(slog.LevelError, msg) }, Warn: func(msg string) { p.say(slog.LevelWarn, msg) },
		},
		Fonts: fonts, Files: h.site.fsys(), Wait: p.wait, Base: p.base, Served: true, FormToken: p.mark, PageFonts: h.site.shell().fonts,
	})
	for _, f := range p.r.Fonts() {
		if f.Data == nil {
			continue // a file of the site
		}
		p.files.put(f.Name, &pageFile{asset: f}, 0) // they stay
	}
}

// maxSaid is how many different messages the log gets about the pages: who
// asks chooses the addresses that are in them.
const maxSaid = 1000

// say logs a message once.
func (p *pages) say(level slog.Level, msg string) {
	if p.spoke.Load() >= maxSaid {
		return
	}
	if _, seen := p.said.LoadOrStore(msg, true); !seen && p.spoke.Add(1) <= maxSaid {
		slog.Log(context.Background(), level, msg)
	}
}

// madePage is the answer to a request of a page.
type madePage struct {
	status   int
	location string // of a redirect
	cookies  []*http.Cookie
	// personal is why it is for whoever asked alone, "" for everyone, and
	// age how long it is good for others.
	personal string
	age      time.Duration
	// failed says that it lacks something that another try may have.
	failed bool
	doc    []byte
	gz     []byte
	tag    string
	// form says that doc has a form that the browser sends, with pages.mark.
	form   bool
	policy string // the Content-Security-Policy
	needs  []string
	data   []byte

	at      time.Time
	remakes atomic.Bool
}

// address returns the address in the app of a request for name.
func (p *pages) address(r *http.Request, name string) string {
	path := strings.TrimPrefix(r.URL.EscapedPath(), p.base)
	if path == r.URL.EscapedPath() { // %-escapes in the base path
		path = (&url.URL{Path: name}).EscapedPath()
	}
	at := "/" + path
	if at == "/index.html" {
		at = "/"
	}
	if r.URL.RawQuery != "" {
		at += "?" + r.URL.RawQuery
	}
	return at
}

// language is the app's locale for who asked for a page ("" for the server's),
// and whether another Accept-Language could get another.
func language(r *http.Request) (lang string, varies bool) {
	if core.MatchLanguages == nil {
		return "", false
	}
	return core.MatchLanguages(strings.Join(r.Header.Values("Accept-Language"), ","))
}

// pageKey is what a page is kept under. The scheme and the host are in the
// addresses that the page says of itself.
func (h *handler) pageKey(r *http.Request, sh *shell, at, lang string) string {
	return strings.Join([]string{h.forwardedProto(r), lang, sh.version, r.Host, at}, "\x00")
}

// servePage answers the address name of the app.
func (p *pages) servePage(w http.ResponseWriter, r *http.Request, h *handler, name string) {
	at, sh := p.address(r, name), h.site.shell()
	lang, langs := language(r)
	key := h.pageKey(r, sh, at, lang)
	m, ok := p.kept.get(key)
	if ok {
		if old := time.Since(m.at); old > 2*m.age {
			ok = false
		} else if old > m.age && m.remakes.CompareAndSwap(false, true) {
			go p.remake(m, key, anyone(r), h, sh, at, lang)
		}
	}
	if !ok {
		if m = p.make(r, h, sh, at, lang, newPageExchange(r), nil); m == nil {
			return // the client left
		}
		p.keep(key, m)
	}
	if langs {
		w.Header().Add("Vary", "Accept-Language")
	}
	m.serve(w, r, h)
}

// remake makes the page m again, while its visitors get m. One that cannot be
// made now is not kept in its place: m is good until it is too old.
func (p *pages) remake(m *madePage, key string, r *http.Request, h *handler, sh *shell, at, lang string) {
	defer m.remakes.Store(false)
	defer func() {
		// net/http does it for a request, and nobody for this goroutine.
		if v := recover(); v != nil {
			slog.Error("web: the page "+at+" failed", "panic", fmt.Sprintf("%v\n%s", v, debug.Stack()))
		}
	}()
	if again := p.make(r, h, sh, at, lang, newPageExchange(r), nil); again != nil && !again.failed {
		p.keep(key, again)
	}
}

// anyone returns r without what says who sent it, for a page that is made
// when nobody waits for it.
func anyone(r *http.Request) *http.Request {
	r = r.Clone(context.WithoutCancel(r.Context()))
	r.Header.Del("Cookie")
	r.Header.Del("Authorization")
	return r
}

func (p *pages) keep(key string, m *madePage) {
	if m == nil {
		return
	}
	if m.age <= 0 || m.personal != "" {
		p.kept.drop(key)
		return
	}
	if !m.form { // else each visitor gets another text
		m.gz = gzipped(m.doc)
	}
	p.kept.put(key, m, len(m.doc)+len(m.gz)+len(key)+1<<10)
}

func (m *madePage) serve(w http.ResponseWriter, r *http.Request, h *handler) {
	if n, _ := r.Context().Value(webshell.NotesKey{}).(*webshell.Notes); n != nil {
		n.Needs, n.Data = m.needs, m.data
	}
	hd := w.Header()
	for _, c := range m.cookies {
		http.SetCookie(w, c)
	}
	cache := "no-cache"
	switch {
	case m.personal != "" || m.form:
		// Not no-store: going back to it would lose what was typed.
		cache = "private, no-cache"
		hd.Add("Vary", "Cookie")
	case m.age > 0:
		s := strconv.Itoa(int(m.age.Seconds()))
		cache = "public, max-age=0, s-maxage=" + s + ", stale-while-revalidate=" + s
	}
	hd.Set("Cache-Control", cache)
	if m.location != "" {
		// Not http.Redirect, which cleans the path: "/./\example.com" would
		// name another host.
		hd.Set("Location", m.location)
		w.WriteHeader(m.status)
		return
	}
	h.pageHeaders(hd, m.policy)
	hd.Set("Content-Type", types[".html"])
	tag, doc := m.tag, m.doc
	var secret []byte
	if m.form {
		if secret = h.formSecret(r); secret == nil {
			secret = h.newFormSecret(w, r)
		}
		// The page that the browser has is good while its cookie is the same.
		tag = `W/"` + hash(append([]byte(tag), secret...)) + `"`
	}
	hd.Set("ETag", tag)
	if m.status == http.StatusOK && hasTag(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if m.form {
		doc = bytes.ReplaceAll(doc, []byte(h.pages.mark), []byte(formToken(secret)))
	}
	if m.personal != "" {
		r = forOne(r)
	}
	writeText(w, r, m.status, doc, m.gz)
}

// newPageExchange returns the exchange of the request of a page, whose cookies
// go with it when it is made.
func newPageExchange(r *http.Request) *exchange {
	in := r.WithContext(r.Context())
	in.Body = http.NoBody
	return &exchange{r: in, secure: secure(r), put: func(*http.Cookie) error { return nil }}
}

// make makes the page of an address, and returns nil when the client left. sent
// is the form that it answers, whose call had x too; nil for none.
func (p *pages) make(r *http.Request, h *handler, sh *shell, at, lang string, x *exchange, sent *sentForm) *madePage {
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		p.say(slog.LevelWarn, fmt.Sprintf("web.Pages: %d pages are being made, so some are sent without their screen; their functions take too long", maxPages))
		return p.without(h, sh, http.StatusServiceUnavailable)
	}

	as := &answers{}
	ctx := context.WithValue(withExchange(watched{r.Context(), x}, x), answersKey{}, as)
	if lang != "" {
		ctx = core.WithLocale(ctx, lang)
	}
	var again *core.SentForm // with what was sent, to correct it
	if sent != nil {
		if ctx = context.WithValue(ctx, sentKey{}, sent); sent.err != nil {
			again = &sent.SentForm
		}
	}
	page, err := p.r.RenderFor(ctx, p.root, at, again)
	data, dataErr := as.end()
	x.mu.Lock()
	x.put = func(*http.Cookie) error { return errBegun }
	m := &madePage{status: http.StatusOK, cookies: x.set, at: time.Now()}
	x.mu.Unlock()
	if sent != nil {
		m.personal = "a form"
	} else if w := x.read.Load(); w != nil {
		m.personal = *w
	} else if len(m.cookies) > 0 {
		m.personal = "a cookie that it sets"
	}
	if r.Context().Err() != nil {
		return nil
	}
	if err = cmp.Or(err, dataErr); err != nil {
		// The page of the request is what a browser reports, not what failed.
		slog.Error("web: the page "+at+" failed", "error", err)
		return p.without(h, sh, http.StatusInternalServerError)
	}

	about := page.About
	if page.Redirect != "" {
		m.location = p.location(page.Redirect)
		if m.status = http.StatusFound; about.Status == 301 || about.Status == 303 || about.Status == 307 || about.Status == 308 {
			m.status = about.Status
		}
		m.personal = cmp.Or(m.personal, "a redirect")
		return m
	}
	switch {
	case about.Status >= 200 && about.Status < 600:
		m.status = about.Status
	case page.Missing || as.missing:
		m.status = http.StatusNotFound
	}
	m.failed = as.failed || page.Late || m.status >= 500
	if m.age = about.MaxAge; m.age > 0 {
		switch {
		case m.failed, sent != nil:
			m.age = 0
		case m.personal != "":
			p.say(slog.LevelWarn, "web: the page "+at+" has a MaxAge in its web.Head and is not kept: it depends on who asks, as it reads "+m.personal)
		}
	}

	m.needs, m.data = page.Needs, data
	t, scripts := sh.plain, sh.plainScripts
	switch {
	case page.Static():
	case sent != nil:
		// The program would start without the error and what was typed. This page
		// is for who runs none, or has a form in a page without it.
		p.say(slog.LevelWarn, "web: the page "+at+", as the answer to its form, is sent without the app's program, which it needs: "+strings.Join(page.Needs, "; "))
	default:
		if n := r.Context().Value(webshell.NotesKey{}); sh.program == nil && n == nil {
			p.say(slog.LevelWarn, fmt.Sprintf("web: the page %s needs the app's program, which this server does not have (web.Site, tela build -web): %s", at, strings.Join(page.Needs, "; ")))
		} else if sh.program != nil {
			t, scripts = sh.program, sh.programScripts
		}
	}
	if t != sh.program {
		data = nil
	}
	for _, a := range page.Assets {
		if _, ok := p.files.get(a.Name); !ok && a.Data != nil {
			p.files.put(a.Name, &pageFile{asset: a}, len(a.Data))
		}
	}
	origin := "https://" + r.Host
	if !x.secure {
		origin = "http://" + r.Host
	}
	if proto := h.forwardedProto(r); proto != "" {
		origin = proto + "://" + r.Host
	}
	if !hostName.MatchString(r.Host) {
		origin = ""
	}
	title, meta := p.r.Meta(page, webhtml.App{Title: p.app.Title, Description: p.app.Description, Origin: origin})
	for _, w := range page.Warnings {
		p.say(slog.LevelWarn, "web: the page "+at+" is not as the app shows it: "+w)
	}
	m.doc, err = t.Fill(webshell.Screen{
		Lang: page.Lang, Dir: page.Dir,
		Head: `<base href="` + html.EscapeString(p.base) + `">` + page.Head() + "<title>" + html.EscapeString(title) + "</title>" + meta,
		Root: page.Root, Body: page.Body, DarkRoot: page.DarkRoot, DarkBody: page.DarkBody, Data: data,
	})
	if err != nil {
		slog.Error("web: the page "+at+" failed", "error", err)
		return p.without(h, sh, http.StatusInternalServerError)
	}
	m.form = bytes.Contains(m.doc, []byte(p.mark))
	m.tag = `W/"` + hash(bytes.ReplaceAll(m.doc, []byte(p.mark), nil)) + `"`
	m.policy = h.securityPolicy(scripts)
	return m
}

// location returns an address of the app for a header.
func (p *pages) location(at string) string { return inHeader(p.base + strings.TrimLeft(at, `/\`)) }

// inHeader escapes what a location may have and a URL in a header may not: a
// backslash first of all, which browsers read as a slash.
func inHeader(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("\\\"<>^`{|}", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

var hostName = regexp.MustCompile(`^([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?$`)

// withoutScreen is madePage.personal of a page that could not be made.
const withoutScreen = "a failure"

// without returns a page without a screen: that of the program, which shows it
// itself, or else a few words.
func (p *pages) without(h *handler, sh *shell, status int) *madePage {
	m := &madePage{status: status, personal: withoutScreen, failed: true}
	if doc := h.site.anyPage(); doc != nil {
		if status == http.StatusServiceUnavailable {
			m.status = http.StatusOK // nothing is missing for a browser
		}
		m.policy = h.securityPolicy(inlineScripts(doc))
		m.doc = withBase(doc, h.base)
	} else {
		words := "Something went wrong here. Try again in a while."
		m.doc, _ = sh.plain.Fill(webshell.Screen{Head: "<title>" + html.EscapeString(p.app.Title) + "</title>", Body: "<p>" + words + "</p>"})
		m.policy = h.securityPolicy(nil)
	}
	m.tag = `W/"` + hash(m.doc) + `"`
	return m
}

// watched is the context of a request that takes note when the page reads
// something from it that this package did not put there: a middleware around
// Handler may have told it who the user is.
type watched struct {
	context.Context
	x *exchange
}

func (w watched) Value(key any) any {
	v := w.Context.Value(key)
	if v == nil || key == contextKey || key == http.ServerContextKey || key == http.LocalAddrContextKey {
		return v
	}
	w.x.watch(fmt.Sprintf("the %T of the request's context", key))
	return v
}

// contextKey is the one that package context finds a parent with.
var contextKey = func() any {
	k := &keyOf{Context: context.Background()}
	_, cancel := context.WithCancel(k)
	cancel()
	return k.key
}()

type keyOf struct {
	context.Context
	key any
}

func (k *keyOf) Done() <-chan struct{} { return make(chan struct{}) }
func (k *keyOf) Value(key any) any     { k.key = cmp.Or(k.key, key); return nil }

// pageFile is a file that a page refers to, compressed when it is first asked
// for so.
type pageFile struct {
	asset *webhtml.Asset
	once  sync.Once
	gz    []byte
}

// pageAsset is the name of one: its content names it.
var pageAsset = regexp.MustCompile(`^tela\.[0-9a-f]{16}\.[a-z0-9]+$`)

// serveFile answers with a file that a page has, and reports whether there is
// one.
func (p *pages) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	if !pageAsset.MatchString(name) {
		return false
	}
	f, ok := p.files.get(name)
	if !ok {
		a := webhtml.FindAsset(name)
		if a == nil {
			return false
		}
		f = &pageFile{asset: a}
		p.files.put(name, f, len(a.Data))
	}
	hd := w.Header()
	hd.Set("Content-Type", f.asset.Type)
	hd.Set("Cache-Control", "public, max-age=31536000, immutable")
	hd.Set("Cross-Origin-Resource-Policy", "same-origin")
	if strings.HasPrefix(f.asset.Type, "image/") {
		hd.Set("Cross-Origin-Resource-Policy", "cross-origin") // the previews of others
		hd.Set("Content-Security-Policy", svgPolicy)
	}
	hd.Set("ETag", `"`+name+`"`)
	if hasTag(r.Header.Get("If-None-Match"), hd.Get("ETag")) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	if t := f.asset.Type; t == "image/svg+xml" || t == "font/ttf" || t == "font/otf" {
		f.once.Do(func() { f.gz = gzipped(f.asset.Data) })
		writeText(w, r, http.StatusOK, f.asset.Data, f.gz)
		return true
	}
	hd.Set("Content-Length", strconv.Itoa(len(f.asset.Data)))
	if r.Method != "HEAD" {
		_, _ = w.Write(f.asset.Data)
	}
	return true
}

func gzipped(b []byte) []byte {
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = z.Write(b)
	_ = z.Close()
	return buf.Bytes()
}

// store keeps values up to max bytes; the one that nobody asked for the
// longest goes first.
type store[T any] struct {
	max int

	mu    sync.Mutex
	size  int
	order list.List // of *stored[T], the latest first
	at    map[string]*list.Element
}

type stored[T any] struct {
	key  string
	v    T
	size int
}

func (s *store[T]) get(key string) (v T, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.at[key]
	if !ok {
		return v, false
	}
	s.order.MoveToFront(e)
	return e.Value.(*stored[T]).v, true
}

// put keeps v, for good when its size is 0.
func (s *store[T]) put(key string, v T, size int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(key)
	if s.at == nil {
		s.at = map[string]*list.Element{}
	}
	s.at[key] = s.order.PushFront(&stored[T]{key, v, size})
	s.size += size
	for e := s.order.Back(); e != nil && s.size > s.max; {
		before := e.Prev()
		if o := e.Value.(*stored[T]); o.size > 0 && o.key != key {
			s.remove(o.key)
		}
		e = before
	}
}

func (s *store[T]) drop(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(key)
}

func (s *store[T]) remove(key string) {
	if e, ok := s.at[key]; ok {
		s.order.Remove(e)
		delete(s.at, key)
		s.size -= e.Value.(*stored[T]).size
	}
}

// shell is what the built app says for its server, ready to fill in.
type shell struct {
	program, plain               *webshell.Template
	programScripts, plainScripts []string
	routes                       []string
	devKey                       string
	fonts                        *webshell.Fonts
	local                        bool
	version                      string // of the file
}

var noShell = &shell{plain: webshell.Plain}

// shell returns that of the site's files, read again when they change.
func (s *site) shell() *shell {
	if s == nil {
		return noShell
	}
	info, err := fs.Stat(s.files, webshell.Name)
	if err != nil {
		return noShell
	}
	version := info.ModTime().String() + strconv.FormatInt(info.Size(), 10)
	if sh := s.read.Load(); sh != nil && sh.version == version {
		return sh
	}
	sh, err := readShell(s.files)
	if err != nil {
		slog.Error("web.Site: " + webshell.Name + ": " + err.Error())
		sh = &shell{plain: webshell.Plain}
	}
	sh.version = version
	s.read.Store(sh)
	return sh
}

func readShell(files fs.FS) (*shell, error) {
	b, err := fs.ReadFile(files, webshell.Name)
	if err != nil {
		return nil, err
	}
	var in webshell.Site
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, err
	}
	sh := &shell{routes: in.Routes, devKey: in.DevKey, fonts: in.Fonts, local: in.Local}
	if sh.plain, err = webshell.Parse(in.Plain); err != nil {
		return nil, err
	}
	sh.plainScripts = inlineScripts(sh.plain.Page())
	if in.Program != "" {
		if sh.program, err = webshell.Parse(in.Program); err != nil {
			return nil, err
		}
		sh.programScripts = append(inlineScripts(sh.program.Page()), scriptSource([]byte(webshell.DarkScript)))
	}
	return sh, nil
}

// anyPage returns the page for an address that has none of its own: that of
// the program without a screen, nil for a site without a program.
func (s *site) anyPage() []byte {
	if s == nil {
		return nil
	}
	if _, err := fs.Stat(s.files, manifestName); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	b, err := fs.ReadFile(s.files, notFoundName)
	if err != nil {
		return nil
	}
	return b
}

// The names of webdist, whose package a server does not link.
const (
	notFoundName = "404.html"
	manifestName = "manifest.webmanifest"
)
