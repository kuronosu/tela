package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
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
	log     *devLog
	session string
	changed func([]listedPackage) // the dependencies after a good build

	mu      sync.Mutex
	site    webdist.Site
	siteErr error
	good    buildResult // the build the pages run; gen 0 for none
	size    int64
	since   time.Time // the save that good comes from
	keep    bool      // whether good keeps the state of the pages
	problem string    // the output of the last build, when it failed
	pages   map[chan struct{}]bool
}

// devEvent is what a page is told: always everything.
type devEvent struct {
	Session string `json:"session"`
	Gen     int    `json:"gen"`
	Keep    bool   `json:"keep"`
	Problem string `json:"problem"`
}

func (d *webDev) event() devEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	return devEvent{d.session, d.good.gen, d.keep && !d.opts.NoState, d.problem}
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
	b.env = append(b.env, buildTempEnv(tmp, target.gotmpdir)...)

	set := newWatchSet(tmp)
	d := &webDev{opts: opts, goBin: goBin, target: target, builder: b, session: rand.Text(),
		log: &devLog{w: stderr, verbose: opts.Verbose}, keep: true, pages: map[chan struct{}]bool{}}
	deps, err := listDepPackages(goBin, target)
	if err != nil {
		return 1, err
	}
	set.setDeps(target.depSet(deps))
	d.readSite(deps)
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
		buildResult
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
				deps, _ := listDepPackages(d.goBin, d.target)
				listed <- deps
			}()
			res := d.builder.build(ctx, g)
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
			d.built(res.buildResult, res.deps, since, keep)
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

// built takes the result of a build, and the packages it is made of, to the
// pages.
func (d *webDev) built(res buildResult, deps []listedPackage, since time.Time, keep bool) {
	defer d.notify()
	if res.err != nil {
		d.log.printf("build failed:\n%s", res.output)
		d.mu.Lock()
		d.problem = res.output
		d.mu.Unlock()
		return
	}
	if res.output != "" {
		d.log.printf("%s", res.output)
	}
	st, err := os.Stat(res.exe)
	if err != nil {
		d.log.printf("%v", err)
		return
	}
	if deps != nil {
		d.changed(deps)
		d.readSite(deps)
	}
	d.mu.Lock()
	old := d.good
	d.good, d.size, d.since, d.keep, d.problem = res, st.Size(), since, keep, ""
	pages := len(d.pages)
	d.mu.Unlock()
	old.remove()
	d.log.verbosef("built in %v (%s)", ms(res.end.Sub(res.start)), byteSize(st.Size()))
	if pages == 0 && old.gen > 0 {
		d.log.printf("built in %v; no page is open", ms(time.Since(since)))
	}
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
	d.site, d.siteErr = site, err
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
	w.Header().Set("Cache-Control", "no-store")
	if kind, ok := strings.CutPrefix(r.URL.Path, devWebPath); ok {
		d.serveDev(w, r, kind)
		return
	}
	d.mu.Lock()
	site, good, size := d.site, d.good, d.size
	d.mu.Unlock()
	name := path.Base(path.Clean("/" + r.URL.Path))
	send := func(typ string, data []byte) {
		w.Header().Set("Content-Type", typ)
		w.Write(data)
	}
	if path.Dir(path.Clean("/"+r.URL.Path)) == "/" {
		switch {
		case good.gen > 0 && name == programName(good.gen):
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
	for _, f := range site.FontFiles() {
		if path.Clean("/"+r.URL.Path) == "/"+f.Name {
			send(f.Type, f.Data)
			return
		}
	}
	if path.Ext(name) != "" && name != webdist.PageName && !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.NotFound(w, r)
		return
	}
	p := webdist.Program{Size: size, DevScript: fmt.Sprintf("%sdev.js?gen=%d", devWebPath, good.gen)}
	if good.gen > 0 {
		p.Name = programName(good.gen)
	}
	page, err := site.Page(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	send("text/html; charset=utf-8", page)
}

// localHost reports whether the request names this machine, or the host of
// -addr: an address of any other name is another site's.
func localHost(r *http.Request, addr string) bool {
	local := func(hostport string) bool {
		u := url.URL{Host: hostport}
		ip := net.ParseIP(u.Hostname())
		return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	}
	// Any other -addr serves to a network on purpose.
	return addr != "" && !local(addr) || local(r.Host)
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
