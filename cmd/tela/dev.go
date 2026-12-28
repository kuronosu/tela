package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/kuronosu/tela/cmd/tela/internal/term"
	"github.com/kuronosu/tela/internal/platform/auto"
	"github.com/kuronosu/tela/internal/platform/remote"
	"github.com/kuronosu/tela/internal/watch"
)

func init() {
	// tela dev runs a platform event loop, which must stay on the main OS
	// thread (Cocoa requires it, Win32 requires the thread that created
	// the windows), like tela.Run does. Harmless for the other commands.
	runtime.LockOSThread()
}

const devUsage = `Usage:

	tela dev [--size WxH] [--scale N] [--dark] [--preview NAME] [--no-state] [--devtools] [--debug] [-codecs] [-v] [pkg [args...]]
	tela dev -web [-addr host:port] [-no-open] [-codecs] [--preview NAME] [--no-state] [-v] [pkg]
	tela dev -android [-device SERIAL] [-id ID] [--no-state] [-v] [pkg]
	tela dev -ios -key FILE [-profile FILE] [-device NAME] [-id ID] [--no-state] [-v] [pkg]

Runs a package's app in a window that never closes, rebuilds it in the
background when its sources change and swaps the running process for the
new build, keeping the state of its components. Go cannot replace
code in a running process, so the app runs as a child of tela dev, which
owns the window; each build is a new child that takes over the window
without a visible close and reopen. The window is a native one: Wayland or
X11 on Linux, Win32 on Windows, Cocoa on macOS (TELA_BACKEND chooses, as
for apps). With -android or -ios, experimental, the app runs on a phone (below).

<pkg> is a package path or a relative directory; it defaults to ".". A
package main is built as is. Any other package, or a package with
--preview, gets a generated main that runs its screen, as tela snapshot
renders it: func Preview(), a Previews variable or the Root of a
package-level var App (whose Width, Height, RootClass, ColorScheme and the
rest apply to the window).

What follows the package goes to the app as its arguments (os.Args), at every
reload too; put -- before those that start with a dash, which are flags of
tela dev otherwise: tela dev ./cmd/notes -- -file a.txt

The app is rebuilt when any non-test .go file of its module changes, or
go.mod, go.sum, a file the module's packages embed, or a file under a
directory the app registered with tela.Assets(os.DirFS(...)). Builds use
-tags teladev (the dev-loop runtime) with CGO_ENABLED=0; release builds are
unaffected. A save during a build restarts it. To build faster, dev builds
also skip the version-control stamp (-buildvcs=false), the symbol table and
the DWARF debug information (-ldflags=-s -w: panics keep their file:line,
but a debugger cannot attach) and inlining in the package built
(-gcflags=-l); a -buildvcs, -ldflags or -gcflags set in GOFLAGS is used
instead.

With --debug, builds can be debugged instead: they keep the DWARF debug
information and the symbol table, and no package is optimized or inlined
(-gcflags=all=-N -l), so the first build takes longer. Each reload is a
new process, so every start of a build prints its process ID and the
command that attaches Delve to it (dlv attach <pid>); attach again after
each reload. On Linux, attaching to a process that is not the debugger's
child needs ptrace permission (kernel.yama.ptrace_scope set to 0, or
sudo dlv attach). While the debugger holds the app at a breakpoint the window
does not update, and a reload in the meantime starts without the state.

While it runs, tela dev serves a DevTools socket that tools
attach to: it lists the windows and the elements of the running app, its
frame profiles and logs, and injects input into its windows. Its address is
in <user cache>/tela/dev/<pid>.json; -v prints it. tela devtools opens a
DevTools window on it, and --devtools starts that window beside the app.

Before a swap the input is held; it reaches the new build once it shows its
first frame. A build error, or a crash of the app, is printed here and the
window keeps the last good frame; the next good build takes over.

On Windows, Microsoft Defender scans each new build on its first run, which
can make every reload about twice as slow. When the build of a reload takes
more than 400ms to start, tela dev prints once the directories to exclude
from real-time scanning (its build directory, tela-dev in the temporary
directory, and the Go build cache, go env GOCACHE) and the
PowerShell command to run as administrator (Add-MpPreference
-ExclusionPath ...). It never changes the settings itself.

With -web the app runs in the browser instead of a window: tela dev serves
its page on this machine, prints the address, and opens it when its output
is a terminal. A good build reloads every open page, which carries the
state of its components over in the tab's session storage; a build error or
a crash is a panel over the page. What the program prints comes to this
terminal too. Reloading the page by hand starts the app fresh. The flags
about the window (--size, --scale, --dark, --devtools, --debug) do not
apply: the browser's developer tools have them.

An app that has a server, one whose main calls web.Main, runs with it: a
change rebuilds both sides at once and then starts the server again. Requests
wait for it meanwhile and sessions go on, but what the server only had in its
memory is gone. A server that fails or ends is a panel over the page.

With -android or -ios (experimental) a package main runs on the phone that is
connected by cable, or the Android emulator: each build is signed and installed
over the one before, as tela run does, and takes the state of its components.
Android opens it; on an iPhone the user does, each time. What the app prints
comes to this terminal. A build error is shown over the app too, and a panic
when the app opens again, which Android does by itself. The app keeps its state
when a build is ready and each time that it leaves the screen; one that the user
closes and opens again starts afresh. See tela help run for what a phone needs.
The flags about the window, --preview, --devtools and --debug do not apply.

Flags:

	--size WxH     the window's logical size (default: the app's)
	--scale N      render at scale N instead of the display's
	--dark         the app sees the system in dark mode (App.ColorScheme
	               still wins)
	--preview NAME run the preview NAME of the package's Previews
	--no-state     do not keep state across reloads
	--devtools     open the DevTools window (tela devtools) beside the app
	--debug        build for a debugger (DWARF, no optimizations or
	               inlining) and print each build's process ID and the
	               dlv attach command
	-v             print the timing of every step of a reload, and every
	               hook slot a reload could not keep, with the reason
	-web           run the app in the browser
	-addr h:p      with -web, the address to serve at, such as :8080 for
	               every network of this machine (default: localhost and the
	               first free port from 8080)
	-no-open       with -web, only print the address
	-android       run the app on an Android phone (-ios: on an iPhone); -device,
	               -id, -key, -profile and -sign-cmd are those of tela run
	-codecs        Tela's own video decoders in the program too (see "tela help
	               build")

Keys (when standard input is a terminal):

	r   rebuild and reload, keeping state
	R   rebuild and reload with fresh state
	q   quit (so does closing the window, or Ctrl+C)
`

// devOptions are the arguments of tela dev.
type devOptions struct {
	Pkg     string
	Args    []string // of the app
	W, H    float64  // --size, when SizeSet
	SizeSet bool
	Scale   float64 // --scale; 0 means the window's
	Dark    bool
	Preview string
	NoState bool
	// DevTools starts tela devtools beside the app.
	DevTools bool
	// Debug builds for a debugger (ADR-310).
	Debug   bool
	Verbose bool
	// Web runs the app in the browser, served at Addr (dev_web.go), and
	// NoOpen leaves opening the page to the person.
	Web    bool
	Addr   string
	NoOpen bool
	// Phone are the flags about a phone, with Android or IOS set for one
	// (dev_phone.go).
	Phone buildOptions
	// Codecs is that of tela build.
	Codecs bool

	noTerminal bool      // tests: leave standard input alone
	keys       chan rune // tests of -web: the keys, in place of the terminal's
}

// parseDevArgs parses the arguments of tela dev. Flags and the package may
// come in any order; the package defaults to ".". What follows the package, and
// all that follows "--", goes to the app.
func parseDevArgs(args []string) (devOptions, error) {
	var o devOptions
	var size string
	fs := flag.NewFlagSet("tela dev", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&size, "size", "", "")
	fs.Float64Var(&o.Scale, "scale", 0, "")
	fs.BoolVar(&o.Dark, "dark", false, "")
	fs.StringVar(&o.Preview, "preview", "", "")
	fs.BoolVar(&o.NoState, "no-state", false, "")
	fs.BoolVar(&o.DevTools, "devtools", false, "")
	fs.BoolVar(&o.Debug, "debug", false, "")
	fs.BoolVar(&o.Verbose, "v", false, "")
	fs.BoolVar(&o.Verbose, "verbose", false, "")
	fs.BoolVar(&o.Web, "web", false, "")
	fs.BoolVar(&o.Codecs, "codecs", false, "")
	registerServe(fs, &o.Addr, &o.NoOpen)
	o.Phone.registerPhone(fs)
	fs.StringVar(&o.Phone.Device, "device", "", "")
	fs.StringVar(&o.Phone.ID, "id", "", "")
	var rest []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, rest = args[:i], args[i+1:]
	}
	pos, err := parsePositionals("dev", fs, args)
	if err != nil {
		return o, err
	}
	o.Pkg = "."
	if len(pos) > 0 {
		o.Pkg, o.Args = pos[0], pos[1:]
	}
	if o.Args = append(o.Args, rest...); len(o.Args) == 0 {
		o.Args = nil
	}
	phone := o.Phone.Android || o.Phone.IOS
	if !phone && o.Phone.ID != "" {
		return o, errors.New("-id is the ID of a phone's app; add -android or -ios")
	}
	if phone || o.Phone.Key != "" || o.Phone.Profile != "" || o.Phone.Device != "" || len(o.Phone.SignCmd) > 0 {
		o.Phone.Pkg, o.Phone.Args, o.Phone.Web, o.Phone.Addr, o.Phone.NoOpen, o.Phone.Verbose = o.Pkg, o.Args, o.Web, o.Addr, o.NoOpen, false
		o.Phone.Codecs = o.Codecs
		if err := o.Phone.validate("dev"); err != nil {
			return o, err
		}
	} else if err := checkServe(o.Web, o.Addr, o.NoOpen); err != nil {
		return o, err
	}
	if phone {
		if o.Preview != "" {
			return o, errors.New("--preview does not apply to a phone, which runs a package main; run tela dev --preview without -android or -ios")
		}
		for _, f := range []struct {
			set  bool
			name string
			why  string
		}{
			{size != "", "--size", "the app has the size of the phone's screen"},
			{o.Scale != 0, "--scale", "the app has the scale of the phone's screen"},
			{o.Dark, "--dark", "the phone's settings have its dark mode"},
			{o.DevTools, "--devtools", "it attaches to the window of a desktop session; run tela dev without -android or -ios for it"},
			{o.Debug, "--debug", "tela dev starts no debugger on a phone; run tela dev --debug without -android or -ios"},
		} {
			if f.set {
				return o, fmt.Errorf("%s does not apply to a phone: %s", f.name, f.why)
			}
		}
	}
	if o.Web {
		if len(o.Args) > 0 {
			return o, fmt.Errorf("%s: a page has no arguments, and the server's settings come from the environment; run tela dev without -web for a window with arguments", strings.Join(o.Args, " "))
		}
		for _, f := range []struct {
			set  bool
			name string
			why  string
		}{
			{size != "", "--size", "the page has the size of the browser's window; the browser's device toolbar changes it"},
			{o.Scale != 0, "--scale", "the page has the browser's zoom and scale"},
			{o.Dark, "--dark", "the browser's developer tools emulate a color scheme (Rendering, prefers-color-scheme)"},
			{o.DevTools, "--devtools", "it attaches to the window of a desktop session; run tela dev without -web for it"},
			{o.Debug, "--debug", "no debugger attaches to a program in a browser; run tela dev --debug without -web"},
		} {
			if f.set {
				return o, fmt.Errorf("%s does not apply to -web: %s", f.name, f.why)
			}
		}
	}
	if size != "" {
		w, h, err := parseSize(size)
		if err != nil {
			return o, err
		}
		o.W, o.H, o.SizeSet = w, h, true
	}
	if o.Scale != 0 && (!(o.Scale > 0) || math.IsInf(o.Scale, 0) || o.Scale > 64) {
		return o, fmt.Errorf("invalid --scale %v: use a number > 0 and <= 64, for example 1, 2 or 1.25", o.Scale)
	}
	if o.SizeSet && o.Scale > 0 {
		px, py := physicalSide(o.W, o.Scale), physicalSide(o.H, o.Scale)
		if px > maxPhysicalSide || py > maxPhysicalSide || px*py > maxPhysicalPix {
			return o, fmt.Errorf("a %gx%g window at scale %g is %dx%d pixels, which is too large; lower --size or --scale", o.W, o.H, o.Scale, px, py)
		}
	}
	return o, nil
}

func runDev(args []string, stdout, stderr io.Writer) int {
	opts, err := parseDevArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, devUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "tela dev: %v\n", err)
		return 2
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		fmt.Fprintln(stderr, "tela dev: the go command was not found in PATH; install Go (https://go.dev/dl) and try again")
		return 1
	}
	main := devMain
	switch {
	case opts.Web:
		main = devWebMain
	case opts.Phone.Android || opts.Phone.IOS:
		main = devPhoneMain
	}
	code, err := main(goBin, opts, stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tela dev: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// devMain wires the real pieces: the target's builder, the watcher, the
// native backend with a remote host, the terminal and the signals; the
// supervisor does the rest.
func devMain(goBin string, opts devOptions, stdout, stderr io.Writer) (int, error) {
	target, err := resolveDevTarget(goBin, opts)
	if err != nil {
		return 1, err
	}
	tmp, exclude, err := newBuildDir()
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(tmp)
	b, err := newGoBuilder(goBin, target, tmp)
	if err != nil {
		return 1, err
	}
	b.env = append(b.env, buildTempEnv(tmp, target.gotmpdir)...)
	b.debug = opts.Debug
	if opts.Debug {
		if fl := debugFlagConflicts(target.goflags); len(fl) > 0 {
			fmt.Fprintf(stderr, "tela dev: warning: --debug: GOFLAGS sets %s, which tela dev leaves to you; the builds may not be debuggable (they need DWARF and -gcflags=all=-N -l)\n", strings.Join(fl, " and "))
		}
	}

	// What to watch: the module (and local replacements) of the target,
	// refreshed after each build together with the embedded files.
	set := newWatchSet(tmp)
	if deps, err := listDeps(goBin, target); err == nil {
		set.setDeps(deps)
	} else {
		set.setDeps(depSet{modules: []string{target.modDir}})
		fmt.Fprintf(stderr, "tela dev: warning: %v\n", err)
	}
	w, err := watch.New(watch.Options{Filter: set.relevant, SkipDir: set.skipDir}, set.roots()...)
	if err != nil {
		return 1, err
	}
	defer w.Close()

	backend, err := auto.New()
	if err != nil {
		return 1, err
	}

	// The terminal: single keys, restored on every exit path (the
	// supervisor's goroutines restore it too if they panic).
	var restore func()
	if !opts.noTerminal && term.IsTerminal(os.Stdin.Fd()) {
		if st, err := term.Cbreak(os.Stdin.Fd()); err == nil {
			restore = func() { st.Restore() }
			defer restore()
		}
	}

	s := newSupervisor(supervisorConfig{
		opts:     opts,
		builder:  b,
		log:      stderr,
		stdout:   stdout,
		stderr:   stderr,
		env:      os.Environ(),
		restore:  restore,
		overlay:  true,
		watchSet: set,
		setRoots: func(roots []string) { w.SetRoots(roots) },
		refreshDeps: func() (depSet, error) {
			return listDeps(goBin, target)
		},
		describe:   target.describe(),
		watching:   watchDescription(w),
		slowStart:  defaultSlowStart(),
		exclusions: exclusions(exclude, target),
		tools:      true,
		pkgDir:     target.pkg.Dir,
	})
	host, err := remote.NewHost(backend, s.hostOptions())
	if err != nil {
		return 1, err
	}
	defer host.Close()
	// The signals are caught before the tools socket and tela devtools
	// start: one that came in between would end tela dev without removing
	// the socket and the discovery file, or leave tela devtools running.
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		for range sigs {
			s.push(evSignal{})
		}
	}()
	s.attach(host, backend.Quit)
	if opts.DevTools {
		if s.tools == nil {
			fmt.Fprintln(stderr, "tela dev: --devtools needs the tools socket, which could not start")
		} else if stop, err := startDevtools(devtoolsExe(), s.tools.addr, stderr); err != nil {
			fmt.Fprintf(stderr, "tela dev: cannot start tela devtools: %v\n", err)
		} else {
			defer stop()
		}
	}

	go s.forward(w)
	if restore != nil {
		go s.readKeys(os.Stdin)
	}

	done := make(chan int, 1)
	go func() { done <- s.run() }()
	runErr := host.Run()
	s.push(evHostDone{err: runErr})
	code := <-done
	return code, nil
}

// watchDescription says how the watcher works, for the start line.
func watchDescription(w *watch.Watcher) string {
	if w.Native() {
		return ""
	}
	return " (polling for changes)"
}
