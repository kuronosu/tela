package telatest

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/webshell"
)

// Page is the answer of a web app's server to the request of a page, for a
// test of what its visitors get before any program runs:
//
//	page := telatest.OpenPage(t, web.Handler(web.Pages(App)), "/posts/tea")
//	page.ExpectText("Green tea")
//	page.ExpectNoProgram()
//	if page.Status != 200 || page.Title != "Green tea" { ... }
//
// [Page.Start] starts the app from the page, as the browser does.
type Page struct {
	// Path is the address that was asked for, Status the answer's code and
	// Header its header, with the Location of a redirect.
	Path   string
	Status int
	Header http.Header
	// HTML is the document, and Title its title.
	HTML, Title string
	// Links are the addresses of its links, in the order of the page.
	Links []string
	// Needs says what in the page needs the app's program, such as "a handler
	// of click (<button> "Save" in main.editor)". Without any, the page is sent
	// without the program.
	Needs []string

	tb     testing.TB
	text   string
	data   []byte
	cookie []*http.Cookie
}

// OpenPage asks h, a [web.Handler], for the page of a path such as
// "/posts/tea?edit=1". The edits change the request first: a cookie, a language.
//
//	page := telatest.OpenPage(t, server, "/me", func(r *http.Request) { r.AddCookie(session) })
//
// [web.Handler]: https://pkg.go.dev/github.com/kuronosu/tela/web#Handler
func OpenPage(tb testing.TB, h http.Handler, path string, edits ...func(*http.Request)) *Page {
	tb.Helper()
	r := httptest.NewRequest("GET", path, nil)
	r.Host, r.RemoteAddr = "localhost", "127.0.0.1:1"
	r.Header.Set("Accept", "text/html")
	for _, edit := range edits {
		edit(r)
	}
	var notes webshell.Notes
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), webshell.NotesKey{}, &notes)))
	res := w.Result()
	p := &Page{Path: path, Status: res.StatusCode, Header: res.Header, HTML: w.Body.String(), Needs: notes.Needs, data: notes.Data, tb: tb, cookie: res.Cookies()}
	p.read()
	return p
}

var (
	pageComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	// The elements whose content is not text of the page. The ones for no
	// scripts and for a dark window repeat it.
	pageHidden = regexp.MustCompile(`(?is)<(script|style|noscript|template|svg)\b.*?</(script|style|noscript|template|svg)>`)
	pageTitle  = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
	pageHead   = regexp.MustCompile(`(?is)<head>.*?</head>`)
	pageLink   = regexp.MustCompile(`(?is)<a\b[^>]*?\shref="([^"]*)"`)
	pageMeta   = regexp.MustCompile(`(?is)<(?:meta (?:name|property)|link rel)="([^"]*)" (?:content|href)="([^"]*)"`)
	pageTag    = regexp.MustCompile(`(?s)</?([a-zA-Z0-9]+)(?:"[^"]*"|'[^']*'|[^>"'])*>`)
)

// read finds the parts of the document. It is no parser: the pages are those
// that internal/webhtml writes, which escapes every '<' and '"'.
func (p *Page) read() {
	doc := pageComment.ReplaceAllString(p.HTML, "")
	doc = pageHidden.ReplaceAllString(doc, "")
	if m := pageTitle.FindStringSubmatch(doc); m != nil {
		p.Title = html.UnescapeString(m[1])
	}
	doc = pageHead.ReplaceAllString(doc, "")
	for _, m := range pageLink.FindAllStringSubmatch(doc, -1) {
		p.Links = append(p.Links, html.UnescapeString(m[1]))
	}
	inline := []string{"a", "span", "b", "i", "u", "s", "em", "strong", "code", "mark", "small", "sub", "sup"}
	doc = pageTag.ReplaceAllStringFunc(doc, func(tag string) string {
		if name := pageTag.FindStringSubmatch(tag)[1]; slices.Contains(inline, strings.ToLower(name)) {
			return ""
		}
		return " "
	})
	p.text = strings.Join(strings.Fields(html.UnescapeString(doc)), " ")
}

// Text returns the text of the page, with one space between its parts.
func (p *Page) Text() string { return p.text }

// Meta returns what the page says about itself under a name, "description",
// "og:image", "robots" or "canonical", and "" when it does not.
func (p *Page) Meta(name string) string {
	for _, m := range pageMeta.FindAllStringSubmatch(p.HTML, -1) {
		if m[1] == name {
			return html.UnescapeString(m[2])
		}
	}
	return ""
}

// ExpectText fails the test when the page does not have the text, which may
// go over the end of an element.
func (p *Page) ExpectText(text string) {
	p.tb.Helper()
	if !strings.Contains(p.text, strings.Join(strings.Fields(text), " ")) {
		p.tb.Fatalf("telatest: the page %s (status %d) does not have the text %q; it has:\n%s", p.Path, p.Status, text, p.text)
	}
}

// ExpectNoText fails the test when the page has the text.
func (p *Page) ExpectNoText(text string) {
	p.tb.Helper()
	if strings.Contains(p.text, strings.Join(strings.Fields(text), " ")) {
		p.tb.Fatalf("telatest: the page %s has the text %q:\n%s", p.Path, text, p.text)
	}
}

// ExpectNoProgram fails the test when something in the page needs the app's
// program.
func (p *Page) ExpectNoProgram() {
	p.tb.Helper()
	if len(p.Needs) > 0 {
		p.tb.Fatalf("telatest: the page %s needs the app's program for:\n\t%s", p.Path, strings.Join(p.Needs, "\n\t"))
	}
}

// Cookie returns a cookie that the answer sets, nil for none.
func (p *Page) Cookie(name string) *http.Cookie {
	for _, c := range p.cookie {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Start starts the app in the page, as its program does in a browser: at the
// same address, and with the answers that the page has, which web.UseQuery
// shows without asking for them again.
//
//	calls := 0 // counted by the handler of ListPosts
//	app := telatest.OpenPage(t, server, "/").Start(App)
//	app.ExpectText("Green tea")
//	if calls != 1 { ... } // the server's
//
// The functions run in the test's program, as web.Handler was given them.
func (p *Page) Start(app tela.App, opts ...Option) *App {
	p.tb.Helper()
	return MountApp(p.tb, app, append([]Option{URL(p.Path), func(c *config) { c.pageData = p.data }}, opts...)...)
}
