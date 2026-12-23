package webdist

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	files := len(Gzip(stripJS(filesJS)))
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
	s := Site{Title: "App", FirstFont: "fonts/inter.0123456789ab.ttf", Fonts: []Font{
		{"Inter", "fonts/inter.0123456789ab.ttf", []byte("inter")}, {"", "fonts/Mine.ttf", []byte("mine")},
	}}
	if err := os.MkdirAll(filepath.Join(dir, "fonts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"inter.ba9876543210.ttf", "inter.ba9876543210.ttf.gz", "Other.ttf"} {
		if err := os.WriteFile(filepath.Join(dir, "fonts", old), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Write(dir, []byte("program"), "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Font != s.FirstFont || r.FontRaw != 5 || r.FontGzip == 0 {
		t.Errorf("the report has %+v", r)
	}
	want := []string{"Mine.ttf", "Mine.ttf.gz", "Other.ttf", "inter.0123456789ab.ttf", "inter.0123456789ab.ttf.gz"}
	if got := names(t, filepath.Join(dir, "fonts")); !slices.Equal(got, want) {
		t.Errorf("fonts %v, want %v", got, want)
	}
	page, err := os.ReadFile(filepath.Join(dir, PageName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"font":"fonts/inter.0123456789ab.ttf"`, `"fonts":{"":["fonts/Mine.ttf"],"Inter":["fonts/inter.0123456789ab.ttf"]}`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page has no %s", want)
		}
	}
	for path, cache := range map[string]string{"/fonts/inter.0123456789ab.ttf": "immutable", "/fonts/Mine.ttf": "no-cache"} {
		w := httptest.NewRecorder()
		Files(dir).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if h := w.Result().Header; h.Get("Content-Type") != "font/ttf" || !strings.Contains(h.Get("Cache-Control"), cache) {
			t.Errorf("%s: %v", path, h)
		}
	}
	for _, f := range Fonts() {
		if !fontFile.MatchString(filepath.Base(f.Name)) {
			t.Errorf("%s is not a name that a later build replaces", f.Name)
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
