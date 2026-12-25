package webdist

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/webshell"
)

func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPage(t *testing.T) {
	s := Site{Title: `A </script> & "B"`, Description: `say "hi"`, Light: "#ffffff", Dark: "#0a0a0a", WasmExec: []byte("exec()"),
		Icons: []Icon{{Name: "icon.svg", Type: "image/svg+xml"}, {Name: "icon-192.png", Type: "image/png", Size: 192}, {Name: "icon-512.png", Type: "image/png", Size: 512}}}
	b, err := s.Page(Program{Name: "app.0123456789ab.wasm", Size: 5, Copies: []string{".br", ".gz"}})
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{
		`<title>A &lt;/script&gt; &amp; &#34;B&#34;</title>`,
		`<meta name="description" content="say &#34;hi&#34;">`,
		`<meta name="theme-color" content="#0a0a0a" media="(prefers-color-scheme: dark)">`,
		`@media (prefers-color-scheme: dark) { html { background: #0a0a0a } }`,
		`"wasm":"app.0123456789ab.wasm","z":[[".br","brotli"],[".gz","gzip"]]`,
		`<link rel="icon" href="icon.svg"`,
		`<link rel="apple-touch-icon" href="icon-192.png">`,
		`<link rel="manifest" href="manifest.webmanifest">`,
		"exec()",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if n := strings.Count(page, "</script>"); n != 2 {
		t.Errorf("%d </script>, want 2: the title ended a script", n)
	}
	// A site works in any folder of a host.
	for _, bad := range []string{`href="/`, `src="/`, "ZgotmplZ", "icon-512", "CONFIG", "telaDev = "} {
		if strings.Contains(page, bad) {
			t.Errorf("the page has %s", bad)
		}
	}
	if m := string(s.Manifest()); !strings.Contains(m, `"start_url": "."`) || !strings.Contains(m, "icon-512.png") {
		t.Errorf("manifest: %s", m)
	}

	// One scheme: one color, whatever the system prefers.
	s.Scheme = "dark"
	b, _ = s.Page(Program{Name: "a.wasm"})
	if p := string(b); !strings.Contains(p, "html { background: #0a0a0a }") || !strings.Contains(p, `name="color-scheme" content="dark"`) || strings.Contains(p, "#ffffff") {
		t.Errorf("a dark app's page is not dark")
	}

	// No good build yet: the dev script alone.
	b, _ = s.Page(Program{DevScript: "/dev.js"})
	if p := string(b); strings.Contains(p, "exec()") || !strings.Contains(p, `<script src="/dev.js"></script>`) {
		t.Errorf("the page without a program:\n%s", p)
	}
}

// TestLoaderSize keeps the loader under 2.5 KB compressed, the page with it
// and its style under 3.4, and the file system of the programs that use files
// under 4: every visit pays for them before the program.
func TestLoaderSize(t *testing.T) {
	loader := len(Gzip(stripJS([]byte(loaderJS))))
	files := len(Gzip(tightJS(filesJS)))
	b, err := Site{Title: "App", NoFiles: true}.Page(Program{Name: "app.0123456789ab.wasm", Size: 20e6, Copies: []string{".br", ".gz"}})
	if err != nil {
		t.Fatal(err)
	}
	page := len(Gzip(b))
	t.Logf("loader %d bytes, page %d, files.js %d", loader, page, files)
	if loader > 2560 || page > 3400 || files > 4096 {
		t.Errorf("compressed, the loader is %d bytes (at most 2560), the page without wasm_exec.js %d (at most 3400) and files.js %d (at most 4096)", loader, page, files)
	}
}

func TestDevScript(t *testing.T) {
	b, err := DevScript(DevConfig{Session: "x", Gen: 3, State: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), `})({"session":"x","gen":3,"state":true});`) {
		t.Errorf("the script ends %q", b[len(b)-60:])
	}
}

func TestStripJS(t *testing.T) {
	const src = "// a comment\n\"use strict\";\n\n\tif (x) {\n\t\t// another\n\t\ty = \"http://a\"; // kept\n\t}\n"
	if got, want := string(stripJS([]byte(src))), "\"use strict\";\nif (x) {\ny = \"http://a\"; // kept\n}"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	const notice = "// Copyright 2018 A\n// A license.\n"
	if got := string(stripJS([]byte(notice + "\n// about\nx()\n"))); got != notice+"x()" {
		t.Errorf("with a notice: %q", got)
	}
	const tight = "// about\nconst f = (a, b) => {\n\tif (a in b) return 'x: ' + a - -1;\n\tlet c = [`; ${a} `], d = \" = \";\n};\n"
	if got, want := string(tightJS([]byte(tight))), "const f=(a,b)=>{\nif(a in b)return 'x: ' + a - -1;\nlet c=[`; ${a} `],d=\" = \";\n};"; got != want {
		t.Errorf("tight: got %q, want %q", got, want)
	}
}

func TestWasmExec(t *testing.T) {
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("no go command") // Wine
	}
	b, err := WasmExec(strings.TrimSpace(string(root)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("globalThis.Go = class")) || !bytes.Contains(stripJS(b), []byte("_scheduledTimeouts")) {
		t.Error("wasm_exec.js changed: check loader.js against it (fs.writeSync, exit, _resume, _scheduledTimeouts)")
	}
	if _, err := WasmExec(t.TempDir()); err == nil || !strings.Contains(err.Error(), "wasm_exec.js") {
		t.Errorf("no toolchain: %v", err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	s := Site{Title: "App", Icons: []Icon{{Name: "icon.svg", Type: "image/svg+xml", Data: []byte("<svg/>")}}}
	one, two := bytes.Repeat([]byte("one "), 1000), bytes.Repeat([]byte("two "), 1000)
	r, err := s.Write(dir, one, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Reused || r.Raw != 4000 || r.Gzip == 0 || r.Gzip > 200 || r.Brotli != 0 {
		t.Errorf("first: %+v", r)
	}
	old := r.Program
	if err := os.WriteFile(filepath.Join(dir, "robots.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Write(dir, one, ""); err != nil || !r.Reused {
		t.Errorf("the same program again: %+v, %v", r, err)
	}
	if r, err = s.Write(dir, two, ""); err != nil || r.Reused || r.Program == old {
		t.Errorf("another program: %+v, %v", r, err)
	}
	want := []string{"404.html", r.Program, r.Program + ".gz", "icon.svg", "index.html", "manifest.webmanifest", "robots.txt"}
	if got := names(t, dir); !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

// Tela's fonts are beside the program under names that change with them, and
// the app's own under theirs.
func TestWriteFonts(t *testing.T) {
	dir := t.TempDir()
	const whole, latin = "tela.0123456789abcdef.ttf", "tela.fedcba9876543210.ttf"
	slice := bytes.Repeat([]byte("latin "), 300)
	s := Site{Title: "App", FirstFont: latin, Fonts: []Font{
		{Family: "Inter", Name: whole, Data: bytes.Repeat([]byte("inter "), 400), LatinName: latin, Latin: slice},
		{Family: "Inter", Name: "tela.00000000000000aa.ttf", Data: []byte("italic"), Italic: true}, {Name: "fonts/Mine.ttf", Data: slice},
	},
		// The page rendered ahead has the same slice.
		Files: []File{{Name: latin, Type: "font/ttf", Data: slice}}}
	for _, old := range []string{"tela.1111111111111111.ttf", "tela.1111111111111111.ttf.gz", "Other.ttf"} {
		if err := os.WriteFile(filepath.Join(dir, old), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Write(dir, []byte("program"), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Files) != 1 || r.Files[0].Name != latin || r.Files[0].Raw != int64(len(slice)) || r.Files[0].Gzip == 0 {
		t.Errorf("the report has the files %+v, want the first font", r.Files)
	}
	want := []string{"Other.ttf", "tela.00000000000000aa.ttf", whole, whole + ".gz", latin, latin + ".gz"}
	got := slices.DeleteFunc(names(t, dir), func(n string) bool { return !strings.Contains(n, ".ttf") })
	if !slices.Equal(got, want) {
		t.Errorf("fonts %v, want %v", got, want)
	}
	page, err := os.ReadFile(filepath.Join(dir, PageName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"font":"` + latin + `"`,
		`"fonts":{"":[{"url":"fonts/Mine.ttf"}],"Inter":[{"url":"` + whole + `","latin":"` + latin + `"},{"url":"tela.00000000000000aa.ttf","italic":true}]}`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page has no %s", want)
		}
	}
	for path, cache := range map[string]string{"/" + whole: "immutable", "/fonts/Mine.ttf": "no-cache"} {
		w := httptest.NewRecorder()
		Files(dir).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if h := w.Result().Header; h.Get("Content-Type") != "font/ttf" || !strings.Contains(h.Get("Cache-Control"), cache) {
			t.Errorf("%s: %v", path, h)
		}
	}
	// A file of the app keeps its name, so its copies follow its bytes.
	s.Fonts[2].Data = bytes.Repeat([]byte("other "), 300)
	if _, err := s.Write(dir, []byte("program"), ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "fonts", "Mine.ttf.gz")); !bytes.Equal(b, Gzip(s.Fonts[2].Data)) {
		t.Error("the copy of a changed font is the old one's")
	}
	// A site without a program has only what its pages name.
	if _, err := (Site{Title: "App", Fonts: s.Fonts, Files: s.Files, Screens: []Screen{{Path: "/"}}}).Write(dir, nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); slices.Contains(got, whole) || !slices.Contains(got, latin) {
		t.Errorf("the site without a program has %v", got)
	}
	for _, f := range Fonts() {
		if !builtFile.MatchString(f.Name) || f.LatinName != "" && !builtFile.MatchString(f.LatinName) {
			t.Errorf("%s, %s: a later build does not replace it", f.Name, f.LatinName)
		}
	}
}

// The script of the sound is there for a program that has some, under a name
// with its hash, and the page says it.
func TestWriteAudio(t *testing.T) {
	dir := t.TempDir()
	s := Site{Title: "App", NoFiles: true, Offline: true}
	scripts := func() []string {
		return slices.DeleteFunc(names(t, dir), func(n string) bool { return !strings.HasSuffix(n, ".js") || n == WorkerName })
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, s.Audio = range []bool{false, true, false} {
		if _, err := s.Write(dir, []byte("program"), ""); err != nil {
			t.Fatal(err)
		}
		got := scripts()
		if !s.Audio {
			if len(got) != 0 || strings.Contains(read(PageName), "telaWorklet") {
				t.Errorf("a site without sound has the script: %v", got)
			}
			continue
		}
		if len(got) != 1 || !builtFile.MatchString(got[0]) {
			t.Fatalf("the scripts are %v", got)
		}
		for _, page := range []string{PageName, NotFoundName} {
			if !strings.Contains(read(page), `telaWorklet="`+got[0]+`";`) {
				t.Errorf("%s does not name the script", page)
			}
		}
		if !strings.Contains(read(WorkerName), got[0]) {
			t.Error("the worker does not keep the script")
		}
		js := read(got[0])
		if !strings.Contains(js, "registerProcessor('tela-output',class extends AudioWorkletProcessor{") || strings.Contains(js, "//") {
			t.Errorf("the script is\n%s", js)
		}
		t.Logf("%d bytes, %d compressed", len(js), len(Gzip([]byte(js))))
		w := httptest.NewRecorder()
		Files(dir).ServeHTTP(w, httptest.NewRequest("GET", "/"+got[0], nil))
		if h := w.Result().Header; !strings.HasPrefix(h.Get("Content-Type"), "text/javascript") || !strings.Contains(h.Get("Cache-Control"), "immutable") {
			t.Errorf("%v", h)
		}
	}
}

func TestWriteBrotli(t *testing.T) {
	brotli, err := exec.LookPath("brotli")
	if err != nil {
		t.Skip("no brotli command")
	}
	dir := t.TempDir()
	r, err := Site{Title: "App"}.Write(dir, bytes.Repeat([]byte("tela "), 5000), brotli)
	if err != nil {
		t.Fatal(err)
	}
	if r.Brotli == 0 || r.Brotli >= r.Gzip || !slices.Contains(names(t, dir), r.Program+".br") {
		t.Errorf("%+v, files %v", r, names(t, dir))
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	r, err := Site{Title: "App"}.Write(dir, bytes.Repeat([]byte("x"), 5000), "")
	if err != nil {
		t.Fatal(err)
	}
	h := Files(dir)
	get := func(path, accept string, header ...string) *http.Response {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept", accept)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Result()
	}
	const page = "text/html,*/*"

	res := get("/"+r.Program, "*/*", "Accept-Encoding", "gzip, deflate, br")
	if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Content-Type") != "application/wasm" ||
		!strings.Contains(res.Header.Get("Cache-Control"), "immutable") || res.Header.Get("Vary") != "Accept-Encoding" {
		t.Errorf("the program: %v", res.Header)
	}
	z, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b := readAll(t, z); len(b) != 5000 {
		t.Errorf("the program has %d bytes", len(b))
	}
	if res = get("/"+r.Program, "*/*", "Accept-Encoding", "gzip;q=0, identity"); res.Header.Get("Content-Encoding") != "" || len(readAll(t, res.Body)) != 5000 {
		t.Errorf("without gzip: %v", res.Header)
	}
	for _, tc := range []struct {
		path, accept string
		status       int
		page         bool
	}{
		{"/", page, 200, true},
		{"/index.html", page, 200, true}, // no redirect
		{"/notes/3", page, 200, true},
		{"/notes/v1.2", page, 200, true},
		{"/notes/" + r.Program, "*/*", 404, false},
		{"/missing.png", "image/png", 404, false},
		{"/../webdist.go", "*/*", 404, false},
	} {
		res := get(tc.path, tc.accept)
		body := readAll(t, res.Body)
		if res.StatusCode != tc.status || strings.Contains(body, "<title>App") != tc.page {
			t.Errorf("%s: status %d, page %v", tc.path, res.StatusCode, strings.Contains(body, "<title>App"))
		}
		if tc.page && res.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %v", tc.path, res.Header)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

// section is a section of a WebAssembly file, shorter than 128 bytes.
func section(id byte, body string) string { return string([]byte{id, byte(len(body))}) + body }

func name(s string) string { return string([]byte{byte(len(s))}) + s }

func TestSizes(t *testing.T) {
	// One imported function and three with bodies of 3, 5 and 4 bytes.
	fnNames := "\x04" + "\x00" + name("import") + "\x01" + name("example.com_a_b_2ec.F") + "\x02" + name("example.com_a._T_.M") + "\x03" + name("type_.eq.x")
	wasm := "\x00asm\x01\x00\x00\x00" +
		section(2, "\x01") +
		section(10, "\x03\x03aaa\x05bbbbb\x04cccc") +
		section(11, "0123456789") +
		section(0, name("name")+section(1, fnNames))
	s, err := Sizes([]byte(wasm), []string{"example.com/a", "example.com/a/b.c", "fmt"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Code != 16 || s.Data != 10 {
		t.Errorf("code %d, data %d", s.Code, s.Data)
	}
	want := []PackageSize{{"example.com/a", 5}, {"", 4}, {"example.com/a/b.c", 3}}
	if !slices.Equal(s.Packages, want) {
		t.Errorf("packages %v, want %v", s.Packages, want)
	}
	for _, bad := range []string{"", "\x7fELF....", wasm[:30], "\x00asm\x01\x00\x00\x00" + section(10, "\x00")} {
		if _, err := Sizes([]byte(bad), nil); err == nil {
			t.Errorf("no error for %q", bad)
		}
	}
}

// screens are the pages of an app of two routes, as internal/webhtml writes
// them.
func screens() Site {
	return Site{Title: "App", Description: "An app", WasmExec: []byte("exec()"), Light: "#ffffff", Dark: "#0a0a0a",
		Icons: []Icon{{Name: "icon.svg", Type: "image/svg+xml", Data: []byte("<svg/>")}},
		Screens: []Screen{
			{Path: "/", Lang: "en", Head: `<style id="tela-css">.t0{}</style>`, Root: ` class="t0"`, Body: "<h1>Home</h1>", Title: "Home"},
			{Path: "/about", Head: `<base href="../"><style id="tela-css"></style>`, Body: "<p>About</p>", Title: "About", Description: "What it is."},
			{Path: "*", Head: `<base href="/">`, Body: "<p>Lost</p>"},
		},
		Files: []File{{Name: "tela.0123456789abcdef.ttf", Type: "font/ttf", Data: bytes.Repeat([]byte("font "), 1000)}, {Name: "tela.0123456789abcdee.png", Type: "image/png", Data: []byte("png")}},
	}
}

func read(t *testing.T, elem ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(elem...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestWriteStatic: a site without a program is its screens, and what an
// older build with one left is gone.
func TestWriteStatic(t *testing.T) {
	dir := t.TempDir()
	s := screens()
	s.Screens = append(s.Screens, Screen{Path: "/old/page"})
	if _, err := s.Write(dir, []byte("wasm"), ""); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "old", "index.html")
	if err := os.WriteFile(mine, []byte("<p>by hand</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	s = screens()
	r, err := s.Write(dir, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"404.html", "about/index.html", "icon.svg", "index.html", "old/index.html", "tela.0123456789abcdee.png", "tela.0123456789abcdef.ttf", "tela.0123456789abcdef.ttf.gz"}
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	if r.Program != "" || len(r.Pages) != 3 || len(r.Files) != 2 || r.Files[0].Gzip == 0 || r.Files[1].Gzip != 0 {
		t.Errorf("report %+v", r)
	}
	home, about := read(t, dir, "index.html"), read(t, dir, "about", "index.html")
	for _, want := range []string{`<html lang="en">`, `<title>App</title>`, `content="An app"`, `<body class="t0"><h1>Home</h1></body>`, `<link rel="icon" href="icon.svg"`, `name="theme-color"`} {
		if !strings.Contains(home, want) {
			t.Errorf("no %s in\n%s", want, home)
		}
	}
	if strings.Contains(home, "<script") || strings.Contains(home, "manifest") || strings.Contains(home, "tela-bar") {
		t.Errorf("a page without a program:\n%s", home)
	}
	if !strings.Contains(about, `<title>About · App</title>`) || !strings.Contains(about, `content="What it is."`) || strings.Index(about, "<base") > strings.Index(about, "href=\"icon") {
		t.Errorf("a route's page:\n%s", about)
	}

	h := Files(dir)
	for path, want := range map[string]struct {
		status int
		body   string
	}{"/": {200, "Home"}, "/about": {200, "About"}, "/about/": {200, "About"}, "/nope": {404, "Lost"}} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want.status || !strings.Contains(w.Body.String(), "<p>"+want.body) && !strings.Contains(w.Body.String(), "<h1>"+want.body) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	// Only the page of any address has a script, which looks for the folder.
	if lost := read(t, dir, "404.html"); strings.Count(lost, "<script") != 1 || !strings.Contains(lost, "404.html") {
		t.Errorf("the page of any address:\n%s", lost)
	}
	if _, err := (Site{Screens: []Screen{{Path: "/../x"}}}).Write(dir, nil, ""); err == nil {
		t.Error("a route out of the folder has no error")
	}
}

// TestFilesPages: the pages are compressed for who takes that, checked with
// their ETag, and whole for the rest.
func TestFilesPages(t *testing.T) {
	dir := t.TempDir()
	page := "<p>" + strings.Repeat("words of the page ", 500)
	for name, body := range map[string]string{"index.html": page, "404.html": page + "lost", "small/index.html": "<p>small"} {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	h := Files(dir)
	ask := func(method, path string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	tag := ask("GET", "/").Header().Get("ETag")
	if !strings.HasPrefix(tag, `W/"`) {
		t.Fatalf("the ETag is %q", tag)
	}
	for _, tt := range []struct {
		method, path string
		headers      []string
		status       int
		encoding     string
		body         string
	}{
		{"GET", "/", nil, 200, "", page},
		{"GET", "/", []string{"Accept-Encoding", "gzip, br"}, 200, "gzip", page},
		{"GET", "/", []string{"Accept-Encoding", "gzip;q=0"}, 200, "", page},
		{"GET", "/", []string{"Accept-Encoding", "gzip", "Range", "bytes=0-9"}, 200, "gzip", page},
		{"HEAD", "/", []string{"Accept-Encoding", "gzip"}, 200, "gzip", ""},
		{"GET", "/", []string{"Accept-Encoding", "gzip", "If-None-Match", tag}, 304, "", ""},
		{"GET", "/", []string{"If-None-Match", `W/"other"`}, 200, "", page},
		{"GET", "/small", []string{"Accept-Encoding", "gzip"}, 200, "", "<p>small"},
		{"GET", "/nope", []string{"Accept-Encoding", "gzip", "If-None-Match", "*"}, 404, "gzip", page + "lost"},
	} {
		w := ask(tt.method, tt.path, tt.headers...)
		got := w.Body.String()
		if w.Header().Get("Content-Encoding") == "gzip" && got != "" {
			if n := w.Header().Get("Content-Length"); n != strconv.Itoa(len(got)) {
				t.Errorf("%s %v: Content-Length %s of %d bytes", tt.path, tt.headers, n, len(got))
			}
			z, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			got = readAll(t, z)
		}
		if w.Code != tt.status || got != tt.body || tt.status != 304 && w.Header().Get("Content-Encoding") != tt.encoding || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s %s %v: %d %v, %d bytes", tt.method, tt.path, tt.headers, w.Code, w.Header(), len(got))
		}
	}
}

// TestWriteAhead: the pages of a program show their screen until it starts,
// and those of the other addresses none.
func TestWriteAhead(t *testing.T) {
	dir := t.TempDir()
	r, err := screens().Write(dir, []byte("wasm"), "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"404.html", "about/index.html", r.Program, r.Program + ".gz", "icon.svg", "index.html", "manifest.webmanifest", "tela.0123456789abcdee.png", "tela.0123456789abcdef.ttf", "tela.0123456789abcdef.ttf.gz"}
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	about, other := read(t, dir, "about", "index.html"), read(t, dir, "404.html")
	if !strings.Contains(about, `<div id="tela"><div id="tela-ahead"><p>About</p></div></div>`) || !strings.Contains(about, `("about");`) || !strings.Contains(about, r.Program) || strings.Contains(about, `id="tela-end"><b>`) {
		t.Errorf("a page with a screen:\n%s", about)
	}
	if !strings.Contains(other, "<canvas>") || strings.Contains(other, "Lost") || strings.Contains(other, `id="tela-ahead"`) {
		t.Errorf("the page of any address:\n%s", other)
	}
}

// tree are the files below dir, sorted.
func tree(t *testing.T, dir string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// TestShell: the server of an app has the pages around its screens, and they
// are the ones that a screen of its own would have.
func TestShell(t *testing.T) {
	s := Site{Title: "Tea & Co", Served: true, Routes: []string{"/", "/tea/:id"}, DevKey: "key", PageFonts: &webshell.Fonts{Last: []string{"x"}}, WasmExec: []byte("globalThis.Go = class {};")}
	read := func(p Program) (out webshell.Site) {
		t.Helper()
		b, err := s.Shell(p)
		if err == nil {
			err = json.Unmarshal(b, &out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	fill := func(page string) string {
		t.Helper()
		tpl, err := webshell.Parse(page)
		if err != nil {
			t.Fatal(err)
		}
		b, err := tpl.Fill(webshell.Screen{Head: "<title>Green tea</title>", Root: ` class="r"`, Body: "<p>hi</p>", Data: []byte("[]")})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	got := read(Program{Name: "app.0123456789ab.wasm"})
	if !slices.Equal(got.Routes, s.Routes) || got.DevKey != "key" || got.Fonts == nil || got.Fonts.Last[0] != "x" {
		t.Errorf("the server gets %+v", got)
	}
	page := fill(got.Program)
	for _, want := range []string{"<title>Green tea</title>", `<div id="tela"><div id="tela-ahead" class="r"><p>hi</p></div></div>`, "app.0123456789ab.wasm", `id="tela-data">[]</script>`} {
		if strings.Count(page, want) != 1 {
			t.Errorf("the page of the program has %d times %q:\n%s", strings.Count(page, want), want, page)
		}
	}
	if plain := fill(got.Plain); strings.Contains(plain, "wasm") || !strings.Contains(plain, `<body class="r"><p>hi</p>`) || strings.Contains(plain, "Tea &amp; Co") {
		t.Errorf("the page without a program is\n%s", plain)
	}

	// tela dev reloads both.
	got = read(Program{Name: "app-1.wasm", DevScript: "/-/dev.js"})
	for _, page := range []string{got.Program, got.Plain} {
		if !strings.Contains(page, `<script src="/-/dev.js"></script>`) {
			t.Errorf("a page in development is\n%s", page)
		}
	}
}
