package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/appicon"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/webdist"
)

// The web target (ADR-350): GOOS=js GOARCH=wasm, or -web, which is shorter.
// The output is a site, a folder of files that any host serves
// (internal/webdist); the page's title, description, icons and colors are
// read from the package's tela.App as a bundle's are (ADR-294).

// webEnv is the target of -web.
var webEnv = []string{"GOOS=js", "GOARCH=wasm"}

// simdEnv is the environment that turns the vector instructions of
// WebAssembly on for a build (ADR-356): Go has them behind an experiment, and
// the rasterizer's code for them is written for Go 1.27 only, whose name for
// it another version may refuse. gotool and experiments are the GOVERSION and
// GOEXPERIMENT of go env; a user's "nosimd" there builds without them.
func simdEnv(gotool, experiments string) []string {
	if gotool != "go1.27" && !strings.HasPrefix(gotool, "go1.27.") && !strings.HasPrefix(gotool, "go1.27-") {
		return nil
	}
	for e := range strings.SplitSeq(experiments, ",") {
		if e = strings.TrimSpace(e); e == "simd" || e == "nosimd" || e == "none" {
			return nil
		}
	}
	return []string{"GOEXPERIMENT=" + strings.TrimPrefix(experiments+",simd", ",")}
}

// codecsTag is the build tag that puts the video decoders of Tela that an app
// imports in a program for the browser (ADR-422).
const codecsTag = "telacodecs"

var errCodecs = errors.New("-codecs is about the video decoders of a web app, and other programs have those that they import; add -web")

// codecTags are the build tags of a program with them: tags, or without any
// those of goflags, which a -tags on the command line replaces, and codecsTag.
func codecTags(tags, goflags string) string {
	user := tagsValue(tags)
	if tags == "" {
		user = goflagsTags(goflags)
	}
	if !slices.Contains(user, codecsTag) {
		user = append(user, codecsTag)
	}
	return strings.Join(user, ",")
}

// webLdflags are the linker flags of a program for the web, before the
// user's: without the symbol table and DWARF, which only a download pays
// for (a panic keeps its file:line).
func webLdflags(opts buildOptions, goflags string) string {
	flags := linkerFlags(opts, goflags, false)
	if flags == "" && hasGoFlag(goflags, "ldflags") {
		return "" // GOFLAGS applies
	}
	return strings.TrimSpace("-s -w " + flags)
}

// findBrotli is exec.LookPath; tests replace it, since the best quality takes
// most of a minute.
var findBrotli = exec.LookPath

// checkWebFlags refuses the flags of tela build that say nothing about a
// site.
func checkWebFlags(opts buildOptions) error {
	switch {
	case opts.Console:
		return errors.New("-console is for Windows programs; a web app prints to the browser's console")
	case opts.ID != "":
		return errors.New("-id is for a macOS bundle; a web app is known by its address")
	}
	return nil
}

// audioDriver is in every program for a browser that plays or captures sound.
const audioDriver = telaModule + "/internal/audio/device/webaudio"

// webSite reads what the page says about the app.
func webSite(goBin string, opts buildOptions, t *buildTarget, log io.Writer) (webdist.Site, error) {
	src, err := readAppSource(t.pkg, t.deps)
	if err != nil {
		return webdist.Site{}, err
	}
	_, asks := t.deps[webImportPath]
	_, sounds := t.deps[audioDriver]
	t.serves = src.Serves
	s := webdist.Site{Title: opts.Name, Description: strings.TrimSpace(src.Description), Scheme: strings.ToLower(src.Scheme), Served: asks, Audio: sounds}
	from := "-name"
	if s.Title == "" {
		if src.TitleErr != nil {
			return s, fmt.Errorf("%v\npass the title with -name instead: tela build -web -name \"My App\" %s", src.TitleErr, opts.Pkg)
		}
		from, s.Title = "App.Title", strings.TrimSpace(src.Title)
	}
	if s.Title == "" {
		from, s.Title = "the package name", packageBaseName(t.pkg)
	}
	if err := src.Errs["Description"]; err != nil {
		return s, fmt.Errorf("%v\nmake it a constant: the page's description is written from it", err)
	}
	if !src.Themed {
		s.Light, s.Dark = windowColors(src.RootClass)
	}
	if opts.Verbose {
		fmt.Fprintf(log, "title %q (from %s)\n", s.Title, from)
		if s.Light == "" {
			fmt.Fprintln(log, "the page is the browser's white or black until the first frame: give the App a RootClass with a background for its color")
		} else {
			fmt.Fprintf(log, "background %s, dark %s (from App.RootClass)\n", s.Light, s.Dark)
		}
	}
	if s.Icons, err = webIcons(opts, t, log); err != nil {
		return s, err
	}
	// The toolchain that builds the program: go.mod may choose another one
	// than the go command's own.
	cmd := exec.Command(goBin, "env", "GOROOT")
	cmd.Env = opts.env()
	root, err := cmd.Output()
	if err != nil {
		return s, fmt.Errorf("go env GOROOT: %v", err)
	}
	if s.WasmExec, err = webdist.WasmExec(strings.TrimSpace(string(root))); err != nil {
		return s, err
	}
	err = webFonts(&s, t)
	return s, err
}

// webIcons are the icon source, when it is an SVG, and the PNG sizes that
// browsers ask of an installed app.
func webIcons(opts buildOptions, t *buildTarget, log io.Writer) ([]webdist.Icon, error) {
	path := opts.Icon
	if path == "" {
		path = appicon.Find(t.pkg.Dir)
	}
	if path == "" {
		if opts.Verbose {
			fmt.Fprintf(log, "no icon: put an icon.svg or an icon.png (512 px or more) in %s, or pass -icon\n", t.pkg.Dir)
		}
		return nil, nil
	}
	src, err := appicon.Load(path)
	if err != nil {
		return nil, err
	}
	if opts.Verbose {
		fmt.Fprintf(log, "icon %s\n", path)
	}
	var icons []webdist.Icon
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		icons = append(icons, webdist.Icon{Name: "icon.svg", Type: "image/svg+xml", Data: data})
	}
	for _, size := range []int{192, 512} {
		data, err := src.PNG(size)
		if err != nil {
			return nil, err
		}
		icons = append(icons, webdist.Icon{Name: fmt.Sprintf("icon-%d.png", size), Type: "image/png", Size: size, Data: data})
	}
	return icons, nil
}

// windowColors are the colors behind the app in light and dark: what
// core's CanvasColor gives for the root's classes. Both are empty when the
// classes set no opaque background, since then the app's own elements cover
// the window with colors this cannot know.
func windowColors(rootClass string) (light, dark string) {
	classes := []*style.Classes{style.Compile(rootClass)}
	hex := func(dark bool) string {
		c := style.Compute(&style.Context{Viewport: gfx.Size{W: 1280, H: 800}, Dark: dark},
			style.Input{Kind: style.KindRoot, Classes: classes}).BackgroundColor.Clamp()
		if c.A < 1 {
			return ""
		}
		b := func(v float32) int { return int(v*255 + 0.5) }
		return fmt.Sprintf("#%02x%02x%02x", b(c.R), b(c.G), b(c.B))
	}
	light, dark = hex(false), hex(true)
	if light == "" || dark == "" {
		return "", ""
	}
	return light, dark
}

// sitePath is where tela build writes a site: out, or <package>-web in the
// current folder.
func sitePath(out string, t *buildTarget) (string, error) {
	if out == "" {
		out = packageBaseName(t.pkg) + "-web"
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		return "", fmt.Errorf("%s exists and is not a folder; remove it or choose another -o", abs)
	}
	return abs, nil
}

// buildWasm builds the program of a site and returns its bytes.
func buildWasm(goBin string, opts buildOptions, stderr io.Writer) ([]byte, error) {
	dir, err := os.MkdirTemp("", "tela-web-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	exe := filepath.Join(dir, "app.wasm")
	if err := goBuild(goBin, opts, exe, stderr); err != nil {
		return nil, err
	}
	return os.ReadFile(exe)
}

// buildSiteFast writes the site for tela run: a debug build, which serves
// from this machine, without compressed copies.
func buildSiteFast(goBin string, opts buildOptions, site webdist.Site, dir string, stderr io.Writer) error {
	name := "app.wasm"
	exe := filepath.Join(dir, name)
	if err := goBuild(goBin, opts, exe, stderr); err != nil {
		return err
	}
	st, err := os.Stat(exe)
	if err != nil {
		return err
	}
	page, err := site.Page(webdist.Program{Name: name, Size: st.Size()})
	if err != nil {
		return err
	}
	files := map[string][]byte{webdist.PageName: page, webdist.ManifestName: site.Manifest()}
	for _, i := range site.Icons {
		files[i.Name] = i.Data
	}
	for _, f := range site.ProgramFiles() {
		files[f.Name] = f.Data
	}
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// buildSite writes the site of t into dir. For an app whose server makes its
// pages it has none.
func buildSite(goBin string, opts buildOptions, t *buildTarget, site webdist.Site, dir string, stderr io.Writer) error {
	if t.serves && !opts.Static.set {
		opts.Static = optBool{set: true} // the server says which page needs the program
	}
	static, err := addPages(&site, opts, t.serves, stderr)
	if err != nil {
		return err
	}
	if opts.Static.on {
		site.Served = false
	}
	if t.serves && !static {
		site.Screens, site.Files = nil, nil
	}
	site.Offline, site.NoOffline = opts.Offline.on, opts.Offline.set && !opts.Offline.on
	if static {
		if opts.Size {
			return errors.New("-size lists the packages of the program, and this site has none (-static=false adds it)")
		}
		brotli, _ := findBrotli("brotli")
		r, err := site.Write(dir, nil, brotli)
		if err == nil {
			fmt.Fprint(stderr, sizeReport(r))
		}
		return err
	}
	site.NoFiles = !usesFiles(t)
	opts.Trimpath = true
	opts.Ldflags = webLdflags(opts, t.goflags)
	wasm, err := buildWasm(goBin, opts, stderr)
	if err != nil {
		return err
	}
	brotli, err := findBrotli("brotli")
	if err != nil {
		fmt.Fprintln(stderr, "tela build: brotli is not installed, so the program is compressed with gzip only (about a quarter larger); install it (https://github.com/google/brotli) and build again")
	}
	slow := time.AfterFunc(2*time.Second, func() {
		fmt.Fprintln(stderr, "tela build: compressing the program, which can take a minute (an unchanged program is not compressed again)")
	})
	r, err := site.Write(dir, wasm, brotli)
	slow.Stop()
	if err != nil {
		return err
	}
	fmt.Fprint(stderr, sizeReport(r))
	if from := importers(t, "net/http"); len(from) > 0 {
		fmt.Fprintf(stderr, "net/http is in the program, about 1.8 MB compressed; it comes from %s\n", strings.Join(from, ", "))
	}
	if opts.Size {
		return packageReport(goBin, opts, t, stderr)
	}
	return nil
}

// importers are the packages of the program that import path, other than the
// standard library's, sorted.
func importers(t *buildTarget, path string) []string {
	var out []string
	add := func(p listedPackage) {
		if !p.Standard && slices.Contains(p.Imports, path) {
			out = append(out, p.ImportPath)
		}
	}
	add(t.pkg)
	for _, p := range t.deps {
		add(p)
	}
	slices.Sort(out)
	return out
}

// usesFiles reports whether the app may open files: one of its packages, or
// of the modules it brings, imports os or a package of Tela's that keeps or
// opens files. What Tela's own packages import does not count: they open
// only what those have, and answer an error without files.
func usesFiles(t *buildTarget) bool {
	seen := map[string]bool{}
	var walk func(p listedPackage)
	walk = func(p listedPackage) {
		for _, path := range p.Imports {
			if d, ok := t.deps[path]; ok && !d.Standard && !seen[path] {
				seen[path] = true
				walk(d)
			}
		}
	}
	for _, name := range []string{"", "/h", "/aria", "/i18n", "/kit", "/router"} {
		if p, ok := t.deps[telaModule+name]; ok {
			seen[p.ImportPath] = true
			walk(p)
		}
	}
	opens := func(p listedPackage) bool {
		return slices.ContainsFunc(p.Imports, func(path string) bool {
			switch strings.TrimPrefix(path, telaModule) {
			case "os", "io/ioutil", "/desktop", "/audio", "/video", "/update", "/oauth":
				return true
			}
			return false
		})
	}
	if opens(t.pkg) {
		return true
	}
	for path, p := range t.deps {
		if !p.Standard && !seen[path] && opens(p) {
			return true
		}
	}
	return false
}

// sizeRowsOfPages is how many pages and files sizeReport lists.
const sizeRowsOfPages = 12

// sizeReport is the table of what a visitor downloads: the program, and the
// pages, of which one visit takes one, with the files that they refer to.
func sizeReport(r webdist.Report) string {
	var b strings.Builder
	size := func(n int64) string {
		if n == 0 {
			return "-"
		}
		return byteSize(n)
	}
	row := func(name string, raw, gz, br string) { fmt.Fprintf(&b, "%-28s %10s %10s %10s\n", name, raw, gz, br) }
	row("", "raw", "gzip", "brotli")
	if r.Program != "" {
		row(r.Program, size(r.Raw), size(r.Gzip), size(r.Brotli))
	}
	for i, f := range slices.Concat(r.Pages, r.Files) {
		if i == sizeRowsOfPages {
			fmt.Fprintf(&b, "and %d files more\n", len(r.Pages)+len(r.Files)-i)
			break
		}
		row(f.Name, size(f.Raw), size(f.Gzip), size(f.Brotli))
	}
	return b.String()
}

// byteSize formats a size with decimal units, as browsers show downloads.
func byteSize(n int64) string {
	switch {
	case n >= 1e6:
		return fmt.Sprintf("%.2f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1f kB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

// sizeRows is how many packages -size lists.
const sizeRows = 25

// packageReport prints the packages that take the most code (-size). The
// program is linked once more with its function names, which the site does
// not carry.
func packageReport(goBin string, opts buildOptions, t *buildTarget, w io.Writer) error {
	opts.Ldflags += " -s=false"
	wasm, err := buildWasm(goBin, opts, w)
	if err != nil {
		return err
	}
	s, err := webdist.Sizes(wasm, slices.Collect(maps.Keys(t.deps)))
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "\nin the program: %s of code, %s of data (type information, tables, embedded files)\n", byteSize(s.Code), byteSize(s.Data))
	fmt.Fprintf(w, "%-60s %10s\n", "code by package", "raw")
	top := s.Packages[:min(sizeRows, len(s.Packages))]
	left := s.Code
	for _, p := range top {
		fmt.Fprintf(w, "%-60s %10s\n", cmp.Or(p.Path, "(the compiler's own)"), byteSize(p.Code))
		left -= p.Code
	}
	if n := len(s.Packages) - len(top); n > 0 {
		fmt.Fprintf(w, "%-60s %10s\n", fmt.Sprintf("%d more", n), byteSize(left))
	}
	return nil
}
