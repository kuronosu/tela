//go:build !js

package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/webdist"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// A blog whose posts are in a database, with a page for who signed in.

type article struct {
	Slug, Title, Body string
	At                time.Time
}

type none = web.None

var (
	blogPosts  = web.Query[none, []article]("blog.posts")
	blogPost   = web.Query[string, article]("blog.post")
	blogMe     = web.Query[none, string]("blog.me")
	blogSignIn = web.Mutation[string, none]("blog.signin")
	blogSlow   = web.Query[int, string]("blog.slow")
	blogBreaks = web.Query[none, string]("blog.breaks")
	blogEcho   = web.Query[string, string]("blog.echo")
	blogOuter  = web.Query[none, string]("blog.outer")

	blogSessions = web.Sessions[string]{Name: "blog", Keys: []string{strings.Repeat("blog key", 4)}}

	postReads atomic.Int32
	slowEnd   atomic.Int32
)

// evil closes what it can: the text, an attribute, the script of the data.
const evil = `</script><script>alert(1)</script><!--"'><img src=x onerror=alert(1)>` + "\u2028&amp;"

type userKey struct{}

func init() {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	posts := []article{{"tea", "Green tea", "It is a plant that grows on the hills of many countries.", at}, {"evil", evil, evil, at}}
	blogPosts.Handle(func(context.Context, none) ([]article, error) { postReads.Add(1); return posts, nil })
	blogPost.Handle(func(_ context.Context, slug string) (article, error) {
		for _, p := range posts {
			if p.Slug == slug {
				return p, nil
			}
		}
		return article{}, web.Errorf(web.NotFound, "there is no post %q", slug)
	})
	blogMe.Handle(func(ctx context.Context, _ none) (string, error) {
		who, ok := blogSessions.Get(ctx)
		if !ok {
			return "", web.Unauthorized
		}
		return who, nil
	})
	blogSignIn.Handle(func(ctx context.Context, who string) (none, error) { return none{}, blogSessions.Set(ctx, who) })
	blogSlow.Handle(func(ctx context.Context, ms int) (string, error) {
		defer slowEnd.Add(1)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(ms) * time.Millisecond):
			return "slow answer", nil
		}
	})
	blogBreaks.Handle(func(context.Context, none) (string, error) {
		return "", errors.New("the password of the database is hunter2")
	})
	blogEcho.Handle(func(_ context.Context, s string) (string, error) { return "echo " + s, nil })
	blogOuter.Handle(func(ctx context.Context, _ none) (string, error) {
		who, _ := ctx.Value(userKey{}).(string)
		return "outer " + who, nil
	})
}

func layout() tela.Node {
	return Div(web.Head{Description: "A blog about tea.", Image: "/preview.png"},
		Div(router.Link{To: "/", Text: "Home"}, router.Link{To: "/me", Text: "Me"}), Div(router.Outlet()))
}

func postList() tela.Node {
	posts := web.UseQuery(blogPosts, none{})
	if posts.IsPending {
		return P(Text("Loading posts"))
	}
	return Div(web.Head{MaxAge: time.Minute}, H1(Text("Posts")), Div(Map(posts.Data, func(p article) tela.Node {
		return tela.WithKey(Div(router.Link{To: "/posts/" + p.Slug, Text: p.Title}), p.Slug)
	})))
}

func postPage() tela.Node {
	p := web.UseQuery(blogPost, router.UseParams()["slug"])
	switch {
	case p.IsPending:
		return P(Text("Loading post"))
	case p.Err != nil:
		return P(Text("Sorry: " + p.Err.Error()))
	}
	return Div(web.Head{Title: p.Data.Title, Description: p.Data.Body, Canonical: "/posts/" + p.Data.Slug},
		H1(Text(p.Data.Title)), P(Text(p.Data.Body)), Span(Text(p.Data.At.Format(time.DateOnly))))
}

func mePage() tela.Node {
	me := web.UseQuery(blogMe, none{})
	if errors.Is(me.Err, web.Unauthorized) {
		return router.Navigate{To: "/sign-in?next=/me"}
	}
	return P(Text("Hello, " + me.Data))
}

func signInPage() tela.Node {
	in := web.UseMutation(blogSignIn, web.Resets())
	nav := router.UseNavigate()
	return Div(H1(Text("Sign in")), Button(ID("ana"), OnClick(func() {
		in.Mutate("Ana", func(_ none, err error) { nav.Replace(router.UseLocation().Values().Get("next")) })
	}), Text("I am Ana")))
}

func slowPage() tela.Node {
	a, b := web.UseQuery(blogSlow, 1), web.UseQuery(blogSlow, 60_000)
	return P(Text(fmt.Sprintf("a=%q b=%v", a.Data, b.IsPending)))
}

func breaksPage() tela.Node {
	q := web.UseQuery(blogBreaks, none{})
	return P(web.Head{MaxAge: time.Hour}, Text(fmt.Sprintf("breaks: %v", q.Err)))
}

// chain asks for something with what the first function answered.
func chainPage() tela.Node {
	a := web.UseQuery(blogEcho, "one")
	b := web.UseQuery(blogEcho, a.Data+"!", web.Enabled(!a.IsPending))
	return P(Text(b.Data))
}

func counterPage() tela.Node {
	n, setN := tela.UseState(0)
	q := web.UseQuery(blogEcho, "counter")
	return Div(P(Text(q.Data)), Button(OnClick(func() { setN.Set(n + 1) }), Textf("count %d", n)))
}

func blog() tela.App {
	c := func(f func() tela.Node) tela.Node { return tela.C(f) }
	return tela.App{Title: "Tea & Co", RootClass: "bg-white p-4", Root: router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: c(layout), Children: []router.Route{
			{Index: true, Element: c(postList)},
			{Path: "posts/:slug", Element: c(postPage)},
			{Path: "me", Element: c(mePage)},
			{Path: "sign-in", Element: c(signInPage)},
			{Path: "slow", Element: c(slowPage)},
			{Path: "breaks", Element: c(breaksPage)},
			{Path: "chain", Element: c(chainPage)},
			{Path: "counter", Element: c(counterPage)},
			{Path: "outer", Element: c(func() tela.Node {
				return P(web.Head{MaxAge: time.Hour}, Text(web.UseQuery(blogOuter, none{}).Data))
			})},
			{Path: "panics", Element: c(func() tela.Node { panic("the secret of the page") })},
			{Path: "gone", Element: Div(web.Head{Status: 410, NoIndex: true}, Text("It was here"))},
			{Path: "moved", Element: Div(web.Head{Status: 301}, router.Navigate{To: "/posts/tea"})},
			{Path: "away", Element: router.Navigate{To: "//evil.example/x"}},
			{Path: "next", Element: c(func() tela.Node {
				return router.Navigate{To: router.UseLocation().Values().Get("to")}
			})},
			{Path: "async", Element: c(func() tela.Node {
				a := tela.UseAsync(func(context.Context) (string, error) { return "/etc/passwd of the server", nil })
				return P(Text("async " + a.Data))
			})},
			{Path: "files/*", Element: P(Text("a file"))},
			{Path: "*", Element: P(Text("Nothing here"))},
		}},
	)}}
}

// blogSite is what tela build -web writes for the blog.
func blogSite(t testing.TB) fstest.MapFS {
	t.Helper()
	return writtenSite(t, webdist.Site{Title: "Tea & Co", Served: true, WasmExec: []byte("// exec\nglobalThis.Go = class {};\n"),
		Routes: []string{"/", "/posts/:slug", "/me"},
		Icons:  []webdist.Icon{{Name: "icon-32.png", Type: "image/png", Size: 32, Data: []byte("png")}}})
}

func writtenSite(t testing.TB, s webdist.Site) fstest.MapFS {
	t.Helper()
	dir := t.TempDir()
	if _, err := s.Write(dir, []byte("\x00asm program"), ""); err != nil {
		t.Fatal(err)
	}
	return readDir(t, dir)
}

func get(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	return send(h, "GET "+path, "", append([]string{"Host", "localhost"}, headers...)...)
}

// brief leaves out the styles and the scripts of a page.
func brief(body string) string {
	return regexp.MustCompile(`(?s)<style.*?</style>|<script>.*?</script>`).ReplaceAllString(body, "")
}

func isProgram(body string) bool { return strings.Contains(body, "globalThis.Go") }

func TestPages(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(blog()))
	for _, c := range []struct {
		path    string
		status  int
		program bool
		has     []string
		hasNot  []string
	}{
		{"/", 200, false, []string{"<h1", "Green tea</a>", `href="/posts/tea"`, "<title>Tea &amp; Co</title>", `content="A blog about tea."`,
			`<meta property="og:image" content="http://localhost/preview.png">`, `href="icon-32.png"`, `<base href="/">`}, []string{"Loading", "tela-data"}},
		{"/posts/tea", 200, false, []string{"<title>Green tea</title>", `<link rel="canonical" href="http://localhost/posts/tea">`,
			`<meta property="og:title" content="Green tea">`, `<meta property="og:site_name" content="Tea &amp; Co">`, "2026-01-02"}, []string{"Loading"}},
		{"/posts/evil", 200, false, []string{"&lt;/script&gt;"}, []string{"<script>alert", "<img src=x"}},
		{"/posts/nothing", 404, false, []string{"Sorry: there is no post"}, nil},
		{"/nowhere/at/all", 404, false, []string{"Nothing here"}, nil},
		{"/files/a/b", 200, false, []string{"a file"}, nil},
		{"/gone", 410, false, []string{"It was here", `<meta name="robots" content="noindex">`}, nil},
		{"/chain", 200, false, []string{"echo echo one!"}, nil},
		{"/counter", 200, true, []string{"echo counter", "count 0", `id="tela-data"`, `<div id="tela"><div id="tela-ahead"`}, nil},
		{"/slow", 200, true, []string{"a=&#34;slow answer&#34; b=true"}, nil},
		{"/breaks", 200, false, []string{"breaks: internal error"}, []string{"hunter2"}},
		{"/async", 200, true, []string{"async <"}, []string{"passwd"}},
		{"/panics", 500, true, nil, []string{"secret"}},
	} {
		w := get(h, c.path)
		body := w.Body.String()
		if w.Code != c.status || isProgram(body) != c.program {
			t.Errorf("%s: %d, program %v, want %d, %v\n%s", c.path, w.Code, isProgram(body), c.status, c.program, brief(body))
		}
		for _, s := range c.has {
			if !strings.Contains(body, s) && !strings.Contains(body, strings.ReplaceAll(s, "&#34;", "&quot;")) && !strings.Contains(html.UnescapeString(body), html.UnescapeString(s)) {
				t.Errorf("%s has no %q:\n%s", c.path, s, brief(body))
			}
		}
		for _, s := range c.hasNot {
			if strings.Contains(body, s) {
				t.Errorf("%s has %q:\n%s", c.path, s, brief(body))
			}
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src") {
			t.Errorf("%s: the policy is %q", c.path, csp)
		}
	}
	if s := logs(); !strings.Contains(s, "the secret of the page") || !strings.Contains(s, "hunter2") {
		t.Errorf("the log does not say what failed: %s", s)
	}
}

// What the program starts with is the answers of the page, whatever is in
// them, and a script of nobody else's.
func TestPageData(t *testing.T) {
	app := blog()
	app.Root = tela.C(func() tela.Node {
		web.UseQuery(blogPosts, none{})
		web.UseQuery(blogPost, evil)
		web.UseQuery(blogBreaks, none{})
		return Button(OnClick(func() {}), Text("x"))
	})
	h := web.Handler(web.Site(blogSite(t)), web.Pages(app))
	body := get(h, "/").Body.String()
	m := regexp.MustCompile(`(?s)<script type="application/json" id="tela-data">(.*?)</script>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no data:\n%s", body)
	}
	if strings.Contains(m[1], "<") || strings.Contains(m[1], "\u2028") {
		t.Errorf("the data has what it must not: %s", m[1])
	}
	var list []struct {
		N string
		Q json.RawMessage
		R []article
		E *web.Error
	}
	if err := json.Unmarshal([]byte(m[1]), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].N != "blog.post" || list[0].E == nil || list[0].E.Code != web.NotFound || list[1].R[1].Title != evil {
		t.Errorf("the data is %+v", list)
	}
	if n := strings.Count(body, "</script>"); n != 4 { // ahead, wasm_exec, loader, data
		t.Errorf("%d scripts:\n%s", n, body)
	}
}

func blogSession(t *testing.T, h http.Handler, who string) (cookie string) {
	t.Helper()
	w := send(h, "POST /_tela/fn/blog.signin", `"`+who+`"`, "Host", "localhost", "Content-Type", "application/json", "Origin", "http://localhost")
	if w.Code != 200 {
		t.Fatalf("signing in: %d %s", w.Code, w.Body)
	}
	return strings.Split(w.Header().Get("Set-Cookie"), ";")[0]
}

func TestPagesOfUsers(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(blog()))
	w := get(h, "/me")
	if w.Code != 302 || w.Header().Get("Location") != "/sign-in?next=/me" || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
		t.Errorf("without a session: %d %v", w.Code, w.Header())
	}
	w = get(h, "/me", "Cookie", blogSession(t, h, "Ana"))
	if !strings.Contains(w.Body.String(), "Hello, Ana") || w.Header().Get("Cache-Control") != "private, no-cache" || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Cookie") {
		t.Errorf("with a session: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := get(h, "/me"); strings.Contains(w.Body.String(), "Ana") {
		t.Error("the page of Ana went to somebody else")
	}

	// Who the user is may come from around the handler.
	who := "Ana"
	outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, who)))
	})
	for _, who = range []string{"Ana", "Bo"} {
		if w := get(outer, "/outer"); !strings.Contains(w.Body.String(), "outer "+who) || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
			t.Errorf("for %s: %v %s", who, w.Header(), w.Body)
		}
	}
	if s := logs(); !strings.Contains(s, "is not kept: it depends on who asks") {
		t.Errorf("the log does not say why: %s", s)
	}
}

// TestPagesOfUsersCompressed: another site cannot learn what a visitor's page
// has from how well it is compressed with an address of its choice.
func TestPagesOfUsersCompressed(t *testing.T) {
	h := web.Handler(web.Pages(blog()), web.Site(blogSite(t)))
	cookie := blogSession(t, h, "Ana")
	for _, tt := range []struct {
		path, site string
		want       string
	}{
		{"/me", "same-origin", "gzip"},
		{"/me", "none", "gzip"}, // typed, or a bookmark
		{"/me", "cross-site", ""},
		{"/me", "same-site", ""},
		{"/me", "", ""},
		{"/", "cross-site", "gzip"}, // the same for everyone
	} {
		w := get(h, tt.path, "Cookie", cookie, "Accept-Encoding", "gzip", "Sec-Fetch-Site", tt.site)
		if got := w.Header().Get("Content-Encoding"); w.Code != 200 || got != tt.want {
			t.Errorf("%s from %q: %d %q, want %q", tt.path, tt.site, w.Code, got, tt.want)
		}
	}
}

func TestPagesRedirect(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(blog()), web.BasePath("/blog/"))
	for _, c := range []struct {
		path, to string
		status   int
	}{
		{"/blog/moved", "/blog/posts/tea", 301},
		{"/blog/away", "/blog/evil.example/x", 302},
		{"/blog", "/blog/", 301},
		{"/blog//evil.example/x", "/blog/evil.example/x", 301},
	} {
		if w := get(h, c.path); w.Code != c.status || w.Header().Get("Location") != c.to {
			t.Errorf("%s: %d to %q, want %d to %q", c.path, w.Code, w.Header().Get("Location"), c.status, c.to)
		}
	}
	if w := get(h, "/blog/"); !strings.Contains(w.Body.String(), `href="/blog/posts/tea"`) || !strings.Contains(w.Body.String(), `<base href="/blog/">`) {
		t.Errorf("under a base path: %s", w.Body)
	}
	root := web.Handler(web.Site(blogSite(t)))
	for _, path := range []string{"//evil.example/x", "///evil.example/x", "/%2fevil.example/x", "/%5cevil.example"} {
		if w := get(root, path); w.Code != 404 && (w.Code != 301 || strings.HasPrefix(w.Header().Get("Location"), "//") || strings.HasPrefix(w.Header().Get("Location"), `/\`)) {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
	}
}

// A page that goes on to where its address says stays in the app, for a browser
// too: it reads a backslash as a slash, and drops the dots of a path.
func TestPagesRedirectInTheApp(t *testing.T) {
	h := web.Handler(web.Pages(blog()))
	for to, want := range map[string]string{
		"/posts/tea?a=b#c":              "/posts/tea?a=b#c",
		"//evil.example":                "/evil.example",
		`/\evil.example`:                "/evil.example",
		`/./\evil.example`:              "/./%5Cevil.example",
		`/x/../\evil.example/p?q=1`:     "/x/../%5Cevil.example/p?q=1",
		"/.\t/\\evil.example":           "/./%5Cevil.example",
		`./\evil.example`:               "/next/%5Cevil.example",
		"/.//evil.example":              "/.//evil.example", // a path of two segments, one empty
		"https://evil.example":          "/next/https://evil.example",
		"/a\r\nSet-Cookie: x=1":         "/aSet-Cookie:%20x=1",
		"/posts/té verde?q=<\"é\">\\#ü": "/posts/t%C3%A9%20verde?q=%3C%22%C3%A9%22%3E%5C#%C3%BC",
	} {
		if w := get(h, "/next?to="+url.QueryEscape(to)); w.Code != 302 || w.Header().Get("Location") != want {
			t.Errorf("%q: %d to %q, want %q", to, w.Code, w.Header().Get("Location"), want)
		}
	}
}

func TestPagesKept(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(blog()))
	before := postReads.Load()
	first := get(h, "/", "Cookie", "session=of-somebody")
	if c := first.Header().Get("Cache-Control"); c != "public, max-age=0, s-maxage=60, stale-while-revalidate=60" {
		t.Errorf("Cache-Control: %s", c)
	}
	for range 5 {
		if w := get(h, "/"); w.Body.String() != first.Body.String() {
			t.Error("a kept page is another one")
		}
	}
	if n := postReads.Load() - before; n != 1 {
		t.Errorf("the posts were read %d times", n)
	}
	if w := get(h, "/", "If-None-Match", first.Header().Get("ETag")); w.Code != 304 || w.Body.Len() > 0 {
		t.Errorf("unchanged: %d", w.Code)
	}
	if get(h, "/?x=1"); postReads.Load()-before != 2 {
		t.Error("another query is the same page")
	}
	if w := get(h, "/breaks"); strings.Contains(w.Header().Get("Cache-Control"), "public") {
		t.Error("a page with a failure is kept")
	}
}

// A page whose request ends stops its functions, and many at once are each
// for who asked.
func TestPagesAtOnce(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(blog()))
	ends := slowEnd.Load()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	begin := time.Now()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/slow", nil).WithContext(ctx))
	if d := time.Since(begin); d > 2*time.Second || w.Body.Len() > 0 {
		t.Errorf("a page nobody waits for took %v and has %d bytes", d, w.Body.Len())
	}
	for range 200 {
		if slowEnd.Load() >= ends+2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := slowEnd.Load() - ends; n != 2 {
		t.Errorf("%d of its 2 functions ended", n)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		who := fmt.Sprintf("user%d", i)
		c := blogSession(t, h, who)
		wg.Go(func() {
			for range 10 {
				if body := get(h, "/me", "Cookie", c).Body.String(); !strings.Contains(body, "Hello, "+who+"<") {
					t.Errorf("%s got %s", who, body)
				}
				get(h, "/")
				get(h, "/posts/evil")
				get(h, "/counter")
			}
		})
	}
	wg.Wait()
}

func TestPagesWithoutSite(t *testing.T) {
	h := web.Handler(web.Pages(blog()))
	if w := get(h, "/posts/tea"); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "<!DOCTYPE html>") || !strings.Contains(w.Body.String(), "Green tea") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := get(h, "/counter"); isProgram(w.Body.String()) || strings.Contains(w.Body.String(), "tela-data") {
		t.Errorf("%s", w.Body)
	}
	if s := logs(); !strings.Contains(s, "needs the app's program") {
		t.Errorf("the log does not say that the program is missing: %s", s)
	}
	if w := get(h, "/panics"); w.Code != 500 || !strings.Contains(w.Body.String(), "Something went wrong") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func readDir(t testing.TB, dir string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	root := os.DirFS(dir)
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(root, name)
		out[name] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The cost of making a page, with the functions it asks, one at a time and on
// every processor.
func BenchmarkPages(b *testing.B) {
	app := blog()
	off := false
	app.Dev = &off
	h := web.Handler(web.Site(blogSite(b)), web.Pages(app))
	for _, path := range []string{"/posts/tea", "/counter", "/"} { // "/" is kept
		b.Run(path, func(b *testing.B) {
			for b.Loop() {
				get(h, path)
			}
		})
		b.Run(path+" at once", func(b *testing.B) {
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					get(h, path)
				}
			})
		})
	}
}

// A table with a "*" route beside the one that takes the address does not make
// it a page that is not there; one inside its screen does.
func TestPagesOfTablesBeside(t *testing.T) {
	side := router.Routes(
		router.Route{Path: "settings", Element: P(Text("settings menu"))},
		router.Route{Path: "*", Element: P(Text("main menu"))},
	)
	app := tela.App{Root: router.Router{Children: Div(
		side,
		router.Routes(
			router.Route{Path: "files/*", Element: router.Routes(
				router.Route{Path: "readme", Element: P(Text("read me"))},
				router.Route{Path: "*", Element: P(Text("no such file"))},
			)},
			router.Route{Path: "docs/*", Element: P(Text("a document"))},
			router.Route{Path: "*", Element: P(Text("Nothing here"))},
		),
	)}}
	h := web.Handler(web.Pages(app))
	for path, status := range map[string]int{"/docs/a/b": 200, "/files/readme": 200, "/files/nothing": 404, "/nowhere": 404} {
		if w := get(h, path); w.Code != status {
			t.Errorf("%s: %d, want %d\n%s", path, w.Code, status, brief(w.Body.String()))
		}
	}
}
