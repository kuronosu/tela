package chromium

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The driver: a headless Chromium that a test opens pages in and gives input
// to, over the DevTools protocol, with a WebSocket client of the standard
// library alone. It is for tests that run only when asked (TELA_LIVE=1).

// Options configure Launch.
type Options struct {
	// Width and Height are the viewport in CSS pixels, 1000x700 by default,
	// and Scale the device pixels of one, 1 by default.
	Width, Height int
	Scale         float64
	// Mobile makes the page a phone's: touch input, a mobile viewport.
	Mobile bool
	// GPU gives the page a GPU of the machine through WebGPU, which a
	// headless Chromium does not by itself: "any", or the PCI vendor's
	// number ("0x8086") on a machine with several.
	GPU string
	// Flags are added to the command line.
	Flags []string
}

// gpuFlags are the flags of Options.GPU. Without a display Chromium has a
// real GPU only through Vulkan, and without Graphite the canvases an NVIDIA
// one draws stay empty.
var gpuFlags = []string{"--enable-unsafe-webgpu", "--enable-features=Vulkan,SkiaGraphite", "--enable-skia-graphite", "--use-angle=vulkan", "--ignore-gpu-blocklist"}

// Page is a tab of a Chromium that the test started. Its methods fail the
// test when the browser does, and are for one goroutine.
type Page struct {
	t    testing.TB
	ws   *wsConn
	next int
	port string // of the browser's DevTools
	// opened has a line for each link given to the desktop.
	opened string

	mu      sync.Mutex
	replies map[int]chan reply
	console []string
	errors  []string
	readErr error
	loaded  chan struct{}
	held    int // mouse buttons down
}

type reply struct {
	Result json.RawMessage
	Error  *struct{ Message string }
}

// Opened returns what the browser gave to the desktop to open (a mailto: link),
// one a line, which opens nothing there.
func (p *Page) Opened() string {
	b, _ := os.ReadFile(p.opened)
	return string(b)
}

// Launch starts Chromium with an empty profile and returns its first tab.
// The browser ends with the test. It skips the test when there is no
// Chromium.
func Launch(t testing.TB, o Options) *Page {
	t.Helper()
	bin, err := exec.LookPath(Bin())
	if err != nil {
		t.Skipf("no %s in PATH", Bin())
	}
	if o.Width == 0 {
		o.Width, o.Height = 1000, 700
	}
	if o.Scale == 0 {
		o.Scale = 1
	}
	profile, err := os.MkdirTemp("", "tela-chromium-")
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"--headless=new", "--mute-audio", "--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--disable-background-networking", "--disable-component-update", "--password-store=basic", "--use-mock-keychain",
		"--user-data-dir=" + profile, "--remote-debugging-port=0", fmt.Sprintf("--window-size=%d,%d", o.Width, o.Height+150)}, o.Flags...)
	if o.GPU != "" {
		args = append(args, gpuFlags...)
	}
	cmd := exec.Command(bin, append(args, "about:blank")...)
	// A link that leaves the browser (mailto:) goes to the desktop through
	// these programs, and would open the mail of whoever runs the tests.
	helpers := filepath.Join(profile, "bin")
	if err := os.Mkdir(helpers, 0o755); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(profile, "opened")
	for _, name := range []string{"xdg-open", "xdg-email"} {
		script := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> '%s'\n", opened)
		if err := os.WriteFile(filepath.Join(helpers, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Env = append(os.Environ(), "PATH="+helpers+string(os.PathListSeparator)+os.Getenv("PATH"))
	if o.GPU != "" && o.GPU != "any" {
		// The browser composes the page and draws for it with one GPU: the
		// Vulkan loader hides the others.
		cmd.Env = append(cmd.Env, "VK_LOADER_VENDOR_ID_FILTER="+o.GPU)
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	p := &Page{t: t, replies: map[int]chan reply{}, opened: opened}
	t.Cleanup(func() {
		if p.ws != nil {
			_ = p.ws.write(wsText, []byte(`{"id":1000000,"method":"Browser.close"}`))
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		if p.ws != nil {
			p.ws.close()
		}
		// Its helper processes may write a last file.
		for range 20 {
			if os.RemoveAll(profile) == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	var port string
	deadline := time.Now().Add(20 * time.Second)
	for port == "" {
		if b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			port, _, _ = strings.Cut(string(b), "\n")
		}
		if time.Now().After(deadline) {
			t.Fatal("Chromium gave no debugging port in 20 s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var target string
	for target == "" {
		var list []struct{ Type, WebSocketDebuggerUrl string }
		if r, err := http.Get("http://127.0.0.1:" + port + "/json/list"); err == nil {
			_ = json.NewDecoder(r.Body).Decode(&list)
			r.Body.Close()
		}
		for _, x := range list {
			if x.Type == "page" {
				target = x.WebSocketDebuggerUrl
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("Chromium opened no page in 20 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p.ws, err = dialWS(target); err != nil {
		t.Fatal(err)
	}
	p.port = port
	p.start(o)
	return p
}

// NewTab opens an empty tab beside p, in the same profile, with a viewport of
// 1000x700. It ends with the browser.
func (p *Page) NewTab() *Page {
	p.t.Helper()
	var r struct{ TargetID string }
	p.Call("Target.createTarget", map[string]any{"url": "about:blank"}, &r)
	ws, err := dialWS("ws://127.0.0.1:" + p.port + "/devtools/page/" + r.TargetID)
	if err != nil {
		p.t.Fatal(err)
	}
	tab := &Page{t: p.t, ws: ws, replies: map[int]chan reply{}, port: p.port}
	p.t.Cleanup(ws.close)
	tab.start(Options{Width: 1000, Height: 700, Scale: 1})
	return tab
}

// Worker returns the service worker of the browser's pages, once there is
// one, to call Eval on; its other methods are a page's.
func (p *Page) Worker() *Page {
	p.t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var list []struct{ Type, WebSocketDebuggerUrl string }
		if r, err := http.Get("http://127.0.0.1:" + p.port + "/json/list"); err == nil {
			_ = json.NewDecoder(r.Body).Decode(&list)
			r.Body.Close()
		}
		for _, x := range list {
			if x.Type != "service_worker" {
				continue
			}
			ws, err := dialWS(x.WebSocketDebuggerUrl)
			if err != nil {
				p.t.Fatal(err)
			}
			w := &Page{t: p.t, ws: ws, replies: map[int]chan reply{}, port: p.port}
			p.t.Cleanup(ws.close)
			go w.read()
			w.Call("Runtime.enable", nil, nil)
			return w
		}
		if time.Now().After(end) {
			p.t.Fatal("no service worker in 20 s")
		}
	}
}

// Killer returns a function that kills the processes of the browser's pages at
// once, as a system without memory does: it tells them nothing, and they answer
// no other call. NewTab opens others. The protocol's Page.crash is no way for
// this: Linux may keep the process, and what it holds, until its core is dumped.
func (p *Page) Killer() (kill func()) {
	p.t.Helper()
	var version struct{ WebSocketDebuggerUrl string }
	r, err := http.Get("http://127.0.0.1:" + p.port + "/json/version")
	if err != nil {
		p.t.Fatal(err)
	}
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&version); err != nil {
		p.t.Fatal(err)
	}
	ws, err := dialWS(version.WebSocketDebuggerUrl)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(ws.close)
	browser := &Page{t: p.t, ws: ws, replies: map[int]chan reply{}, port: p.port}
	go browser.read()
	pages := func() (ids []int) {
		var all struct {
			ProcessInfo []struct {
				Type string
				ID   int
			}
		}
		browser.Call("SystemInfo.getProcessInfo", nil, &all)
		for _, x := range all.ProcessInfo {
			if x.Type == "renderer" {
				ids = append(ids, x.ID)
			}
		}
		return ids
	}
	old := pages()
	return func() {
		p.t.Helper()
		for _, id := range old {
			if q, err := os.FindProcess(id); err == nil {
				_ = q.Kill() // one may have ended meanwhile
			}
		}
		// The browser gives a new tab the process of an old one until it knows.
		for slices.ContainsFunc(pages(), func(id int) bool { return slices.Contains(old, id) }) {
			time.Sleep(time.Millisecond)
		}
	}
}

// start makes the tab ready for a test.
func (p *Page) start(o Options) {
	p.t.Helper()
	go p.read()
	for _, m := range []string{"Page.enable", "Runtime.enable", "Accessibility.enable"} {
		p.Call(m, nil, nil)
	}
	p.Resize(o.Width, o.Height, o.Scale, o.Mobile)
	if o.Mobile {
		p.Call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5}, nil)
	}
	// A headless window is not the system's active one.
	p.Call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, nil)
}

// read takes the browser's messages until the connection ends.
func (p *Page) read() {
	for {
		b, err := p.ws.read()
		if err != nil {
			p.mu.Lock()
			p.readErr = err
			for id, ch := range p.replies {
				close(ch)
				delete(p.replies, id)
			}
			p.mu.Unlock()
			return
		}
		var m struct {
			ID     int
			Method string
			Params json.RawMessage
			reply
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		p.mu.Lock()
		switch {
		case m.ID != 0:
			if ch := p.replies[m.ID]; ch != nil {
				delete(p.replies, m.ID)
				ch <- m.reply
			}
		case m.Method == "Runtime.consoleAPICalled":
			var c struct {
				Args []struct {
					Value       any
					Description string
				}
			}
			_ = json.Unmarshal(m.Params, &c)
			var parts []string
			for _, a := range c.Args {
				if a.Value != nil {
					parts = append(parts, fmt.Sprint(a.Value))
				} else {
					parts = append(parts, a.Description)
				}
			}
			p.console = append(p.console, strings.Join(parts, " "))
		case m.Method == "Runtime.exceptionThrown":
			var x struct {
				ExceptionDetails struct {
					Text      string
					Exception struct{ Description string }
				}
			}
			_ = json.Unmarshal(m.Params, &x)
			p.errors = append(p.errors, x.ExceptionDetails.Text+" "+x.ExceptionDetails.Exception.Description)
		case m.Method == "Page.loadEventFired" && p.loaded != nil:
			close(p.loaded)
			p.loaded = nil
		}
		p.mu.Unlock()
	}
}

// Call runs a method of the DevTools protocol and unmarshals its result into
// result (nil: dropped).
func (p *Page) Call(method string, params, result any) {
	p.t.Helper()
	if err := p.Try(method, params, result); err != nil {
		p.t.Fatalf("%s: %v\nconsole:\n%s", method, err, strings.Join(p.Console(), "\n"))
	}
}

// Try is Call that returns the error.
func (p *Page) Try(method string, params, result any) error {
	if params == nil {
		params = struct{}{}
	}
	p.mu.Lock()
	if p.readErr != nil {
		p.mu.Unlock()
		return p.readErr
	}
	p.next++
	id, ch := p.next, make(chan reply, 1)
	p.replies[id] = ch
	p.mu.Unlock()
	b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := p.ws.write(wsText, b); err != nil {
		return err
	}
	select {
	case r, ok := <-ch:
		switch {
		case !ok:
			return errors.New("the browser closed the connection")
		case r.Error != nil:
			return errors.New(r.Error.Message)
		case result != nil:
			return json.Unmarshal(r.Result, result)
		}
		return nil
	case <-time.After(60 * time.Second):
		return errors.New("no answer in 60 s")
	}
}

// Open loads the page at url and waits for its load event.
func (p *Page) Open(url string) {
	p.t.Helper()
	loaded := make(chan struct{})
	p.mu.Lock()
	p.loaded = loaded
	p.mu.Unlock()
	p.Call("Page.navigate", map[string]any{"url": url}, nil)
	select {
	case <-loaded:
	case <-time.After(30 * time.Second):
		p.t.Fatalf("%s did not load in 30 s", url)
	}
}

// Eval runs a JavaScript expression in the page, waits for it when it is a
// promise, and unmarshals its value into v (nil: dropped). It runs as in a
// user's gesture.
func (p *Page) Eval(expr string, v any) {
	p.t.Helper()
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	p.Call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true, "userGesture": true}, &r)
	if x := r.ExceptionDetails; x != nil {
		p.t.Fatalf("eval %s: %s %s", expr, x.Text, x.Exception.Description)
	}
	if v != nil && len(r.Result.Value) > 0 {
		if err := json.Unmarshal(r.Result.Value, v); err != nil {
			p.t.Fatalf("eval %s: %v (%s)", expr, err, r.Result.Value)
		}
	}
}

// Wait waits until the JavaScript expression cond is true.
func (p *Page) Wait(cond string, timeout time.Duration) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var ok bool
		p.Eval("!!("+cond+")", &ok)
		if ok {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s is not true after %v\nerrors: %q\nconsole:\n%s", cond, timeout, p.Errors(), strings.Join(p.Console(), "\n"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Resize gives the page a viewport of w by h CSS pixels at a scale.
func (p *Page) Resize(w, h int, scale float64, mobile bool) {
	p.t.Helper()
	p.Call("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": scale, "mobile": mobile}, nil)
}

// Console returns the lines the page wrote to the console.
func (p *Page) Console() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.console...)
}

// Errors returns the exceptions the page did not catch.
func (p *Page) Errors() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.errors...)
}

// Screenshot returns the viewport as a PNG, in device pixels.
func (p *Page) Screenshot() []byte {
	p.t.Helper()
	var r struct{ Data []byte }
	p.Call("Page.captureScreenshot", map[string]any{"format": "png"}, &r)
	return r.Data
}

// Modifiers of the input methods, as the protocol has them.
const (
	Alt = 1 << iota
	Ctrl
	Meta
	Shift
)

// mouse sends a mouse event. buttons are the ones held after it.
func (p *Page) mouse(kind string, x, y float64, button string, mods, clicks int) {
	p.t.Helper()
	p.Call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": button, "buttons": p.held,
		"modifiers": mods, "clickCount": clicks}, nil)
}

// Move moves the mouse.
func (p *Page) Move(x, y float64) {
	p.t.Helper()
	button := "none"
	// Without the held button the browser drops the pointer's capture.
	for name, bit := range buttonBits {
		if p.held&bit != 0 {
			button = name
		}
	}
	p.mouse("mouseMoved", x, y, button, 0, 0)
}

var buttonBits = map[string]int{"left": 1, "right": 2, "middle": 4, "back": 8, "forward": 16}

// Down and Up press and release a mouse button: "left", "right", "middle",
// "back" or "forward".
func (p *Page) Down(x, y float64, button string) {
	p.t.Helper()
	p.held |= buttonBits[button]
	p.mouse("mousePressed", x, y, button, 0, 1)
}

// Up: see Down.
func (p *Page) Up(x, y float64, button string) {
	p.t.Helper()
	p.held &^= buttonBits[button]
	p.mouse("mouseReleased", x, y, button, 0, 1)
}

// Click moves the mouse to a point and clicks its left button.
func (p *Page) Click(x, y float64) {
	p.t.Helper()
	p.Move(x, y)
	p.Down(x, y, "left")
	p.Up(x, y, "left")
}

// Wheel turns the wheel by dx, dy pixels.
func (p *Page) Wheel(x, y, dx, dy float64, mods int) {
	p.t.Helper()
	p.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": x, "y": y, "deltaX": dx, "deltaY": dy, "modifiers": mods}, nil)
}

// KeyInfo is a key of the protocol: its key and code values, its legacy
// key code and the text it types.
type KeyInfo struct {
	Key, Code, Text string
	VK              int
}

// The keys tests press.
var (
	Tab       = KeyInfo{"Tab", "Tab", "", 9}
	Enter     = KeyInfo{"Enter", "Enter", "\r", 13}
	Escape    = KeyInfo{"Escape", "Escape", "", 27}
	Backspace = KeyInfo{"Backspace", "Backspace", "", 8}
	End       = KeyInfo{"End", "End", "", 35}
	F5        = KeyInfo{"F5", "F5", "", 116}
)

// Letter is the key of a letter or a digit.
func Letter(r rune) KeyInfo {
	up := strings.ToUpper(string(r))
	code := "Key" + up
	if r >= '0' && r <= '9' {
		code = "Digit" + up
	}
	return KeyInfo{string(r), code, string(r), int(up[0])}
}

// Press presses and releases a key with modifiers. commands are the editing
// commands the browser runs when the page does not prevent the key ("paste",
// "copy"), which the protocol does not derive from the key itself.
func (p *Page) Press(k KeyInfo, mods int, commands ...string) {
	p.t.Helper()
	kind, text := "keyDown", k.Text
	if mods&(Ctrl|Alt|Meta) != 0 {
		text = ""
	}
	if text == "" {
		kind = "rawKeyDown"
	}
	ev := map[string]any{"type": kind, "key": k.Key, "code": k.Code, "windowsVirtualKeyCode": k.VK, "nativeVirtualKeyCode": k.VK,
		"modifiers": mods, "text": text, "unmodifiedText": text}
	if len(commands) > 0 {
		ev["commands"] = commands
	}
	p.Call("Input.dispatchKeyEvent", ev, nil)
	p.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k.Key, "code": k.Code, "windowsVirtualKeyCode": k.VK, "modifiers": mods}, nil)
}

// Type presses the keys of s.
func (p *Page) Type(s string) {
	p.t.Helper()
	for _, r := range s {
		k := Letter(r)
		if r == ' ' {
			k = KeyInfo{" ", "Space", " ", 32}
		}
		p.Press(k, 0)
	}
}

// Compose shows text as the composition of an input method, with the caret
// at its end; Commit ends it with a text.
func (p *Page) Compose(text string) {
	p.t.Helper()
	n := len([]rune(text))
	p.Call("Input.imeSetComposition", map[string]any{"text": text, "selectionStart": n, "selectionEnd": n}, nil)
}

// Commit inserts text as an input method, an emoji panel or a touch keyboard
// does: without keys.
func (p *Page) Commit(text string) {
	p.t.Helper()
	p.Call("Input.insertText", map[string]any{"text": text}, nil)
}

// Touch sends a touch event with the fingers at the points: "touchStart",
// "touchMove", "touchEnd" (without points) or "touchCancel".
func (p *Page) Touch(kind string, points ...[2]float64) {
	p.t.Helper()
	p.TouchAt(time.Now(), kind, points...)
}

// TouchAt is Touch at a time that the event tells, whenever it gets to the
// page: the velocity of the fingers is the test's and not the machine's.
func (p *Page) TouchAt(at time.Time, kind string, points ...[2]float64) {
	p.t.Helper()
	list := []map[string]any{}
	for i, pt := range points {
		list = append(list, map[string]any{"x": pt[0], "y": pt[1], "id": i})
	}
	p.Call("Input.dispatchTouchEvent", map[string]any{"type": kind, "touchPoints": list,
		"timestamp": float64(at.UnixMicro()) / 1e6}, nil)
}

// AXNode is a node of the browser's accessibility tree.
type AXNode struct {
	Role, Name, Value string
	Ignored           bool
	Props             map[string]string
}

// AXTree returns the page's accessibility tree, without the ignored nodes, in
// order.
func (p *Page) AXTree() []AXNode {
	p.t.Helper()
	type val struct{ Value any }
	var r struct {
		Nodes []struct {
			Ignored    bool
			Role, Name val
			Value      val
			Properties []struct {
				Name  string
				Value val
			}
		}
	}
	p.Call("Accessibility.getFullAXTree", nil, &r)
	str := func(v val) string {
		if v.Value == nil {
			return ""
		}
		return fmt.Sprint(v.Value)
	}
	var out []AXNode
	for _, n := range r.Nodes {
		if n.Ignored {
			continue
		}
		x := AXNode{Role: str(n.Role), Name: str(n.Name), Value: str(n.Value), Props: map[string]string{}}
		for _, q := range n.Properties {
			x.Props[q.Name] = str(q.Value)
		}
		out = append(out, x)
	}
	return out
}

// Metrics returns the browser's counters (Performance.getMetrics), such as
// ScriptDuration and TaskDuration in seconds.
func (p *Page) Metrics() map[string]float64 {
	p.t.Helper()
	p.Call("Performance.enable", nil, nil)
	var r struct {
		Metrics []struct {
			Name  string
			Value float64
		}
	}
	p.Call("Performance.getMetrics", nil, &r)
	m := map[string]float64{}
	for _, x := range r.Metrics {
		m[x.Name] = x.Value
	}
	return m
}

// Serve serves files, by path without its slash, and index for every other
// path, as a server of a single-page app does. It returns the server's
// address without a slash at its end.
func Serve(t testing.TB, files map[string][]byte, index []byte) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		b, ok := files[name]
		typ := "text/html; charset=utf-8"
		switch {
		case !ok:
			b = index
		case strings.HasSuffix(name, ".wasm"):
			typ = "application/wasm"
		case strings.HasSuffix(name, ".js"):
			typ = "text/javascript"
		}
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			_ = srv.Close()
		}
	})
	return "http://" + l.Addr().String()
}

// --- WebSocket (RFC 6455), a client of what DevTools speaks: text messages
// of any length, without extensions. ---

const (
	wsText  = 1
	wsClose = 8
	wsPing  = 9
	wsPong  = 10
)

type wsConn struct {
	c  net.Conn
	r  *bufio.Reader
	mu sync.Mutex // writes
}

func dialWS(addr string) (*wsConn, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		u.RequestURI(), u.Host, base64.StdEncoding.EncodeToString(key))
	r := bufio.NewReaderSize(c, 1<<16)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, fmt.Errorf("websocket: %s", resp.Status)
	}
	return &wsConn{c: c, r: r}, nil
}

func (w *wsConn) close() { _ = w.c.Close() }

// write sends one message in one frame, masked as a client's must be.
func (w *wsConn) write(op byte, b []byte) error {
	h := []byte{0x80 | op}
	switch n := len(b); {
	case n < 126:
		h = append(h, 0x80|byte(n))
	case n < 1<<16:
		h = binary.BigEndian.AppendUint16(append(h, 0x80|126), uint16(n))
	default:
		h = binary.BigEndian.AppendUint64(append(h, 0x80|127), uint64(n))
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	h = append(h, mask[:]...)
	at := len(h)
	h = append(h, b...)
	for i := range b {
		h[at+i] ^= mask[i&3]
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := w.c.Write(h)
	return err
}

// read returns the next message.
func (w *wsConn) read() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(w.r, h[:]); err != nil {
			return nil, err
		}
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(w.r, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(w.r, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > 1<<30 {
			return nil, fmt.Errorf("websocket: a frame of %d bytes", n)
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(w.r, b); err != nil {
			return nil, err
		}
		switch h[0] & 0x0f {
		case wsClose:
			return nil, io.EOF
		case wsPing:
			if err := w.write(wsPong, b); err != nil {
				return nil, err
			}
			continue
		case wsPong:
			continue
		}
		msg = append(msg, b...)
		if h[0]&0x80 != 0 {
			return msg, nil
		}
	}
}
