package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/webdist"
)

// siteApp is a site of a few pages: PROP is on its home page.
const siteApp = `package main

import (
	"context"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/inter"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
)

var App = tela.App{Title: "Loom", Description: "A site", RootClass: "bg-white text-slate-900 dark:bg-slate-950 dark:text-white",
	Fonts: []tela.Font{inter.Sans}, Root: tela.C(site)}

func main() { tela.Main(App) }

func site() tela.Node {
	return router.Router{Children: router.Routes(router.Route{Path: "/", Element: tela.C(layout), Children: []router.Route{
		{Index: true, Element: tela.C(home)},
		{Path: "about", Element: tela.C(about)},
		{Path: "docs/start", Element: P(Text("Start here."))},
		{Path: "item/:id", Element: P(Text("Item"))},
		{Path: "*", Element: P(Text("Lost"))},
	}})}
}

func layout() tela.Node {
	return Div(Class("mx-auto max-w-2xl p-6"),
		Div(Role("navigation"), Class("flex gap-4 border-b pb-4"),
			router.Link{To: "/", Children: Text("Home")}, router.Link{To: "/about", Children: Text("About")}),
		router.Outlet())
}

func home() tela.Node {
	n, set := tela.UseState(0)
	_, _ = n, set
	return Fragment(
		H1(Class("mt-6 text-4xl font-bold tracking-tight"), Text("Pages that weigh what they say")),
		P(Class("mt-4 text-lg text-slate-600 dark:text-slate-300"), Text("A page of text does not need a program: it is HTML and CSS.")),
		Div(Class("mt-6 grid gap-4 sm:grid-cols-2"), Div(Class("rounded-xl border p-4 shadow-sm"), Text("One")), Div(Class("rounded-xl border p-4 shadow-sm"), Text("Two"))),
		PROP
	)
}

func about() tela.Node {
	v := tela.UseAsync(func(context.Context) (string, error) { return "loaded", nil })
	_ = v
	return Fragment(H1(Text("About")), P(Text("Loom is a site of a few pages, for a test.")), LOAD
		A(Href("#more"), Text("More")), Div(Class("h-[2000px]")), H2(ID("more"), Text("The rest")))
}
`

func siteSource(prop, load string) string {
	s := strings.NewReplacer("PROP", prop, "LOAD", load).Replace(siteApp)
	if load == "" {
		s = strings.Replace(s, "\tv := tela.UseAsync(func(context.Context) (string, error) { return \"loaded\", nil })\n\t_ = v\n", "", 1)
		s = strings.Replace(s, "\t\"context\"\n\n", "", 1)
	}
	return s
}

func TestParseStatic(t *testing.T) {
	for args, want := range map[string]siteKind{
		"-web": siteAuto, "-web -static": siteStatic, "-web -static=true": siteStatic, "-web -static=false": siteProgram,
	} {
		o, err := parseBuildArgs(strings.Fields(args))
		if err != nil || o.Static.kind() != want {
			t.Errorf("%s: %v, %v, want %v", args, o.Static.kind(), err, want)
		}
	}
	if _, err := parseBuildArgs([]string{"-web", "-static=perhaps"}); err == nil {
		t.Error("-static=perhaps is taken")
	}
	// Whether the target is the web may depend on GOOS, so the build says it.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not in PATH")
	}
	if _, err := buildProgram("go", buildOptions{Pkg: ".", Static: optBool{set: true, on: true}, Env: []string{"GOOS=linux"}}, io.Discard); err == nil || !strings.Contains(err.Error(), "-web") {
		t.Errorf("-static without -web: %v", err)
	}
}

func TestPagesReport(t *testing.T) {
	var s sitePages
	for _, path := range []string{"/", "/a", "/b"} {
		p := struct {
			webdist.Screen
			Needs, Warnings []string
		}{Screen: webdist.Screen{Path: path}, Warnings: []string{"a video"}}
		if path != "/" {
			p.Needs = []string{"a handler of click", "UseEffect in " + path}
		}
		s.Pages = append(s.Pages, p)
	}
	for _, c := range []struct {
		static bool
		kind   siteKind
		want   string
	}{
		{true, siteStatic, "the site has no program (-static), which these need to work:\n\ta handler of click on /a and 1 more\n\tUseEffect in /a on /a\n\tUseEffect in /b on /b\n" +
			"the pages show these otherwise than a window:\n\ta video on / and 2 more\n"},
		{false, siteAuto, "the app needs its program (-static makes a site without it):\n\ta handler of click on /a and 1 more\n\tUseEffect in /a on /a\n\tUseEffect in /b on /b\n"},
		{false, siteProgram, ""},
	} {
		if got := pagesReport(&s, c.static, c.kind, false); got != c.want {
			t.Errorf("%v: got\n%s\nwant\n%s", c.kind, got, c.want)
		}
	}
	for i := range 12 {
		s.Pages[0].Needs = append(s.Pages[0].Needs, "need "+string(rune('a'+i)))
	}
	if got := pagesReport(&s, false, siteAuto, false); !strings.Contains(got, "\tand 12 more (-v lists them)\n") {
		t.Errorf("a long list:\n%s", got)
	}
	if got := pagesReport(&s, false, siteAuto, true); !strings.Contains(got, "need l") || !strings.Contains(got, "until the program starts") {
		t.Errorf("-v:\n%s", got)
	}
}

// The report of an app with a server says which pages the server sends with
// the program.
func TestServerReport(t *testing.T) {
	var s sitePages
	for _, c := range []struct {
		path  string
		needs []string
	}{
		{"/", []string{"a handler of click", "UseEffect in start", "a canvas", "a video"}},
		{"/about", nil},
		{"/list", []string{queryLoad + "that has not finished (in list)"}},
	} {
		p := struct {
			webdist.Screen
			Needs, Warnings []string
		}{Screen: webdist.Screen{Path: c.path}, Needs: c.needs}
		s.Pages = append(s.Pages, p)
	}
	s.Routes = []string{"/", "/about", "/list", "/b/:id", "*"}
	want := "these pages need the program, which the server sends with them:\n" +
		"\t/: a handler of click; UseEffect in start; a canvas; and 1 more (-v lists them)\n" +
		"sent without it: /about, /list\n" +
		"(the server answers web.UseQuery when it makes a page; one that takes over 3 s also needs the program)\n" +
		"not rendered here, since the server makes them for each address: /b/:id\n"
	if got := serverReport(&s, false); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	s.Pages[0].Needs, s.Pages[2].Needs, s.Routes = nil, nil, nil
	if got := serverReport(&s, false); got != "none of the pages rendered here needs the program: the server sends them without it\n" {
		t.Errorf("nothing needed:\n%s", got)
	}
}

func TestGenerateSiteSource(t *testing.T) {
	src := generateSiteSource("main")
	if _, err := parser.ParseFile(token.NewFileSet(), "x_test.go", src, 0); err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
}

func buildPages(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, log bytes.Buffer
	code = run(append([]string{"build", "-web"}, args...), &out, &log)
	return out.String(), log.String(), code
}

// TestBuildPages builds an app that needs no program, one that does, and
// each the other way; with TELA_CHROMIUM=1 it also opens them.
func TestBuildPages(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	dir := bundleModule(t, map[string]string{
		"site/main.go": siteSource("", ""),
		"app/main.go":  siteSource(`Button(Class("mt-6 rounded-md bg-blue-600 px-4 py-2 text-white"), OnClick(func() { set.Set(n + 1) }), Textf("Count %d", n)),`, "Text(v.Data),"),
	})
	t.Chdir(dir)

	_, log, code := buildPages(t, "-o", "out", "./site")
	if code != 0 || !strings.Contains(log, "nothing in the app needs its program") {
		t.Fatalf("code %d\n%s", code, log)
	}
	for _, name := range []string{"index.html", "about/index.html", "docs/start/index.html", "404.html"} {
		b, err := os.ReadFile(filepath.Join("out", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		scripts := 0
		if name == "404.html" {
			scripts = 1 // the one that finds the folder of the site (lost.js)
		}
		if bytes.Count(b, []byte("<script")) != scripts || bytes.Contains(b, []byte("wasm")) || len(b) > 8<<10 {
			t.Errorf("%s: %d bytes, with a program:\n%s", name, len(b), b)
		}
	}
	if m, _ := filepath.Glob("out/*.wasm*"); len(m) > 0 {
		t.Errorf("a site without a program has %v", m)
	}

	_, log, code = buildPages(t, "-static", "-o", "forced", "./app")
	if code != 0 || !strings.Contains(log, "which these need to work") || !strings.Contains(log, `a handler of click (<button> "Count 0" in app.home)`) {
		t.Fatalf("-static: code %d\n%s", code, log)
	}
	if b, _ := os.ReadFile("forced/about/index.html"); !bytes.Contains(b, []byte("loaded")) {
		t.Errorf("-static does not wait for what a page loads:\n%s", b)
	}

	_, log, code = buildPages(t, "-o", "out", "./app")
	if code != 0 || !strings.Contains(log, "the app needs its program (-static makes a site without it):\n\ta handler of click") {
		t.Fatalf("code %d\n%s", code, log)
	}
	page, err := os.ReadFile("out/index.html")
	if err != nil || !bytes.Contains(page, []byte(`<div id="tela-ahead" class="tela-root`)) || !bytes.Contains(page, []byte(".wasm")) || !bytes.Contains(page, []byte("Count 0</button>")) {
		t.Errorf("the page of the program: %v\n%s", err, page)
	}
	if b, _ := os.ReadFile("out/about/index.html"); bytes.Contains(b, []byte("loaded")) {
		t.Error("a page has what the machine that built it loaded")
	}
	if b, _ := os.ReadFile("out/404.html"); bytes.Contains(b, []byte(`id="tela-ahead"`)) || !bytes.Contains(b, []byte(".wasm")) {
		t.Errorf("the page of any address:\n%s", b)
	}

	if os.Getenv("TELA_CHROMIUM") != "1" {
		return
	}
	t.Run("static", func(t *testing.T) { openStatic(t, filepath.Join(dir, "forced")) })
	t.Run("program", func(t *testing.T) { openProgram(t, filepath.Join(dir, "out")) })
	t.Run("fonts", func(t *testing.T) { countFonts(t, filepath.Join(dir, "out")) })
}

// countFonts: the page and its program draw with one file, sent once, on a
// host that compresses and on one that does not.
func countFonts(t *testing.T, dir string) {
	want := webdist.Fonts()[0].LatinName
	for name, h := range map[string]http.Handler{"tela serve": webdist.Files(dir), "plain": http.FileServer(http.Dir(dir))} {
		var mu sync.Mutex
		var sent []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := &counted{ResponseWriter: w}
			h.ServeHTTP(c, r)
			if strings.Contains(r.URL.Path, ".ttf") && c.n > 0 { // 0 is "not modified"
				mu.Lock()
				sent = append(sent, r.URL.Path)
				mu.Unlock()
			}
		}))
		p := chromium.Launch(t, chromium.Options{})
		p.Open(srv.URL + "/")
		p.Wait(`performance.getEntriesByName("tela-frame").length`, 60*time.Second)
		var links int
		p.Eval(`document.querySelectorAll("link[rel=preload][as=font]").length`, &links)
		mu.Lock()
		if !slices.Equal(sent, []string{"/" + want}) || links != 1 {
			t.Errorf("%s: sent the fonts %q with %d preloads, want %s once", name, sent, links, want)
		}
		mu.Unlock()
		srv.Close()
	}
}

type counted struct {
	http.ResponseWriter
	n int
}

func (c *counted) Write(b []byte) (int, error) { c.n += len(b); return c.ResponseWriter.Write(b) }

func openStatic(t *testing.T, dir string) {
	srv := httptest.NewServer(webdist.Files(dir))
	defer srv.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Open(srv.URL + "/about/")
	eval := func(expr, want string) {
		t.Helper()
		var got string
		if p.Eval("String("+expr+")", &got); got != want {
			t.Errorf("%s is %q, want %q", expr, got, want)
		}
	}
	p.Wait(`document.fonts.check("16px Inter")`, 10*time.Second)
	eval("document.title", "About · Loom")
	eval(`performance.getEntriesByType("resource").filter(r => r.name.endsWith(".ttf")).map(r => r.initiatorType)`, "link") // once, by its preload
	// A link to a part of the page does not leave it.
	p.Eval(`window.same = true; [...document.links].find(a => a.textContent == "More").click()`, nil)
	p.Wait("scrollY > 500", 5*time.Second)
	eval("window.same", "true")
	eval("location.pathname + location.hash", "/about/#more")
	p.Eval(`[...document.links].find(a => a.textContent == "Home").click()`, nil)
	p.Wait(`document.title == "Loom"`, 5*time.Second)
	eval("location.pathname", "/")
	p.Open(srv.URL + "/nope/deep")
	eval(`document.querySelector("nav a").href`, srv.URL+"/")
	eval(`document.body.textContent.includes("Lost")`, "true")

	// In a folder of a host whose root is another site, as GitHub Pages has
	// them, the page finds the folder: for its links and for its font.
	files := webdist.Files(dir)
	shared := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/my/site/") {
			http.StripPrefix("/my/site", files).ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/404.html" {
			w.WriteHeader(404)
		}
		io.WriteString(w, "<title>Another site</title>")
	}))
	defer shared.Close()
	for _, at := range []string{"/my/site/nope", "/my//site/nope/deep/er"} {
		p.Open(shared.URL + strings.Replace(at, "//", "/", 1))
		p.Wait(`document.querySelector("nav a")?.href.includes("/my/")`, 10*time.Second)
		eval(`document.querySelector("nav a").href`, shared.URL+"/my/site/")
		eval(`document.body.textContent.includes("Lost")`, "true")
		p.Wait(`document.fonts.check("16px Inter") && [...document.fonts].some(f => f.status == "loaded")`, 10*time.Second)
	}
	p.Open(shared.URL + "/my/site/nope/deep")
	p.Wait(`document.querySelector("nav a")?.href.includes("/my/")`, 10*time.Second)
	p.Eval(`[...document.links].find(a => a.textContent == "Home").click()`, nil)
	p.Wait(`document.title == "Loom"`, 5*time.Second)
	eval("location.pathname", "/my/site/")
	if errs := p.Errors(); len(errs) > 1 { // the 404 itself is one
		t.Errorf("errors %q", errs)
	}
}

// openProgram opens the page of a program with its script held, and lets it
// go: the screen rendered ahead and the first frame are the same picture.
func openProgram(t *testing.T, dir string) {
	srv := httptest.NewServer(webdist.Files(dir))
	defer srv.Close()
	p := chromium.Launch(t, chromium.Options{Width: 900, Height: 700})
	hold := `(() => { const get = fetch; let go; const held = new Promise(ok => go = ok); window.letGo = go; window.fetch = async (...a) => { await held; return get(...a) } })()`
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": hold}, nil)
	p.Open(srv.URL + "/")
	p.Wait(`document.fonts.check("16px Inter") && getComputedStyle(document.querySelector("h1")).fontSize == "36px"`, 10*time.Second)
	time.Sleep(500 * time.Millisecond) // the download's bar has faded in
	p.Eval(`document.getElementById("tela-bar").style.display = "none"`, nil)
	ahead := p.Screenshot()
	p.Eval("letGo()", nil)
	p.Wait(`performance.getEntriesByName("tela-frame").length && !document.getElementById("tela-ahead")`, 60*time.Second)
	time.Sleep(300 * time.Millisecond)
	first := p.Screenshot()
	if d := os.Getenv("TELA_CHROMIUM_DUMP"); d != "" {
		os.WriteFile(filepath.Join(d, "ahead.png"), ahead, 0o644)
		os.WriteFile(filepath.Join(d, "first.png"), first, 0o644)
	}
	if m := meanDifference(t, ahead, first); m > 1.5 {
		t.Errorf("the first frame differs from the page by %.2f levels of 255 on average", m)
	} else {
		t.Logf("the first frame differs from the page by %.2f levels", m)
	}
	p.Wait(`!document.getElementById("tela-css")`, 5*time.Second)

	// A server that answers any address with the first page.
	p.Open(srv.URL + "/index.html?x")
	var shown string
	p.Eval(`getComputedStyle(document.getElementById("tela-ahead")).display`, &shown)
	if shown == "none" {
		t.Error("the screen of index.html is not shown at its address")
	}
	index, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	p.Open(chromium.Serve(t, nil, index) + "/item/3")
	p.Eval(`getComputedStyle(document.getElementById("tela-ahead")).display`, &shown)
	if shown != "none" {
		t.Error("the screen of the first page is shown at another address")
	}
}

func meanDifference(t *testing.T, a, b []byte) float64 {
	t.Helper()
	x, err := png.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	y, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if x.Bounds() != y.Bounds() {
		t.Fatalf("pictures of %v and %v", x.Bounds(), y.Bounds())
	}
	sum, n := 0.0, 0
	for i := x.Bounds().Min.Y; i < x.Bounds().Max.Y; i++ {
		for j := x.Bounds().Min.X; j < x.Bounds().Max.X; j++ {
			r, g, b, _ := x.At(j, i).RGBA()
			r2, g2, b2, _ := y.At(j, i).RGBA()
			for _, d := range [][2]uint32{{r, r2}, {g, g2}, {b, b2}} {
				sum += math.Abs(float64(d[0])-float64(d[1])) / 257
				n++
			}
		}
	}
	return sum / float64(n)
}
