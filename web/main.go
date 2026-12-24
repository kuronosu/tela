//go:build !js

package web

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// Main is the main function of an app that has a client and a server, all in
// one package main:
//
//	// app.go
//	var App = tela.App{Title: "Notes", Root: router.Router{Children: router.Routes(...)}}
//
//	func main() { web.Main(App) }
//
//	// server.go
//	//go:build !js
//
//	func init() {
//	    ListNotes.Handle(...)
//	    web.Configure(web.Header("Strict-Transport-Security", "max-age=31536000"))
//	}
//
// What it does depends on where it runs:
//
//   - in a browser, it runs the app in the page;
//   - as the program that "tela build -web" made, which has the built app in it,
//     or with "serve" as its first argument, it is the server: [Pages], the
//     functions and the files, on the address of -addr, else on the port that
//     the environment variable PORT has, else on :8080;
//   - otherwise it opens the app's window, with its server's functions in the
//     same program. [SetServer] before Main makes it the client of another one;
//     the server ignores it, and answers its own functions.
//
// "tela dev -web" and "tela run -web" start the server beside the browser's
// program. An app with a mux of its own calls [Handler] in place of Main.
//
// An app with flags or arguments of its own, or that needs to know which of
// these a run is, calls [ParseFlags] first. A window warns in development of
// arguments that it ignores.
//
// It returns when the window closes, or when the server was told to stop
// (SIGTERM, Ctrl+C) and its handlers have ended: what follows it in main is the
// place to save and to close a database. After an error it ends the program
// itself, and in a browser there is no such moment.
func Main(app tela.App) {
	if err := runMain(app, os.Args[1:]); err != nil {
		fail(err)
	}
}

// fail ends the program after an error of Main or ParseFlags.
func fail(err error) {
	if !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(os.Stderr, "%s: %v\n", programName(), err)
	}
	os.Exit(1)
}

func programName() string {
	return strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
}

// configured are the options of Configure.
var configured struct {
	sync.Mutex
	opts []HandlerOption
}

// Configure adds options to the server that [Main] runs. Call it in an init
// function of a server file, beside the handlers.
func Configure(opts ...HandlerOption) {
	configured.Lock()
	defer configured.Unlock()
	configured.opts = append(configured.opts, opts...)
}

// tests replace them.
var (
	openWindow = tela.Main
	listen     = ListenAndServe
)

func runMain(app tela.App, args []string) error {
	c := parsedCommand
	if c == nil {
		var err error
		if c, err = parseCommand(args, app.Title, false); err != nil {
			return err
		}
	}
	if !c.serving {
		warnIgnored(app, c.ignored)
		openWindow(app)
		return nil
	}
	serving.Store(true)
	defer serving.Store(false) // for the tests
	configured.Lock()
	opts := append([]HandlerOption(nil), configured.opts...)
	configured.Unlock()
	probe := newOptions(opts)
	if probe.render == nil && probe.pages == nil {
		opts = append(opts, Pages(app))
	}
	if c.site != "" {
		root, err := os.OpenRoot(c.site)
		if err != nil {
			return err
		}
		defer root.Close()
		opts = append(opts, Site(root.FS()))
	}
	if sh := newOptions(opts).site.shell(); sh.devKey != "" {
		devKey.Store(&sh.devKey)
	}
	return listen(c.addr, opts...)
}

// ParseFlags parses the command line as [Main] does, and reports whether this
// run is the server: what "tela build -web" made, or with "serve" as its first
// argument. It is for an app with flags or arguments of its own, which defines
// them with package flag, calls ParseFlags in place of flag.Parse, and then
// Main:
//
//	var data = flag.String("data", "notes.db", "the database `file`")
//	var server = flag.String("server", "", "the `URL` of the server")
//
//	func main() {
//	    if !web.ParseFlags() && *server != "" {
//	        web.SetServer(*server)
//	    }
//	    web.Main(App)
//	}
//
// A server takes the flags of the app beside its own -addr and -site, which
// "-h" lists, and no other argument. A window takes them too, and leaves the
// arguments that are not flags to flag.Args; -addr and -site say nothing to it.
// In a browser there is no command line: it reports false.
//
// Like flag.Parse, it ends the program on a flag that is not one. Call it in
// main, before Main; an app without flags or arguments needs only Main.
func ParseFlags() (serving bool) {
	if parsedCommand == nil {
		c, err := parseCommand(os.Args[1:], "", true)
		if err != nil {
			fail(err)
		}
		parsedCommand = c
	}
	return parsedCommand.serving
}

// parsedCommand is what ParseFlags read, for Main; main's goroutine.
var parsedCommand *commandLine

type commandLine struct {
	serving    bool
	addr, site string
	// ignored are the arguments of a window that nothing takes.
	ignored []string
}

// The server's flags, which go on flag.CommandLine beside those of the app.
var addrFlag, siteFlag stringFlag

type stringFlag string

func (f *stringFlag) String() string     { return string(*f) }
func (f *stringFlag) Set(s string) error { *f = stringFlag(s); return nil }

// parseCommand reads the arguments. asked: the app called ParseFlags, so the
// arguments of a window are its own.
func parseCommand(args []string, title string, asked bool) (*commandLine, error) {
	configured.Lock()
	probe := newOptions(configured.opts)
	configured.Unlock()
	c := &commandLine{}
	word := len(args) > 0 && args[0] == "serve"
	c.serving = word || probe.site != nil
	if word {
		args = args[1:]
	}
	// What macOS gave a program that was opened from the Finder.
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-psn_") })

	own := false // the app has flags
	flag.VisitAll(func(f *flag.Flag) {
		own = own || f.Value != &addrFlag && f.Value != &siteFlag && !strings.HasPrefix(f.Name, "test.")
	})
	if !c.serving && !asked {
		if flag.Parsed() {
			return c, nil // the app read its command line itself
		}
		if !own {
			c.ignored = args
			return c, nil
		}
	}

	addrFlag, siteFlag = stringFlag(":"+cmp.Or(os.Getenv("PORT"), "8080")), ""
	for _, f := range []struct {
		name, usage string
		value       *stringFlag
	}{
		{"addr", "the TCP `address` that the server listens on", &addrFlag},
		{"site", "the `folder` that \"tela build -web\" wrote, in place of the one in the server's program", &siteFlag},
	} {
		switch had := flag.Lookup(f.name); {
		case had == nil:
			flag.Var(f.value, f.name, f.usage)
		case had.Value != f.value:
			return nil, fmt.Errorf("the app has a flag -%s, which is that of the server of web.Main; give the app's another name", f.name)
		}
	}
	line := flag.CommandLine
	usage, handling := line.Usage, line.ErrorHandling()
	defer func() { line.Usage = usage; line.Init(line.Name(), handling) }()
	line.Init(line.Name(), flag.ContinueOnError)
	line.Usage = func() {
		of := ""
		if title != "" {
			of = "The server of " + title + ". "
		}
		fmt.Fprintf(line.Output(), "usage: %s [serve] [flags]\n\n%s-addr and -site are the server's.\n\n", programName(), of)
		line.PrintDefaults()
	}
	if err := line.Parse(args); err != nil {
		return nil, err
	}
	c.addr, c.site = string(addrFlag), string(siteFlag)
	if c.serving {
		if line.NArg() > 0 {
			return nil, fmt.Errorf("unexpected argument %q; see %s -h", line.Arg(0), programName())
		}
		return c, nil
	}
	line.Visit(func(f *flag.Flag) {
		if f.Value == &addrFlag || f.Value == &siteFlag {
			c.ignored = append(c.ignored, "-"+f.Name)
		}
	})
	if !asked {
		c.ignored = append(c.ignored, line.Args()...)
	}
	return c, nil
}

// warnIgnored says in development what a window does not read, which is mostly
// a server started without "serve".
func warnIgnored(app tela.App, args []string) {
	if len(app.Schemes)+len(app.FileTypes) > 0 {
		// The files and URLs that open the app reach App.OnOpen.
		args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return !strings.HasPrefix(a, "-") })
	}
	if len(args) > 0 && core.DevNow() {
		logWarn(fmt.Sprintf("web: this run opens a window, which ignores %q: for the server, put \"serve\" first (%s serve -h); an app with arguments of its own reads them after web.ParseFlags", args, programName()))
	}
}

// newOptions returns a handler with the options, which does not serve.
func newOptions(opts []HandlerOption) *handler {
	h := &handler{base: "/", headers: map[string]string{}, policy: map[string][]string{}}
	for _, o := range opts {
		o(h)
	}
	return h
}

// devKey is the secret of the sessions in tela dev, whose server starts again
// with each change.
var devKey atomic.Pointer[string]
