package main

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/web"
)

// servedApp is an app with a server, in one package main. Both sides say in
// the terminal what they do.
var servedApp = map[string]string{
	"app.go": `package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/inter"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

var (
	Posts  = web.Query[web.None, []string]("posts")
	Add    = web.Mutation[string, web.None]("add")
	Count  = web.Query[web.None, int]("count", web.MaxAge(time.Hour))
	Me     = web.Query[web.None, string]("me")
	SignIn = web.Mutation[string, web.None]("signin")
	Crash  = web.Mutation[web.None, web.None]("crash")
	Live   = web.Socket[web.None, int, string]("live")
)

var App = tela.App{Title: "Served", Fonts: []tela.Font{inter.Sans}, RootClass: "bg-white p-4", Root: router.Router{Children: router.Routes(
	router.Route{Path: "/", Element: tela.C(home)},
	router.Route{Path: "/plain", Element: tela.C(plain)},
	router.Route{Path: "/count", Element: tela.C(count)},
	router.Route{Path: "/add", Element: tela.C(addOne)},
	router.Route{Path: "/me", Element: tela.C(me)},
	router.Route{Path: "/signin", Element: tela.C(signIn)},
	router.Route{Path: "*", Element: P(Text("Nothing here"))},
)}}

func main() { web.Main(App) }

func home() tela.Node {
	posts := web.UseQuery(Posts, web.None{})
	add := web.UseMutation(Add, web.Invalidates(Posts))
	crash := web.UseMutation(Crash)
	text, setText := tela.UseState("")
	n, setN := tela.UseState(0)
	if web.InBrowser {
		fmt.Printf("ui v1: posts=%v pending=%v text=%q n=%d\n", posts.Data, posts.IsPending, text, n)
	}
	tela.UseGo(func(ctx context.Context) {
		_ = Live(ctx, web.None{}, func(ctx context.Context, c *web.Conn[int, string]) error {
			if err := c.Send(20); err != nil {
				return err
			}
			for {
				s, err := c.Receive()
				if err != nil {
					return err
				}
				fmt.Println("ui live:", s)
			}
		}, web.Reconnect(func(err error) { fmt.Println("ui live lost:", err) }))
	}, tela.Once)
	return Div(Class("flex flex-col gap-2 items-start"), web.Head{Title: "Home of posts"},
		H1(Text("Posts")), Map(posts.Data, func(p string) tela.Node { return P(Key(p), Text(p)) }),
		Input(AriaLabel("New post"), Class("border"), Bind(text, setText)),
		Button(OnClick(func() { setN.Set(n + 1) }), Textf("Count %d", n)),
		Button(OnClick(func() { add.Mutate(text) }), Text("Add")),
		Button(OnClick(func() { crash.Mutate(web.None{}) }), Text("Crash")),
		router.Link{To: "/plain", Text: "Plain"},
		router.Link{To: "/me", Text: "Me"},
	)
}

func plain() tela.Node {
	return Div(H1(Text("Plain")), Map(web.UseQuery(Posts, web.None{}).Data, func(p string) tela.Node { return P(Key(p), Text(p)) }),
		router.Link{To: "/", Text: "Home"})
}

func count() tela.Node {
	n := web.UseQuery(Count, web.None{})
	if web.InBrowser && !n.IsFetching {
		fmt.Printf("ui posts: %d\n", n.Data)
	}
	return Div(Textf("%d posts", n.Data), router.Link{To: "/add", Text: "New"})
}

func addOne() tela.Node {
	add := web.UseMutation(Add, web.Invalidates(Count))
	return Div(Button(OnClick(func() { add.Mutate("Tea", func(web.None, error) { fmt.Println("ui added") }) }), Text("Add one")),
		router.Link{To: "/count", Text: "Count"})
}

func me() tela.Node {
	me := web.UseQuery(Me, web.None{})
	if web.InBrowser {
		fmt.Printf("ui me: %q err=%v pending=%v\n", me.Data, me.Err, me.IsPending)
	}
	if errors.Is(me.Err, web.Unauthorized) {
		return router.Navigate{To: "/signin"}
	}
	return Div(P(Text("Hello, "+me.Data)), Button(OnClick(func() {}), Text("Nothing")))
}

func signIn() tela.Node {
	in := web.UseMutation(SignIn, web.Resets())
	nav := router.UseNavigate()
	return Button(OnClick(func() {
		in.Mutate("Ana", func(web.None, error) { nav.Replace("/me") })
	}), Text("Sign in"))
}
`,
	"server.go": `//go:build !js

package main

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/kuronosu/tela/web"
)

var (
	mu       sync.Mutex
	posts    = []string{"First post"}
	sessions = web.Sessions[string]{}
)

func init() {
	Posts.Handle(func(context.Context, web.None) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Println("server v1: posts asked")
		return slices.Clone(posts), nil
	})
	Add.Handle(func(_ context.Context, s string) (web.None, error) {
		mu.Lock()
		defer mu.Unlock()
		posts = append(posts, s)
		return web.None{}, nil
	})
	Count.Handle(func(context.Context, web.None) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return len(posts), nil
	})
	Me.Handle(func(ctx context.Context, _ web.None) (string, error) {
		who, ok := sessions.Get(ctx)
		if !ok {
			return "", web.Unauthorized
		}
		return who, nil
	})
	SignIn.Handle(func(ctx context.Context, who string) (web.None, error) { return web.None{}, sessions.Set(ctx, who) })
	Live.Handle(func(ctx context.Context, _ web.None, c *web.Conn[string, int]) error {
		n, err := c.Receive()
		if err != nil {
			return err
		}
		if err := c.Send(fmt.Sprint("v1 twice ", 2*n)); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
	Crash.Handle(func(context.Context, web.None) (web.None, error) {
		go panic("the server is broken")
		select {}
	})
}
`,
}

// TestServerPlatform reads -server.
func TestServerPlatform(t *testing.T) {
	for in, want := range map[string]string{"": "linux/amd64", "none": "/", "darwin/arm64": "darwin/arm64", "linux": "", "js/wasm": "", "a/b/c": "", "/": ""} {
		goos, goarch, err := serverPlatform(in)
		if got := goos + "/" + goarch; err == nil && got != want || (err != nil) != (want == "") {
			t.Errorf("-server %q: %s, %v", in, got, err)
		}
	}
}

// serverName is what the tests build a server as: Windows runs only an .exe.
var serverName = map[bool]string{false: "app", true: "app.exe"}[runtime.GOOS == "windows"]

// TestBuildServer builds the server of an app with its site in it, runs it, and
// asks for pages as a browser without scripts does.
func TestBuildServer(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	defer func(f func() (string, error)) { userCacheDir = f }(userCacheDir)
	userCacheDir = func() (string, error) { return cache, nil }
	dir := bundleModule(t, map[string]string{"served/app.go": servedApp["app.go"], "served/server.go": servedApp["server.go"]})
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"build", "-web", "-codecs", "-server", runtime.GOOS + "/" + runtime.GOARCH, "-o", serverName, "./served"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), serverName+" -addr :8080") {
		t.Errorf("it does not say how to run it:\n%s", stderr.String())
	}
	if entries, _ := os.ReadDir("served"); len(entries) != 2 {
		t.Errorf("the package's folder has %v", entries)
	}

	if b, err := os.ReadFile(serverName); err != nil || bytes.Contains(b, simdBuild) || !bytes.Contains(b, cpuBuild) {
		t.Errorf("the server is built with the page's experiments, or not with the tag telacpu alone (%v)", err)
	}
	// So it is static, and runs in a container FROM scratch.
	if runtime.GOOS == "linux" {
		f, err := elf.Open(serverName)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(f.Progs, func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP }) {
			t.Error("the server asks for a dynamic linker")
		}
		f.Close()
	}

	s, err := startServer(filepath.Join(dir, serverName), dir, io.Discard) // which has no site of its own
	if err == nil {
		s.stop()
	}
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenWeb("")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	var out syncBuffer
	cmd := exec.Command(filepath.Join(dir, serverName), "-addr", addr)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	get := func(path string, header ...string) (*http.Response, string) {
		t.Helper()
		var err error
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			r, _ := http.NewRequest("GET", "http://"+addr+path, nil)
			r.Header.Set("Accept", "text/html")
			for i := 0; i < len(header); i += 2 {
				r.Header.Set(header[i], header[i+1])
			}
			var res *http.Response
			if res, err = http.DefaultTransport.RoundTrip(r); err == nil {
				b, _ := io.ReadAll(res.Body)
				res.Body.Close()
				return res, string(b)
			}
		}
		t.Fatalf("%v\n%s", err, out.String())
		return nil, ""
	}
	res, home := get("/")
	if res.StatusCode != 200 || !strings.Contains(home, "First post") || !strings.Contains(home, "<title>Home of posts</title>") || !strings.Contains(home, `id="tela-data"`) {
		t.Errorf("/: %d %s", res.StatusCode, home)
	}
	program := regexp.MustCompile(`app\.[0-9a-f]{12}\.wasm`).FindString(home)
	for _, enc := range []string{"gzip", "identity"} { // it has the compressed copy alone
		res, body := get("/"+program, "Accept-Encoding", enc)
		if enc == "identity" && strings.Contains(body, string(simdBuild)) != (simdEnv(runtime.Version(), "") != nil) {
			t.Errorf("vector instructions in the page's program: %v", strings.Contains(body, string(simdBuild)))
		}
		if enc == "identity" && !strings.Contains(body, string(codecsBuild)) {
			t.Error("-codecs does not reach the page's program")
		}
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/wasm" || enc == "identity" && !strings.HasPrefix(body, "\x00asm") || enc == "gzip" && !strings.HasPrefix(body, "\x1f\x8b") {
			t.Errorf("%s as %s: %d %v", program, enc, res.StatusCode, res.Header)
		}
	}
	if _, plain := get("/plain"); !strings.Contains(plain, "First post") || strings.Contains(plain, "wasm") {
		t.Errorf("/plain: %s", plain)
	}
	if res, body := get("/nowhere"); res.StatusCode != 404 || !strings.Contains(body, "Nothing here") {
		t.Errorf("/nowhere: %d %s", res.StatusCode, body)
	}
	if res, _ := get("/me"); res.StatusCode != 302 || res.Header.Get("Location") != "/signin" {
		t.Errorf("/me: %d %v", res.StatusCode, res.Header)
	}

	// The program starts with the page's answers, under the security policy.
	if os.Getenv("TELA_CHROMIUM") != "1" {
		return
	}
	p := chromium.Launch(t, chromium.Options{Width: 700, Height: 500})
	before := strings.Count(out.String(), "posts asked")
	p.Open("http://" + addr + "/")
	p.Wait(`performance.getEntriesByName("tela-frame").length && !document.getElementById("tela-ahead")`, 30*time.Second)
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(out.String(), "posts asked") - before; n != 1 {
		t.Errorf("the posts were asked %d times for one page", n)
	}
	if con := p.Console(); !slices.Contains(con, "ui live: v1 twice 40") {
		t.Errorf("the socket does not talk: %q, errors %q", con, p.Errors())
	}

	// A change reaches a screen that is not shown when it happens, though the
	// browser may keep that one's answer for an hour (web.MaxAge) and the
	// program that made the change never had it.
	const framed = `performance.getEntriesByName("tela-frame").length && !document.getElementById("tela-ahead")`
	press := func(name string) {
		t.Helper()
		found := `[...document.querySelectorAll("#tela button, #tela a, #tela [role]")].find(e => (e.ariaLabel || e.textContent) == "` + name + `")`
		p.Wait(found, 10*time.Second)
		p.Eval(found+".click()", nil)
	}
	said := func(want string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			con := p.Console()
			if len(con) > 0 && con[len(con)-1] == want {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("the page says %q, want %q last", con, want)
			}
		}
	}
	p.Open("http://" + addr + "/add")
	p.Wait(framed, 30*time.Second)
	press("Count")
	said("ui posts: 1")
	press("New")
	p.Wait(`location.pathname == "/add"`, 5*time.Second)
	p.Open("http://" + addr + "/add")
	p.Wait(framed, 30*time.Second)
	press("Add one")
	said("ui added")
	press("Count")
	said("ui posts: 2")
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("errors %q", errs)
	}
}

// TestDevServer is what a page's requests go through: they wait for a server
// that starts again, and say so when there is none.
func TestDevServer(t *testing.T) {
	ended := make(chan string, 1)
	d := newDevServer(io.Discard, func(s string) { ended <- s })
	front := httptest.NewServer(d.proxy)
	defer front.Close()
	ask := func() (int, string) {
		res, err := http.Get(front.URL + "/x")
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := ask(); code != 503 || !strings.Contains(body, "not running") || d.running() {
		t.Errorf("without a server: %d %s", code, body)
	}
	if err := d.restart(filepath.Join(t.TempDir(), "none"), ""); err == nil {
		t.Error("a program that is not there started")
	}

	back := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.Host) }))
	defer back.Close()
	addr := strings.TrimPrefix(back.URL, "http://")
	run := &serverRun{transport: &http.Transport{DialContext: dialTo(addr)}, exited: make(chan struct{})}
	ready := make(chan struct{})
	d.mu.Lock()
	d.ready = ready
	d.mu.Unlock()
	if !d.running() {
		t.Error("a server that starts again is none")
	}
	type answer struct {
		code int
		body string
	}
	got := make(chan answer, 3)
	for range 3 {
		go func() { c, b := ask(); got <- answer{c, b} }()
	}
	select {
	case a := <-got:
		t.Fatalf("a request did not wait: %+v", a)
	case <-time.After(100 * time.Millisecond):
	}
	d.mu.Lock()
	d.run = run
	close(ready)
	d.mu.Unlock()
	for range 3 {
		if a := <-got; a.code != 200 || a.body != strings.TrimPrefix(front.URL, "http://") {
			t.Errorf("after the start: %+v", a)
		}
	}
}

var devEcho = web.Socket[web.None, int, int]("devtest.echo")

func init() {
	devEcho.Handle(func(_ context.Context, _ web.None, c *web.Conn[int, int]) error {
		for {
			n, err := c.Receive()
			if err != nil {
				return err
			}
			if n < 0 {
				return web.Errorf(web.Unavailable, "it ends")
			}
			if err := c.Send(n + 1); err != nil {
				return err
			}
		}
	})
}

// TestDevServerSockets: the proxy passes a web.Socket on, and one that opens
// while the server starts again waits for it.
func TestDevServerSockets(t *testing.T) {
	d := newDevServer(io.Discard, func(string) {})
	front := httptest.NewServer(d.proxy)
	defer front.Close()
	back := httptest.NewServer(web.Handler())
	defer back.Close()
	run := &serverRun{transport: &http.Transport{DialContext: dialTo(strings.TrimPrefix(back.URL, "http://"))}, exited: make(chan struct{})}
	set := func(r *serverRun, ready chan struct{}) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.run, d.ready = r, ready
	}
	ready := make(chan struct{})
	close(ready)
	set(run, ready)
	if err := web.SetServer(front.URL); err != nil {
		t.Fatal(err)
	}
	defer web.SetServer("")

	runs, starts := 0, make(chan struct{})
	err := devEcho(t.Context(), web.None{}, func(_ context.Context, c *web.Conn[int, int]) error {
		runs++
		if err := c.Send(runs); err != nil {
			return err
		}
		if n, err := c.Receive(); err != nil || n != runs+1 {
			t.Errorf("%d came back, %v", n, err)
			return err
		}
		if runs == 2 {
			return nil
		}
		set(nil, starts) // the server starts again, and this one ends
		if err := c.Send(-1); err != nil {
			return err
		}
		_, err := c.Receive()
		return err
	}, web.Reconnect(func(error) {
		time.AfterFunc(1500*time.Millisecond, func() { set(run, starts); close(starts) }) // later than the first attempt
	}))
	if err != nil || runs != 2 {
		t.Errorf("%v after %d connections", err, runs)
	}

	// There is no server.
	set(nil, ready)
	if err := devEcho(t.Context(), web.None{}, func(context.Context, *web.Conn[int, int]) error { return nil }); !errors.Is(err, web.Unavailable) {
		t.Errorf("without a server: %v", err)
	}
}

// What the app's client asks for before the first build waits for it, and gets
// an error it can try again when that build is a bad one: 404 is for a function
// that is not there.
func TestDevCallBeforeTheFirstBuild(t *testing.T) {
	d := newTestWebDev(t, io.Discard)
	d.server, d.serves = newDevServer(io.Discard, func(string) {}), true
	front := httptest.NewServer(d)
	defer front.Close()
	got := make(chan int, 1)
	ask := func() {
		res, err := http.Post(front.URL+"/_tela/fn/x", "application/json", strings.NewReader("{}"))
		if err != nil {
			got <- 0
			return
		}
		res.Body.Close()
		got <- res.StatusCode
	}
	go ask()
	select {
	case code := <-got:
		t.Fatalf("a call did not wait: %d", code)
	case <-time.After(100 * time.Millisecond):
	}
	if res, body := getPage(t, front.URL); res != 200 || body == "" {
		t.Errorf("the page waits for the build too: %d", res)
	}
	d.built(webBuild{buildResult: buildResult{gen: 1, err: errors.New("bad"), output: "bad code"}}, nil, time.Now(), true)
	if code := <-got; code != 503 {
		t.Errorf("after a bad build: %d", code)
	}
	if ask(); <-got != 503 {
		t.Error("a call after a bad build did not say so at once")
	}
}

func getPage(t *testing.T, url string) (int, string) {
	t.Helper()
	r, _ := http.NewRequest("GET", url, nil)
	r.Header.Set("Accept", "text/html")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// TestDevWebServerInChromium runs tela dev -web on an app with a server.
func TestDevWebServerInChromium(t *testing.T) {
	skipShort(t)
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not in PATH")
	}
	t.Chdir(bundleModule(t, map[string]string{"app.go": servedApp["app.go"], "server.go": servedApp["server.go"]}))
	var out syncBuffer
	keys := make(chan rune)
	done := make(chan error, 1)
	go func() {
		_, err := devWebMain(goBin, devOptions{Pkg: ".", Web: true, noTerminal: true, keys: keys}, io.Discard, &out)
		done <- err
	}()
	t.Cleanup(func() {
		select {
		case keys <- 'q':
			err = <-done
		case err = <-done:
		}
		if err != nil {
			t.Errorf("tela dev: %v", err)
		}
		if t.Failed() {
			t.Log(out.String())
		}
	})
	seen := 0
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(e2eWait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			s := out.String()
			if i := strings.Index(s[seen:], want); i >= 0 {
				seen += i + len(want)
				return
			}
		}
		t.Fatalf("no %q in:\n%s", want, out.String()[seen:])
	}
	// reloaded waits for a page that a build reloaded and that says want. The
	// two come in any order: a page sends its output at the end of a turn of
	// the event loop, and its report after the first frame, which may be of the
	// same turn or of a later one.
	reloaded := func(want string) {
		t.Helper()
		from := seen
		wait("reloaded in")
		end := seen
		seen = from
		wait(want)
		seen = max(seen, end)
	}
	save := func(file, old, new string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Replace(servedApp[file], old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asked := func() int { return strings.Count(out.String(), ": posts asked") }
	wait("; r reloads")
	url := strings.TrimSuffix(regexp.MustCompile(`http://\S+/`).FindString(out.String()), "/")

	p := chromium.Launch(t, chromium.Options{Width: 700, Height: 500})
	body := func() (s string) { p.Eval("document.body.innerText", &s); return s }
	is := func(expr, want string) {
		t.Helper()
		var got string
		if p.Eval("String("+expr+")", &got); got != want {
			t.Errorf("%s is %q, want %q", expr, got, want)
		}
	}
	const framed = `performance.getEntriesByName("tela-frame").length && !document.getElementById("tela-ahead")`

	// The first page waits for the build.
	p.Open(url + "/")
	p.Wait(framed, e2eWait)

	// Without scripts, the page has the content.
	p.Call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true}, nil)
	p.Open(url + "/")
	if s := body(); !strings.Contains(s, "First post") || !strings.Contains(s, "Count 0") {
		t.Errorf("without scripts the page has %q", s)
	}
	p.Call("Emulation.setScriptExecutionDisabled", map[string]any{"value": false}, nil)

	// The program starts with what the page has, and with what was done in it.
	hold := `(() => { const get = fetch; let go; const held = new Promise(ok => go = ok); window.letGo = go; window.fetch = async (...a) => { await held; return get(...a) } })()`
	var script map[string]any
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": hold}, &script)
	before := asked()
	seen = len(out.String())
	p.Open(url + "/")
	is("document.title", "Home of posts")
	click := func(words string) {
		t.Helper()
		var at struct{ X, Y float64 }
		p.Eval(`(() => { const r = [...document.querySelectorAll("#tela-ahead button")].find(b => b.textContent.startsWith("`+words+`")).getBoundingClientRect(); return {X: r.x + r.width/2, Y: r.y + r.height/2} })()`, &at)
		p.Click(at.X, at.Y)
	}
	click("Count")
	p.Eval(`document.querySelector("#tela-ahead input").focus()`, nil)
	p.Type("Ana was here")
	p.Eval("letGo()", nil)
	wait(`ui v1: posts=[First post] pending=false text="Ana was here" n=0`)
	wait(`text="Ana was here" n=1`)
	p.Wait(framed, 20*time.Second)
	p.Type("!")
	wait(`text="Ana was here!" n=1`)
	time.Sleep(500 * time.Millisecond)
	if n := asked() - before; n != 1 {
		t.Errorf("the posts were asked %d times for one page", n)
	}
	if strings.Contains(out.String()[strings.LastIndex(out.String(), "posts asked"):], "pending=true") {
		t.Error("the program shows a loading state")
	}

	// A change of the server reaches the page, which keeps its state. The sockets
	// of the old one end, and the page has one to the new.
	if !strings.Contains(out.String(), "ui live: v1 twice 40") {
		t.Errorf("the socket does not talk:\n%s", out.String())
	}
	p.Call("Page.removeScriptToEvaluateOnNewDocument", script, nil)
	before = len(out.String())
	if err := os.WriteFile("server.go", []byte(strings.ReplaceAll(servedApp["server.go"], "v1", "v2")), 0o644); err != nil {
		t.Fatal(err)
	}
	wait("server v2: posts asked")
	reloaded(`text="Ana was here!" n=1`)
	for _, want := range []string{"ui live lost: the server is restarting", "ui live: v2 twice 40"} {
		for end := time.Now().Add(20 * time.Second); !strings.Contains(out.String()[before:], want); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q in:\n%s", want, out.String()[before:])
			}
		}
	}

	// Signing in, and the history of the browser.
	press := func(role, name string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			var found bool
			p.Eval(`(() => { const e = [...document.querySelectorAll("#tela button, #tela a, #tela [role]")].find(e => (e.getAttribute("role") ?? {A: "link", BUTTON: "button"}[e.tagName]) == "`+role+`" && (e.ariaLabel || e.textContent) == "`+name+`"); e?.click(); return !!e })()`, &found)
			if found {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("no %s %q", role, name)
			}
		}
	}
	p.Wait(framed, 20*time.Second)
	press("link", "Me")
	wait(`ui me: "" err=sign in to continue`)
	p.Wait(`location.pathname == "/signin"`, 10*time.Second)
	press("button", "Sign in")
	wait(`ui me: "Ana" err=<nil>`)
	is("location.pathname", "/me")
	p.Eval("history.back()", nil)
	p.Wait(`location.pathname == "/"`, 10*time.Second)
	p.Eval("history.forward()", nil)
	p.Wait(`location.pathname == "/me"`, 10*time.Second)
	seen = len(out.String())
	p.Call("Page.reload", nil, nil)
	wait(`ui me: "Ana" err=<nil> pending=false`) // in the page already
	if strings.Contains(out.String()[seen-60:], `ui me: "" err`) {
		t.Error("a reload asks who it is")
	}

	// The session lives on through a restart, and errors of both sides show.
	save("server.go", "v1", "v3")
	reloaded(`ui me: "Ana" err=<nil> pending=false`)
	is("location.pathname", "/me")
	panel := `[...(document.body?.children ?? [])].map(e => e.shadowRoot?.textContent ?? "").join("")`
	save("server.go", "return who, nil", "return nobody, nil")
	wait("undefined: nobody")
	p.Wait(panel+`.includes("undefined: nobody")`, 10*time.Second)
	save("server.go", "v1", "v4")
	p.Wait(`!(`+panel+`.includes("nobody"))`, e2eWait)

	p.Open(url + "/")
	p.Wait(framed, 20*time.Second)
	press("button", "Crash")
	wait("panic: the server is broken")
	p.Wait(panel+`.includes("The server stopped")`, 10*time.Second)
	seen = len(out.String())
	keys <- 'r'
	wait("reloaded in")
	is(panel+`.includes("The server stopped")`, "false")
	p.Open(url + "/plain") // which needs no program
	p.Wait(`document.body?.innerText.includes("First post")`, 10*time.Second)
	is(`document.querySelector("#tela") == null`, "true")
	save("server.go", "First", "Another")
	p.Wait(`document.body?.innerText.includes("Another post")`, e2eWait)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("errors %q", errs)
	}
}
