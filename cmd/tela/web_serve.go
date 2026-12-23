package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"

	"github.com/kuronosu/tela/cmd/tela/internal/term"
	"github.com/kuronosu/tela/internal/webdist"
)

// The local server of tela run -web and tela dev -web.

// registerServe adds the flags of the server.
func registerServe(fs *flag.FlagSet, addr *string, noOpen *bool) {
	fs.StringVar(addr, "addr", "", "")
	fs.BoolVar(noOpen, "no-open", false, "")
}

// checkServe refuses them without -web, and an -addr that is not one.
func checkServe(web bool, addr string, noOpen bool) error {
	if !web && (addr != "" || noOpen) {
		return errors.New("-addr and -no-open are for the server of -web; add -web")
	}
	if addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fmt.Errorf("-addr %q is not host:port, such as localhost:8080, or :8080 for every network of this machine", addr)
		}
	}
	return nil
}

// Ports that listenWeb tries without -addr.
const (
	firstPort = 8080
	lastPort  = 8099
)

// listenWeb listens at addr, or on the first free port from firstPort of
// this machine only.
func listenWeb(addr string) (net.Listener, error) {
	if addr != "" {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("-addr %s: %v", addr, err)
		}
		return l, nil
	}
	for port := firstPort; port <= lastPort; port++ {
		if l, err := net.Listen("tcp", "localhost:"+strconv.Itoa(port)); err == nil {
			return l, nil
		}
	}
	return net.Listen("tcp", "localhost:0")
}

// webURL is the address of l to open on this machine.
func webURL(l net.Listener) string {
	host := "localhost"
	a := l.Addr().(*net.TCPAddr)
	if !a.IP.IsUnspecified() && !a.IP.IsLoopback() {
		host = a.IP.String()
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(a.Port)) + "/"
}

// localAddr reports whether a server with this -addr is for this machine only.
// Any other -addr serves to a network on purpose.
func localAddr(addr string) bool { return addr == "" || isLocal(addr) }

// isLocal reports whether a host, with a port or without, is this machine.
func isLocal(hostport string) bool {
	u := url.URL{Host: hostport}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

// localHost reports whether the request names this machine, or may name
// another because of -addr: an address of any other name is another site's.
func localHost(r *http.Request, addr string) bool { return !localAddr(addr) || isLocal(r.Host) }

// onlyLocal gives h the requests of localHost alone.
func onlyLocal(h http.Handler, addr string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localHost(r, addr) {
			http.Error(w, "tela run: open the address that it printed", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// openPage opens url in the browser when a person runs the command: its
// output is a terminal. Without a browser the printed address is enough.
func openPage(url string, stdout io.Writer) {
	f, ok := stdout.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// runWeb builds the site of t and serves it until a signal (tela run -web).
func runWeb(goBin string, opts buildOptions, t *buildTarget, stdout, stderr io.Writer) (int, error) {
	if len(opts.Args) > 0 {
		return 1, fmt.Errorf("a page takes no arguments (%q); it reads its address instead", opts.Args)
	}
	site, err := webSite(goBin, opts, t, stderr)
	if err != nil {
		return 1, err
	}
	if t.serves {
		return runWebServer(goBin, opts, t, site, stdout, stderr)
	}
	opts.Ldflags = webLdflags(opts, t.goflags)
	dir, err := os.MkdirTemp("", "tela-run-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(dir)
	if err := buildSiteFast(goBin, opts, site, dir, stderr); err != nil {
		return 1, err
	}
	l, err := listenWeb(opts.Addr)
	if err != nil {
		return 1, err
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	srv := &http.Server{Handler: onlyLocal(webdist.Files(dir), opts.Addr)}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	url := webURL(l)
	fmt.Fprintf(stdout, "%s is at %s (Ctrl+C stops it)\n", site.Title, url)
	if !opts.NoOpen {
		openPage(url, stdout)
	}
	select {
	case <-sigs:
		srv.Close()
		return 0, nil
	case err := <-done:
		return 1, err
	}
}
