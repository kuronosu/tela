package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/kuronosu/tela/cmd/tela/internal/term"
	"github.com/kuronosu/tela/internal/watch"
	"github.com/kuronosu/tela/internal/webdist"
)

// tela dev -web (ADR-350): the builds, the watcher and the keys are those of
// the desktop's dev loop; the window is a page. The server tells the pages
// of each build with server-sent events, and each page reloads itself with
// the state of its components (internal/webdist/dev.js). A page is a program
// of its own, so there is no child to hold and nothing to swap here.

// devWebPath is where the dev server's own paths are.
const devWebPath = "/-/tela/"

// webDev is the state of one tela dev -web.
type webDev struct {
	opts    devOptions
	goBin   string
	target  *devTarget
	builder builder
	host    builder // of the app's server, for this machine
	log     *devLog
	session string
	changed func([]listedPackage) // the dependencies after a good build
	server  *devServer
	siteDir string // what the server has of the built app
	key     string // for the sessions of the server

	// tried is closed after the first build, good or not. The calls of the app
	// that a page or a program makes before wait for it.
	tried    chan struct{}
	triedOne sync.Once

	mu      sync.Mutex
	serves  bool // the app has a server: its main calls web.Main
	site    webdist.Site
	siteErr error
	good    webBuild // the build the pages run; gen 0 for none
	size    int64
	since   time.Time // the save that good comes from
	keep    bool      // whether good keeps the state of the pages
	title   string    // of the problem
	problem string    // the output of the last build when it failed, or of the server when it ended
	pages   map[chan struct{}]bool
}

// devEvent is what a page is told: always everything.
type devEvent struct {
	Session string `json:"session"`
	Gen     int    `json:"gen"`
	Keep    bool   `json:"keep"`
	Title   string `json:"title"`
	Problem string `json:"problem"`
}

func (d *webDev) event() devEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return devEvent{d.session, d.good.gen, d.keep && !d.opts.NoState, d.title, d.problem}
}

// notify wakes the pages.
func (d *webDev) notify() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for c := range d.pages {
		select {
		case c <- struct{}{}:
		default: // it has not read the last one yet, and will read both
		}
	}
}

// devWebMain is devMain for -web.
func devWebMain(goBin string, opts devOptions, stdout, stderr io.Writer) (int, error) {
	target, err := resolveDevTarget(goBin, opts)
	if err != nil {
		return 1, err
	}
	tmp, _, err := newBuildDir()
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(tmp)
	b, err := newGoBuilder(goBin, target, tmp)
	if err != nil {
		return 1, err
	}
	temp := buildTempEnv(tmp, target.gotmpdir)
	b.env = append(b.env, temp...)
	h := *b // without the page's environment, its target and its experiments, nor its tags
	h.goflags = target.hostFlags
	h.outDir, h.env = filepath.Join(tmp, "server"), slices.Concat(goEnv(), hostPlatform(), temp)
	siteDir := filepath.Join(tmp, "site")
	for _, dir := range []string{h.outDir, siteDir} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return 1, err
		}
	}

	set := newWatchSet(tmp)
	d := &webDev{opts: opts, goBin: goBin, target: target, builder: b, session: rand.Text(),
		log: &devLog{w: stderr, verbose: opts.Verbose}, keep: true, pages: map[chan struct{}]bool{},
		host: &h, siteDir: siteDir, key: rand.Text() + rand.Text(), tried: make(chan struct{})}
	d.server = newDevServer(lockedWriter{d.log}, d.serverEnded)
	defer d.server.close()
	deps, err := listDepPackages(goBin, target)
	if err != nil {
		return 1, err
	}
	d.readSite(deps)
	if deps, err = d.withServer(deps); err != nil {
		return 1, err
	}
	set.setDeps(target.depSet(deps))
	w, err := watch.New(watch.Options{Filter: set.relevant, SkipDir: set.skipDir}, set.roots()...)
	if err != nil {
		return 1, err
	}
	defer w.Close()
	d.changed = func(deps []listedPackage) {
		set.setDeps(target.depSet(deps))
		w.SetRoots(set.roots())
	}

	l, err := listenWeb(opts.Addr)
	if err != nil {
		return 1, err
	}
	srv := &http.Server{Handler: d}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	defer srv.Close()

	keys := opts.keys
	if keys == nil {
		keys = make(chan rune)
	}
	if !opts.noTerminal && term.IsTerminal(os.Stdin.Fd()) {
		if st, err := term.Cbreak(os.Stdin.Fd()); err == nil {
			defer st.Restore()
			go readRunes(os.Stdin, keys)
		}
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	page := webURL(l)
	d.log.printf("%s (%s) at %s%s; r reloads, R with fresh state, q quits", target.pkg.ImportPath, target.describe(), page, watchDescription(w))
	if !opts.NoOpen {
		openPage(page, stdout)
	}
	return 0, d.loop(w, keys, sigs, served)
}

// readRunes sends the keys of r.
func readRunes(r io.Reader, keys chan<- rune) {
	b := make([]byte, 1)
	for {
		if _, err := r.Read(b); err != nil {
			return
		}
		keys <- rune(b[0])
	}
}

// loop builds on every change until a signal or q. One build runs at a time;
// a newer save cancels it.
func (d *webDev) loop(w *watch.Watcher, keys <-chan rune, sigs <-chan os.Signal, served <-chan error) error {
	type result struct {
		webBuild
		deps []listedPackage // nil when they could not be listed
	}
	results := make(chan result)
	var cancel context.CancelFunc
	gen, running := 0, false
	since, keep := time.Now(), true
	start := func() {
		if running {
			cancel() // its result starts the next build
			return
		}
		gen++
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		running = true
		g := gen
		go func() {
			listed := make(chan []listedPackage, 1)
			go func() {
				deps, err := listDepPackages(d.goBin, d.target)
				if err == nil {
					deps, err = d.withServer(deps)
				}
				if err != nil {
					deps = nil
				}
				listed <- deps
			}()
			res := d.build(ctx, g)
			results <- result{res, <-listed}
		}()
	}
	again := false
	stop := func() {
		if running {
			cancel()
			<-results
		}
	}
	start()
	for {
		select {
		case b, ok := <-w.Events():
			if !ok {
				return nil
			}
			d.log.verbosef("changed: %s", describeChange(b))
			if !running {
				since = b.First
			}
			again = running
			start()
		case err := <-w.Errors():
			d.log.printf("watch: %v", err)
		case k := <-keys:
			switch k {
			case 'r', 'R':
				since, again = time.Now(), running
				keep = k == 'r'
				start()
			case 'q', 3:
				stop()
				return nil
			}
		case res := <-results:
			cancel()
			running = false
			if again || res.isCancelled() {
				again = false
				res.remove()
				start()
				continue
			}
			if d.built(res.webBuild, res.deps, since, keep) {
				start() // main calls web.Main now, or no longer
				continue
			}
			keep = true
		case <-sigs:
			stop()
			return nil
		case err := <-served:
			stop()
			return err
		}
	}
}

// webBuild is a build of the program for the browser and, for an app with a
// server, of that one.
type webBuild struct {
	buildResult             // with the errors and the output of both
	server      buildResult // gen 0 without a server
}

func (b webBuild) remove() {
	b.buildResult.remove()
	b.server.remove()
}

// withServer adds to deps the packages of the app's server that are not in its
// program for the browser.
func (d *webDev) withServer(deps []listedPackage) ([]listedPackage, error) {
	d.mu.Lock()
	serves := d.serves
	d.mu.Unlock()
	if !serves {
		return deps, nil
	}
	t := *d.target
	t.env, t.goflags = hostPlatform(), t.hostFlags
	more, err := listDepPackages(d.goBin, &t)
	at := map[string]int{}
	for i, p := range deps {
		at[p.ImportPath] = i
	}
	for _, p := range more {
		if i, ok := at[p.ImportPath]; !ok {
			deps = append(deps, p)
		} else {
			deps[i].EmbedFiles = append(deps[i].EmbedFiles, p.EmbedFiles...)
		}
	}
	return deps, err
}

// build builds the program and the server at the same time.
func (d *webDev) build(ctx context.Context, gen int) webBuild {
	d.mu.Lock()
	serves := d.serves
	d.mu.Unlock()
	if !serves {
		return webBuild{buildResult: d.builder.build(ctx, gen)}
	}
	done := make(chan buildResult, 1)
	go func() { done <- d.host.build(ctx, gen) }()
	res := webBuild{buildResult: d.builder.build(ctx, gen)}
	res.server = <-done
	page, server := &res.buildResult, res.server
	page.end = maxTime(page.end, server.end)
	if server.output != "" && server.output != page.output { // code of both sides fails in both
		if page.output != "" {
			page.output += "\n\nThe server:\n"
		}
		page.output += server.output
	}
	if page.err == nil {
		page.err = server.err
	}
	return res
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// setProblem keeps what the pages show until the next good build.
func (d *webDev) setProblem(title, text string) {
	d.mu.Lock()
	d.title, d.problem = title, text
	d.mu.Unlock()
}

// serverEnded is of a server that ended by itself.
func (d *webDev) serverEnded(output string) {
	d.log.printf("the app's server stopped; save a change or press r to start it again")
	d.setProblem("The server stopped", serverError(output).Error())
	d.notify()
}

// lockedWriter is the terminal, between the lines of the log.
type lockedWriter struct{ log *devLog }

func (w lockedWriter) Write(b []byte) (int, error) {
	w.log.mu.Lock()
	defer w.log.mu.Unlock()
	return w.log.w.Write(b)
}

// built takes the result of a build, and the packages it is made of, to the
// pages. It reports whether another build is needed, since the app has a
// server now or no longer has it.
func (d *webDev) built(res webBuild, deps []listedPackage, since time.Time, keep bool) (again bool) {
	defer func() {
		if !again && d.tried != nil {
			d.triedOne.Do(func() { close(d.tried) })
		}
	}()
	defer d.notify()
	if res.err != nil {
		d.log.printf("build failed:\n%s", res.output)
		d.setProblem("Build failed", res.output)
		res.remove()
		return false
	}
	if res.output != "" {
		d.log.printf("%s", res.output)
	}
	st, err := os.Stat(res.exe)
	if err != nil {
		d.log.printf("%v", err)
		return false
	}
	if deps != nil {
		d.changed(deps)
		d.readSite(deps)
	}
	d.mu.Lock()
	site, serves := d.site, d.serves
	d.mu.Unlock()
	if serves != (res.server.gen > 0) {
		res.remove()
		d.server.close()
		return true
	}
	if serves {
		site.DevKey = d.key
		err := writeServed(d.siteDir, site, d.program(res.gen, st.Size()), d.opts.Addr)
		if err == nil {
			err = d.server.restart(res.server.exe, d.siteDir)
		}
		if err != nil {
			d.log.printf("the app's server did not start")
			d.setProblem("The server did not start", err.Error())
			res.remove()
			return false
		}
	}
	d.mu.Lock()
	old := d.good
	d.good, d.size, d.since, d.keep, d.title, d.problem = res, st.Size(), since, keep, "", ""
	pages := len(d.pages)
	d.mu.Unlock()
	old.remove()
	d.log.verbosef("built in %v (%s)", ms(res.end.Sub(res.start)), byteSize(st.Size()))
	if pages == 0 && old.gen > 0 {
		d.log.printf("built in %v; no page is open", ms(time.Since(since)))
	}
	return false
}

// program is what a page says of the build gen.
func (d *webDev) program(gen int, size int64) webdist.Program {
	p := webdist.Program{Size: size, DevScript: fmt.Sprintf("%sdev.js?gen=%d", devWebPath, gen)}
	if gen > 0 {
		p.Name = programName(gen)
	}
	return p
}

// readSite reads the page's title, icons and colors again.
func (d *webDev) readSite(pkgs []listedPackage) {
	t := &buildTarget{goos: "js", goarch: "wasm", pkg: d.target.pkg, goflags: d.target.goflags, deps: map[string]listedPackage{}}
	for _, p := range pkgs {
		if p.ImportPath == t.pkg.ImportPath {
			t.pkg = p
		}
		t.deps[p.ImportPath] = p
	}
	site, err := webSite(d.goBin, buildOptions{Pkg: d.opts.Pkg, Env: webEnv}, t, io.Discard)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		// What tela build will refuse is only a warning here.
		if d.siteErr == nil || d.siteErr.Error() != err.Error() {
			d.log.printf("warning: %v", err)
		}
		if site.Title == "" {
			site.Title = packageBaseName(t.pkg)
		}
		if site.WasmExec == nil {
			site.WasmExec = d.site.WasmExec
		}
	}
	d.site, d.siteErr, d.serves = site, err, t.serves && d.target.pkg.Name == "main" && len(d.target.overlay) == 0
}

// programName is the file name of the build gen.
func programName(gen int) string { return fmt.Sprintf("app-%d.wasm", gen) }

// ServeHTTP serves the page, its files, and the dev script's own paths. The
// pages of other origins are kept out: a site open in the same browser must
// not write to the terminal, nor read the app through a name of its own that
// resolves to this machine.
func (d *webDev) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !localHost(r, d.opts.Addr) {
		http.Error(w, "tela dev: open the address that it printed", http.StatusForbidden)
		return
	}
	if err := http.NewCrossOriginProtection().Check(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	noStore := func() { w.Header().Set("Cache-Control", "no-store") }
	if kind, ok := strings.CutPrefix(r.URL.Path, devWebPath); ok {
		noStore()
		d.serveDev(w, r, kind)
		return
	}
	d.mu.Lock()
	site, good, size, serves := d.site, d.good, d.size, d.serves
	d.mu.Unlock()
	name := path.Base(path.Clean("/" + r.URL.Path))
	send := func(typ string, data []byte) {
		noStore()
		w.Header().Set("Content-Type", typ)
		w.Write(data)
	}
	if path.Dir(path.Clean("/"+r.URL.Path)) == "/" {
		switch {
		case good.gen > 0 && name == programName(good.gen):
			noStore()
			w.Header().Set("Content-Type", "application/wasm")
			http.ServeFile(w, r, good.exe)
			return
		case name == webdist.ManifestName:
			send("application/manifest+json", site.Manifest())
			return
		}
		for _, i := range site.Icons {
			if name == i.Name {
				send(i.Type, i.Data)
				return
			}
		}
	}
	for _, f := range site.ProgramFiles() {
		if path.Clean("/"+r.URL.Path) == "/"+f.Name {
			send(f.Type, f.Data)
			return
		}
	}
	isPage := strings.Contains(r.Header.Get("Accept"), "text/html")
	if serves && good.gen == 0 && !isPage {
		select {
		case <-d.tried:
		case <-r.Context().Done():
			return
		}
		d.mu.Lock()
		good, size = d.good, d.size
		d.mu.Unlock()
		if good.gen == 0 {
			http.Error(w, "tela dev: the app does not build yet; see the terminal", http.StatusServiceUnavailable)
			return
		}
	}
	if serves && good.gen > 0 {
		// A page comes without its screen while there is no server.
		if d.server.running() || !isPage {
			d.server.proxy.ServeHTTP(w, r)
			return
		}
	}
	if path.Ext(name) != "" && name != webdist.PageName && !isPage {
		http.NotFound(w, r)
		return
	}
	page, err := site.Page(d.program(good.gen, size))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	send("text/html; charset=utf-8", page)
}

// maxPost bounds what a page sends.
const maxPost = 1 << 20

// serveDev answers the dev script.
func (d *webDev) serveDev(w http.ResponseWriter, r *http.Request, kind string) {
	switch kind {
	case "dev.js":
		// The build is the one of the page that asks, not the newest.
		gen, _ := strconv.Atoi(r.FormValue("gen"))
		js, err := webdist.DevScript(webdist.DevConfig{Session: d.session, Gen: gen, State: !d.opts.NoState})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(js)
	case "events":
		d.serveEvents(w, r)
	case "output":
		b, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPost))
		d.log.mu.Lock()
		fmt.Fprintln(d.log.w, strings.TrimRight(printable(string(b)), "\n"))
		d.log.mu.Unlock()
	case "report":
		var rep struct {
			Kept, Reset int
			Lines       []string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPost)).Decode(&rep) != nil {
			return
		}
		d.mu.Lock()
		took := time.Since(d.since)
		d.mu.Unlock()
		d.log.printf("reloaded in %v (state: %d kept, %d reset)", ms(took), rep.Kept, rep.Reset)
		for _, l := range rep.Lines {
			d.log.verbosef("%s", printable(l))
		}
	default:
		http.NotFound(w, r)
	}
}

// serveEvents sends the state of the session to a page, now and on every
// change.
func (d *webDev) serveEvents(w http.ResponseWriter, r *http.Request) {
	c := make(chan struct{}, 1)
	d.mu.Lock()
	d.pages[c] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.pages, c)
		d.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	for {
		b, _ := json.Marshal(d.event()) // strings and numbers: no error
		if _, err := fmt.Fprintf(w, "retry: 500\ndata: %s\n\n", b); err != nil || out.Flush() != nil {
			return
		}
		select {
		case <-c:
		case <-r.Context().Done():
			return
		}
	}
}

// printable drops the control characters of a page's text, which could move
// the terminal's cursor.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}
