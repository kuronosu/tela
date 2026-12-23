//go:build !js

package web

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kuronosu/tela"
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
// It returns when the window closes, or when the server was told to stop
// (SIGTERM, Ctrl+C) and its handlers have ended: what follows it in main is the
// place to save and to close a database. After an error it ends the program
// itself, and in a browser there is no such moment.
func Main(app tela.App) {
	if err := runMain(app, os.Args[1:]); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(os.Stderr, "%s: %v\n", programName(), err)
		}
		os.Exit(1)
	}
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
	configured.Lock()
	opts := append([]HandlerOption(nil), configured.opts...)
	configured.Unlock()
	probe := newOptions(opts)
	serve := len(args) > 0 && args[0] == "serve"
	if !serve && probe.site == nil {
		openWindow(app)
		return nil
	}
	if serve {
		args = args[1:]
	}
	serving.Store(true)
	defer serving.Store(false) // for the tests
	port := ":" + cmp.Or(os.Getenv("PORT"), "8080")
	f := flag.NewFlagSet(programName(), flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintf(f.Output(), "usage: %s [serve] [-addr host:port] [-site folder]\n\nThe server of %s.\n\n", programName(), app.Title)
		f.PrintDefaults()
	}
	addr := f.String("addr", port, "the TCP `address` to listen on")
	dir := f.String("site", "", "the `folder` that \"tela build -web\" wrote, in place of the one in the program")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q; see %s -h", f.Arg(0), programName())
	}
	if probe.render == nil && probe.pages == nil {
		opts = append(opts, Pages(app))
	}
	if *dir != "" {
		root, err := os.OpenRoot(*dir)
		if err != nil {
			return err
		}
		defer root.Close()
		opts = append(opts, Site(root.FS()))
	}
	if sh := newOptions(opts).site.shell(); sh.devKey != "" {
		devKey.Store(&sh.devKey)
	}
	return listen(*addr, opts...)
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
