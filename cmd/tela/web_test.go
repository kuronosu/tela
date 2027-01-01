package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/webdist"
	"github.com/kuronosu/tela/internal/webshell"
)

// simdBuild is what the build information of a program says of simdEnv.
var simdBuild = []byte("build\tGOEXPERIMENT=simd\n")

// codecsBuild is what it says of -codecs.
var codecsBuild = []byte("build\t-tags=" + codecsTag + "\n")

// cpuBuild is what it says of the tag of a web app's server.
var cpuBuild = []byte("build\t-tags=" + cpuTag + "\n")

// The vector instructions are on for Go 1.27 alone, unless the user says no.
func TestSimdEnv(t *testing.T) {
	for _, tc := range []struct{ version, experiments, want string }{
		{"go1.27", "", "GOEXPERIMENT=simd"},
		{"go1.27.5", "", "GOEXPERIMENT=simd"},
		{"go1.27-devel_0123456789", "", "GOEXPERIMENT=simd"},
		{"go1.27.5", "jsonv2", "GOEXPERIMENT=jsonv2,simd"},
		{"go1.27.5", "jsonv2,simd", ""},
		{"go1.27.5", "nosimd", ""},
		{"go1.27.5", "none", ""},
		{"go1.28", "", ""},
		{"go1.270", "", ""},
		{"devel go1.29-0123456789", "", ""},
		{"", "", ""},
	} {
		if got := strings.Join(simdEnv(tc.version, tc.experiments), " "); got != tc.want {
			t.Errorf("simdEnv(%q, %q) = %q, want %q", tc.version, tc.experiments, got, tc.want)
		}
	}
}

// The page of an app has them, and the tags of -codecs, and its server, built with
// the same options for another target, does not: it has telacpu beside the
// user's tags, from -tags or GOFLAGS.
func TestSimdEnvOfServer(t *testing.T) {
	o := buildOptions{Env: webEnv, simd: []string{"GOEXPERIMENT=simd"}, Tags: "a", tagsWithCodecs: "a,telacodecs"}
	if env := o.env(); !slices.Contains(env, "GOEXPERIMENT=simd") || o.tags() != "a,telacodecs" {
		t.Errorf("the page is built without, or with the tags %q", o.tags())
	}
	o = o.forServer("-tags=b", hostPlatform()...)
	if env := o.env(); slices.Contains(env, "GOEXPERIMENT=simd") || o.tags() != "a,telacpu" {
		t.Errorf("the server is built with them, or with the tags %q", o.tags())
	}
	o = buildOptions{}.forServer("-mod=mod -tags=b")
	if o.tags() != "b,telacpu" {
		t.Errorf("the server of a build with GOFLAGS' tags has %q", o.tags())
	}
}

// -codecs adds its tag to those of the user, once.
func TestCodecTags(t *testing.T) {
	for _, tc := range []struct{ tags, goflags, want string }{
		{"", "", "telacodecs"},
		{"a,b", "", "a,b,telacodecs"},
		{"a b", "", "a,b,telacodecs"},
		{"telacodecs,a", "", "telacodecs,a"},
		{"", "-mod=mod -tags=c", "c,telacodecs"},
		{"a", "-tags=c", "a,telacodecs"}, // as in the go command
	} {
		if got := addTag(tc.tags, tc.goflags, codecsTag); got != tc.want {
			t.Errorf("-tags %q, GOFLAGS=%q: %q, want %q", tc.tags, tc.goflags, got, tc.want)
		}
	}
}

// The program of tela dev -codecs has the tag, and so does the page of tela dev
// -web -codecs, but not the app's server, which has telacpu.
func TestDevCodecs(t *testing.T) {
	skipShort(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not in PATH")
	}
	t.Setenv("GOFLAGS", "-tags=a")
	for _, web := range []bool{false, true} {
		target, err := resolveDevTarget(goBin, devOptions{Pkg: "../../examples/hello", Web: web, Codecs: true})
		if err != nil {
			t.Fatal(err)
		}
		if app, server := devTags(target.goflags), devTags(target.hostFlags); app != "teladev,a,telacodecs" || server != "teladev,a,telacpu" {
			t.Errorf("-web %v: the tags of the app are %q, those of its server %q", web, app, server)
		}
	}
}

func TestParseWebArgs(t *testing.T) {
	o, err := parseBuildArgs([]string{"-web", "-size", "-codecs", "-o", "out", "./app"})
	if err != nil || !o.Web || !o.Size || !o.Codecs || o.Out != "out" || !reflect.DeepEqual(o.Env, webEnv) {
		t.Errorf("build: %+v, %v", o, err)
	}
	if o, err = parseRunArgs([]string{"-web", "-addr", ":9000", "-no-open", "-codecs", "./app"}); err != nil || !o.Web || !o.Codecs || o.Addr != ":9000" || !o.NoOpen || !reflect.DeepEqual(o.Env, webEnv) {
		t.Errorf("run: %+v, %v", o, err)
	}
	d, err := parseDevArgs([]string{"-web", "--preview", "A", "--no-state", "-codecs", "./app"})
	if err != nil || !d.Web || !d.Codecs || d.Preview != "A" || !d.NoState {
		t.Errorf("dev: %+v, %v", d, err)
	}
	for _, tc := range []struct {
		parse func([]string) error
		args  []string
		want  string
	}{
		{runErr, []string{"-addr", ":1"}, "add -web"},
		{runErr, []string{"-web", "-addr", "8080"}, "not host:port"},
		{devErr, []string{"-no-open"}, "add -web"},
		{devErr, []string{"-web", "--size", "10x10"}, "--size does not apply"},
		{devErr, []string{"-web", "--scale", "2"}, "--scale does not apply"},
		{devErr, []string{"-web", "--dark"}, "--dark does not apply"},
		{devErr, []string{"-web", "--devtools"}, "--devtools does not apply"},
		{devErr, []string{"-web", "--debug"}, "--debug does not apply"},
	} {
		if err := tc.parse(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.args, err, tc.want)
		}
	}
	if err := checkWebFlags(buildOptions{Console: true}); err == nil {
		t.Error("-console is taken")
	}
	if err := checkWebFlags(buildOptions{ID: "a.b"}); err == nil {
		t.Error("-id is taken")
	}
}

func runErr(args []string) error { _, err := parseRunArgs(args); return err }
func devErr(args []string) error { _, err := parseDevArgs(args); return err }

func TestWebLdflags(t *testing.T) {
	for _, tc := range []struct {
		opts    buildOptions
		goflags string
		want    string
	}{
		{buildOptions{}, "", "-s -w"},
		{buildOptions{Ldflags: "-s=false"}, "", "-s -w -s=false"},
		{buildOptions{Version: "1.2.3"}, "", "-s -w -X " + appverVersion + "=1.2.3"},
		{buildOptions{}, "-ldflags=-w", ""},
	} {
		if got := webLdflags(tc.opts, tc.goflags); got != tc.want {
			t.Errorf("%+v %q: %q, want %q", tc.opts, tc.goflags, got, tc.want)
		}
	}
}

func TestWindowColors(t *testing.T) {
	for _, tc := range []struct{ class, light, dark string }{
		{"", "", ""},
		{"p-4 text-red-500", "", ""},
		{"bg-black/50", "", ""},
		{"bg-white", "#ffffff", "#ffffff"},
		{"bg-background text-foreground", "#ffffff", "#0a0a0a"},
		{"bg-[#123456] dark:bg-black", "#123456", "#000000"},
	} {
		if light, dark := windowColors(tc.class); light != tc.light || dark != tc.dark {
			t.Errorf("%q: %q and %q, want %q and %q", tc.class, light, dark, tc.light, tc.dark)
		}
	}
}

func TestImporters(t *testing.T) {
	bt := &buildTarget{pkg: listedPackage{ImportPath: "app", Imports: []string{"net/http"}}, deps: map[string]listedPackage{
		"b": {ImportPath: "b", Imports: []string{"fmt", "net/http"}},
		"c": {ImportPath: "c"},
		"x": {ImportPath: "x", Standard: true, Imports: []string{"net/http"}},
	}}
	if got := importers(bt, "net/http"); !slices.Equal(got, []string{"app", "b"}) {
		t.Errorf("importers %v", got)
	}
}

func TestUsesFiles(t *testing.T) {
	const tela = "github.com/kuronosu/tela"
	deps := map[string]listedPackage{
		"os":                    {ImportPath: "os", Standard: true},
		tela:                    {ImportPath: tela, Imports: []string{"os", tela + "/internal/core"}},
		tela + "/kit":           {ImportPath: tela + "/kit", Imports: []string{tela, tela + "/desktop"}},
		tela + "/desktop":       {ImportPath: tela + "/desktop", Imports: []string{"os"}},
		tela + "/internal/core": {ImportPath: tela + "/internal/core", Imports: []string{"os"}},
		"app/notes":             {ImportPath: "app/notes", Imports: []string{"fmt"}},
		"lib":                   {ImportPath: "lib", Imports: []string{"os"}},
	}
	for _, tc := range []struct {
		imports []string
		drop    string // not in the program
		want    bool
	}{
		{[]string{tela, tela + "/kit", "app/notes"}, "lib", false},
		{[]string{tela, "os"}, "lib", true},
		{[]string{tela, tela + "/desktop"}, "lib", true},
		{[]string{tela, "lib"}, "", true},
	} {
		bt := &buildTarget{pkg: listedPackage{ImportPath: "app", Imports: tc.imports}, deps: maps.Clone(deps)}
		delete(bt.deps, tc.drop)
		if got := usesFiles(bt); got != tc.want {
			t.Errorf("%v: %v", tc.imports, got)
		}
	}
}

func TestWebFonts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plain.go", "package main\nimport \"github.com/kuronosu/tela\"\nvar x = tela.App{}\n")
	write("fonts.go", `package main
import "github.com/kuronosu/tela"
var x = tela.FontURL("Lora", "fonts/Lora.ttf", "fonts/missing.ttf", "../out.ttf", "https://example.com/a.ttf").Serif()
`)
	write("fonts/Lora.ttf", "lora")
	for file, want := range map[string]struct {
		first string
		own   []string
	}{"plain.go": {webdist.Fonts()[0].LatinName, nil}, "fonts.go": {"", []string{"fonts/Lora.ttf"}}} {
		var s webdist.Site
		p := listedPackage{ImportPath: "app", Dir: dir, GoFiles: []string{file}, Imports: []string{telaImportPath}}
		if err := webFonts(&s, &buildTarget{pkg: p}); err != nil {
			t.Fatal(err)
		}
		var own []string
		for _, f := range s.Fonts {
			if f.Family == "" {
				own = append(own, f.Name)
			}
		}
		if s.FirstFont != want.first || !slices.Equal(own, want.own) {
			t.Errorf("%s: the first font is %q and the app's %q, want %q and %q", file, s.FirstFont, own, want.first, want.own)
		}
	}
}

func TestFontsOnlyInProgram(t *testing.T) {
	const js, other = "//go:build js\n\n", "//go:build !js\n\n"
	const head = "package main\nimport \"github.com/kuronosu/tela\"\n"
	const lora = "var fonts = []tela.Font{\n\ttela.FontURL(\"Lora\", \"Lora.ttf\").Serif(),\n}\n"
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a build tag":         {map[string]string{"fonts.go": js + head + lora}, `fonts.go:6: the pages`},
		"a file name":         {map[string]string{"fonts_js.go": head + lora}, `fonts_js.go:4: the pages`},
		"no tag":              {map[string]string{"fonts.go": head + lora}, ""},
		"both":                {map[string]string{"a.go": js + head + lora, "b.go": other + head + `var fonts = []tela.Font{tela.FontData("lora", nil)}`}, ""},
		"both, of a folder":   {map[string]string{"a.go": js + head + lora, "b.go": other + head + `var fonts = []tela.Font{tela.FontFS(nil, "Lora", "*.ttf")}`}, ""},
		"another font there":  {map[string]string{"a.go": js + head + lora, "b.go": other + head + `var fonts = []tela.Font{tela.FontData("Geist", nil)}`}, `a.go:6: the pages`},
		"a name not literal":  {map[string]string{"a.go": js + head + lora, "b.go": other + head + `var fonts = []tela.Font{tela.FontData(name, nil)}`}, ""},
		"in a test, no build": {map[string]string{"a.go": js + head + lora, "b_test.go": head + `var x = tela.FontData("Lora", nil)`}, `a.go:6: the pages`},
	} {
		dir := t.TempDir()
		p := listedPackage{ImportPath: "app", Dir: dir, Imports: []string{telaImportPath}}
		for file, src := range tc.files {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(src, other) && !strings.HasSuffix(file, "_test.go") {
				p.GoFiles = append(p.GoFiles, file)
			}
		}
		got, err := fontsOnlyInProgram(&buildTarget{pkg: p}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.Join(got, "\n"); !strings.HasPrefix(text, tc.want) || (text == "") != (tc.want == "") || len(got) > 1 {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestByteSize(t *testing.T) {
	for n, want := range map[int64]string{12: "12 B", 6100: "6.1 kB", 23671022: "23.67 MB"} {
		if got := byteSize(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}

func TestListenWeb(t *testing.T) {
	a, err := listenWeb("")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := listenWeb("") // the port of a is taken
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if webURL(a) == webURL(b) || !strings.HasPrefix(webURL(a), "http://localhost:") {
		t.Errorf("%s and %s", webURL(a), webURL(b))
	}
	if _, err := listenWeb(a.Addr().String()); err == nil || !strings.Contains(err.Error(), "-addr") {
		t.Errorf("a taken -addr: %v", err)
	}
}

// newTestWebDev is a session whose builds are files the test makes.
func newTestWebDev(t *testing.T, w io.Writer) *webDev {
	return &webDev{session: "s", log: &devLog{w: w, verbose: true}, keep: true,
		target: &devTarget{}, changed: func([]listedPackage) {},
		tried: make(chan struct{}),
		site:  webdist.Site{Title: "Dev", WasmExec: []byte("exec()")},
		pages: map[chan struct{}]bool{}}
}

func (d *webDev) testBuild(t *testing.T, gen int, keep bool) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(exe, []byte("\x00asm"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.built(webBuild{buildResult: buildResult{gen: gen, exe: exe, owned: true}}, nil, time.Now(), keep)
}

func TestDevWebServer(t *testing.T) {
	var out syncBuffer
	d := newTestWebDev(t, &out)
	srv := httptest.NewServer(d)
	defer srv.Close()
	base := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	get := func(path, accept string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", base+path, nil)
		req.Header.Set("Accept", accept)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	// The events: the state on connection, then on every change.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/-/tela/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	next := func() devEvent {
		t.Helper()
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var e devEvent
				if err := json.Unmarshal([]byte(data), &e); err != nil {
					t.Fatal(err)
				}
				return e
			}
		}
		t.Fatalf("the events ended: %v", lines.Err())
		return devEvent{}
	}
	if e := next(); e != (devEvent{Session: "s", Keep: true}) {
		t.Errorf("at the start: %+v", e)
	}
	if code, page := get("/", "text/html"); code != 200 || strings.Contains(page, "exec()") || !strings.Contains(page, "/-/tela/dev.js?gen=0") {
		t.Errorf("before the first build: %d\n%s", code, page)
	}
	d.built(webBuild{buildResult: buildResult{gen: 1, err: errors.New("exit"), output: "./main.go:1:1: no"}}, nil, time.Now(), true)
	if e := next(); e.Gen != 0 || e.Problem != "./main.go:1:1: no" {
		t.Errorf("a failed build: %+v", e)
	}
	d.testBuild(t, 2, true)
	if e := next(); e != (devEvent{Session: "s", Gen: 2, Keep: true}) {
		t.Errorf("a good build: %+v", e)
	}
	d.testBuild(t, 3, false)
	if e := next(); e.Gen != 3 || e.Keep {
		t.Errorf("a fresh build: %+v", e)
	}

	for _, tc := range []struct {
		path, accept string
		code         int
		want         string
	}{
		{"/", "text/html", 200, `"wasm":"app-3.wasm"`},
		{"/notes/v1.2", "text/html", 200, `"wasm":"app-3.wasm"`},
		{"/app-3.wasm", "*/*", 200, "\x00asm"},
		{"/app-2.wasm", "*/*", 404, ""},
		{"/notes/app-3.wasm", "*/*", 404, ""}, // the loader looks for the app's folder
		{"/manifest.webmanifest", "*/*", 200, `"name": "Dev"`},
		{"/-/tela/dev.js?gen=2", "*/*", 200, `{"session":"s","gen":2,"state":true}`},
		{"/-/tela/nope", "*/*", 404, ""},
	} {
		if code, body := get(tc.path, tc.accept); code != tc.code || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d, %.200q", tc.path, code, body)
		}
	}

	// What a page sends is printed, without the terminal's controls.
	post := func(path, body string, header ...string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
			if header[i] == "Host" {
				req.Host = header[i+1]
			}
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	post("/-/tela/output", "hello\x1b[2J\n")
	post("/-/tela/report", `{"kept":3,"reset":1,"lines":["state reset: X"]}`)
	for _, want := range []string{"hello[2J\n", "(state: 3 kept, 1 reset)", "state reset: X", "build failed:\n./main.go:1:1: no"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the terminal lacks %q:\n%s", want, out.String())
		}
	}
	// Other sites are kept out.
	if c := post("/-/tela/output", "evil", "Origin", "http://evil.example"); c != 403 {
		t.Errorf("a cross-origin post: %d", c)
	}
	if c := post("/-/tela/output", "evil", "Host", "evil.example"); c != 403 {
		t.Errorf("another name for this machine: %d", c)
	}
	if strings.Contains(out.String(), "evil") {
		t.Error("another site wrote to the terminal")
	}
}

func TestLocalHost(t *testing.T) {
	for _, tc := range []struct {
		addr, host string
		want       bool
	}{
		{"", "localhost:8080", true},
		{"", "127.0.0.1:8080", true},
		{"", "[::1]:8080", true},
		{"", "evil.example:8080", false},
		{"", "localhost.evil.example", false},
		{"localhost:80", "localhost", true},
		{"127.0.0.1:9000", "evil.example:9000", false},
		{":9000", "192.168.1.2:9000", true},
		{"192.168.1.2:9000", "laptop.local:9000", true},
	} {
		if got := localHost(&http.Request{Host: tc.host}, tc.addr); got != tc.want {
			t.Errorf("-addr %q, host %q: %v", tc.addr, tc.host, got)
		}
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)
		r.Host = tc.host
		onlyLocal(http.NotFoundHandler(), tc.addr).ServeHTTP(w, r)
		if (w.Code == 404) != tc.want || !tc.want && w.Code != 403 {
			t.Errorf("tela run -web -addr %q, host %q: %d", tc.addr, tc.host, w.Code)
		}
	}
	// The app's own server is asked directly too, on its port.
	for addr, want := range map[string]bool{"": true, "localhost:80": true, "[::1]:80": true, ":9000": false, "192.168.1.2:9000": false} {
		dir := t.TempDir()
		if err := writeServed(dir, webdist.Site{}, webdist.Program{}, addr); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, webshell.Name))
		if err != nil {
			t.Fatal(err)
		}
		var site webshell.Site
		if err := json.Unmarshal(b, &site); err != nil || site.Local != want {
			t.Errorf("-addr %q: the server is for this machine only: %v, %v", addr, site.Local, err)
		}
	}
}

// webApp prints its version and a count that each mount increments, so the
// output says whether a reload kept it.
const webApp = `package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

func screen() tela.Node {
	n, set := tela.UseState(0)
	tela.UseMount(func() func() {
		set.Update(func(n int) int { return n + 1 })
		return nil
	})
	fmt.Printf("webapp: v1 count=%d\n", n)
	return Div(Class("p-4"), Text("x"))
}

var App = tela.App{Title: "Web App", Description: "For the test", RootClass: "bg-slate-900", ColorScheme: tela.Dark, Root: tela.C(screen)}

func main() { tela.Main(App) }
`

// TestBuildWeb builds a site and reads it back; with TELA_CHROMIUM=1 it also
// loads it in Chromium.
func TestBuildWeb(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	dir := bundleModule(t, map[string]string{"webapp/main.go": webApp, "webapp/icon.svg": packageIcon})
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"build", "-web", "-size", "-v", "./webapp"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	site := filepath.Join(dir, "webapp-web")
	if !strings.Contains(stdout.String(), "webapp-web\n") {
		t.Errorf("stdout %q", stdout.String())
	}
	for _, want := range []string{"brotli is not installed", "index.html", "github.com/kuronosu/tela/internal/core", `title "Web App"`} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
		}
	}
	if strings.Contains(stderr.String(), "net/http") {
		t.Errorf("Tela links net/http into a web app:\n%s", stderr.String())
	}
	var program string
	entries, _ := os.ReadDir(site)
	for _, e := range entries {
		if regexp.MustCompile(`^app\.[0-9a-f]{12}\.wasm$`).MatchString(e.Name()) {
			program = e.Name()
		}
	}
	page, err := os.ReadFile(filepath.Join(site, "index.html"))
	if err != nil || program == "" {
		t.Fatalf("the site has %v: %v", entries, err)
	}
	if b, err := os.ReadFile(filepath.Join(site, program)); err != nil || bytes.Contains(b, simdBuild) != (simdEnv(runtime.Version(), "") != nil) || bytes.Contains(b, codecsBuild) {
		t.Errorf("vector instructions in the program: %v, the tag of -codecs: %v, %v", bytes.Contains(b, simdBuild), bytes.Contains(b, codecsBuild), err)
	}
	for _, want := range []string{program, "<title>Web App</title>", "For the test", "icon.svg", `content="dark"`, "html { background: #0f172b }"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if head, _ := os.ReadFile(filepath.Join(site, program)); !bytes.HasPrefix(head, []byte("\x00asm")) {
		t.Error("the program is not WebAssembly")
	}

	if os.Getenv("TELA_CHROMIUM") != "1" {
		return
	}
	// The host of a deep address in a folder, which compresses nothing: the
	// loader finds the folder and unpacks the copy.
	framed := make(chan string, 1)
	files := http.FileServer(http.Dir(site))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := strings.HasPrefix(r.URL.Path, "/repo/")
		switch {
		case r.URL.Path == "/framed":
			framed <- r.FormValue("base")
		case ok && strings.HasPrefix(r.Header.Get("Accept"), "text/html"):
			w.Write([]byte(`<script>new PerformanceObserver(() => fetch('/framed?base=' + document.baseURI)).observe({ entryTypes: ['mark'] })</script>`))
			w.Write(page)
		case ok:
			http.StripPrefix("/repo/", files).ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	openChromium(t, srv.URL+"/repo/notes/3")
	select {
	case base := <-framed:
		if base != srv.URL+"/repo/" {
			t.Errorf("the page's base is %s", base)
		}
	case <-time.After(e2eWait):
		t.Error("no frame")
	}
}

// openChromium opens url in a headless Chromium until the test ends.
func openChromium(t *testing.T, url string) {
	t.Helper()
	cmd := exec.Command(chromium.Bin(), "--headless=new", "--no-first-run", "--user-data-dir="+t.TempDir(), "--window-size=800,600", url)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		interruptProcess(cmd.Process)
		cmd.Wait()
		time.Sleep(200 * time.Millisecond) // its helpers write to the profile until they end
	})
}

// TestDevWebInChromium runs tela dev -web with a real page: a reload keeps
// the state, a build error keeps the page, and a crash is printed.
func TestDevWebInChromium(t *testing.T) {
	skipShort(t)
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not in PATH")
	}
	dir := bundleModule(t, map[string]string{"main.go": webApp})
	t.Chdir(dir)
	var out syncBuffer
	keys := make(chan rune)
	done := make(chan error, 1)
	go func() {
		_, err := devWebMain(goBin, devOptions{Pkg: ".", Web: true, noTerminal: true, keys: keys}, io.Discard, &out)
		done <- err
	}()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		select {
		case keys <- 'q':
			if err := <-done; err != nil {
				t.Error(err)
			}
		case err := <-done:
			t.Errorf("tela dev ended by itself: %v", err)
		}
	}
	t.Cleanup(stop)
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
		t.Fatalf("no %q in:\n%s", want, out.String())
	}
	save := func(old, new string) {
		t.Helper()
		if err := os.WriteFile("main.go", []byte(strings.Replace(webApp, old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wait("; r reloads")
	openChromium(t, regexp.MustCompile(`http://\S+/`).FindString(out.String()))
	wait("v1 count=1")
	save("v1", "v2")
	wait("v2 count=1") // the state of the first build
	wait("v2 count=2")
	if !strings.Contains(out.String(), "1 kept, 0 reset") {
		t.Errorf("no report of the kept state:\n%s", out.String())
	}
	save(`Text("x")`, `Text(x)`)
	wait("build failed:\n")
	wait("undefined: x")
	keys <- 'R'
	wait("build failed:\n")
	save("v1", "v3")
	wait("v3 count=3")
	save(`return Div`, `if n > 3 { panic("boom") }; return Div`)
	wait("panic: boom")
	save("v1", "v4")
	wait("v4 count=1") // a crash loses the state
	stop()
}
