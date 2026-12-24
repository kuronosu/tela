//go:build js

package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela/internal/core"
)

// InBrowser is whether the program runs in a browser (GOOS=js). It is a
// constant, so the branch for the other side is not in the program.
const InBrowser = true

// transport makes a request with the browser's fetch. net/http would do it too,
// and it is 1.8 MB of the program compressed.
func transport(ctx context.Context, r *request) (_ *response, err error) {
	where, _, _ := strings.Cut(r.url, "?")
	notOnUI("a request to " + where)
	defer func() {
		// A fetch that throws: there is none, or the arguments are wrong.
		switch v := recover().(type) {
		case nil:
		case js.Error:
			err = v
		default:
			panic(v)
		}
	}()
	if r.stream != nil {
		// perf: a browser takes a stream only over HTTP/2, and not every one.
		if r.body, err = io.ReadAll(r.stream); err != nil {
			return nil, err
		}
	}
	global := js.Global()
	abort := global.Get("AbortController").New()
	headers := map[string]any{}
	for k, v := range r.headers {
		headers[k] = v
	}
	init := map[string]any{"method": r.method, "headers": headers, "signal": abort.Get("signal")}
	if s := theServer(); s != nil && strings.HasPrefix(r.url, s.base) {
		init["credentials"] = "include" // the cookies of a server that is not the page's
	}
	if r.body != nil {
		b := global.Get("Uint8Array").New(len(r.body))
		js.CopyBytesToJS(b, r.body)
		init["body"] = b
	}
	if r.cache != "" {
		init["cache"] = r.cache
	}
	// Aborting makes the promises below reject, the body's included.
	stop := context.AfterFunc(ctx, func() { abort.Call("abort") })
	if r.headers["Accept"] == streamType {
		// A stream ends when its page is left, as a Socket does (openSocket).
		if page := global.Get("window"); page.Truthy() {
			left := js.FuncOf(func(js.Value, []js.Value) any { abort.Call("abort"); return nil })
			page.Call("addEventListener", "pagehide", left)
			running := stop
			stop = func() bool {
				page.Call("removeEventListener", "pagehide", left)
				left.Release()
				return running()
			}
		}
	}
	resp, err := await(global.Call("fetch", r.url, init))
	if err != nil {
		stop()
		return nil, err
	}
	h := resp.Get("headers")
	return &response{
		status: resp.Get("status").Int(),
		header: func(name string) string {
			if v := h.Call("get", name); v.Type() == js.TypeString {
				return v.String()
			}
			return ""
		},
		body: &body{resp: resp, close: func() { stop(); abort.Call("abort") }},
	}, nil
}

// notOnUI panics, in dev mode, for something that waits on the UI thread: the
// browser has the answer for when the handler returns, so the program would end
// with Go's "all goroutines are asleep", which says nothing of this.
func notOnUI(what string) {
	if _, _, onUI, ok := core.RunningServices(); ok && onUI {
		panic("web: " + what + " on the UI thread (a handler, an effect or a build) waits for ever in a browser, which answers when that has returned: use web.UseQuery or web.UseMutation, or call it in a tela.UseGo, a tela.UseAsync or a goroutine")
	}
}

// await waits for a promise. The goroutine that JavaScript calls into cannot:
// the event loop that settles the promise waits for it.
func await(promise js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	c := make(chan result, 1)
	done := js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{v: a[0]}; return nil })
	failed := js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{err: errors.New(jsMessage(a[0]))}; return nil })
	defer done.Release()
	defer failed.Release()
	promise.Call("then", done, failed)
	r := <-c
	return r.v, r.err
}

// jsMessage is the text of what a promise rejected with.
func jsMessage(e js.Value) string {
	if e.Type() == js.TypeObject {
		if m := e.Get("message"); m.Type() == js.TypeString {
			if c := e.Get("cause"); c.Type() == js.TypeObject && c.Get("message").Type() == js.TypeString {
				return m.String() + ": " + c.Get("message").String()
			}
			return m.String()
		}
	}
	return e.String()
}

// body reads a response as it arrives.
type body struct {
	resp   js.Value
	reader js.Value // undefined until the first Read
	buf    []byte
	err    error
	close  func()
}

func (b *body) Read(p []byte) (int, error) {
	for len(b.buf) == 0 && b.err == nil && len(p) > 0 {
		b.fill()
	}
	n := copy(p, b.buf)
	b.buf = b.buf[n:]
	if n == 0 && len(p) > 0 {
		return 0, b.err
	}
	return n, nil
}

func (b *body) fill() {
	if b.reader.IsUndefined() {
		s := b.resp.Get("body")
		if !s.Truthy() {
			b.err = io.EOF
			return
		}
		b.reader = s.Call("getReader")
	}
	r, err := await(b.reader.Call("read"))
	switch {
	case err != nil:
		b.err = err
	case r.Get("done").Bool():
		b.err = io.EOF
	default:
		chunk := r.Get("value")
		b.buf = make([]byte, chunk.Get("length").Int())
		js.CopyBytesToGo(b.buf, chunk)
	}
}

func (b *body) Close() error {
	b.close()
	if b.err == nil {
		b.err = errors.New("web: the response is closed")
	}
	return nil
}

// readAll reads a response at once, without the copies of a buffer that grows:
// the memory of a WebAssembly program never shrinks.
func readAll(r *response) ([]byte, error) {
	b := r.body.(*body)
	v, err := await(b.resp.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	a := js.Global().Get("Uint8Array").New(v)
	out := make([]byte, a.Get("length").Int())
	js.CopyBytesToGo(out, a)
	return out, nil
}

// pageBase returns the URL that the app is served under, ending in a slash: the
// page's base element, which Handler writes, or its origin.
func pageBase() (string, error) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return "", errors.New("web: there is no page to take the server's address from; call web.SetServer")
	}
	if b := doc.Call("querySelector", "base[href]"); b.Truthy() {
		href, _, _ := strings.Cut(b.Get("href").String(), "?")
		href, _, _ = strings.Cut(href, "#")
		return href[:strings.LastIndexByte(href, '/')+1], nil
	}
	return js.Global().Get("location").Get("origin").String() + "/", nil
}

// logError and logWarn write to the browser's console. log/slog would do it too,
// and brings encoding/json: 240 KB of the program compressed.
func logError(msg string, args ...any) { console("error", msg, args) }
func logWarn(msg string, args ...any)  { console("warn", msg, args) }

func console(level, msg string, args []any) {
	for i := 0; i+1 < len(args); i += 2 {
		msg += fmt.Sprintf(" %v=%v", args[i], args[i+1])
	}
	js.Global().Get("console").Call(level, msg)
}
