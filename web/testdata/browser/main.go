//go:build js

// The browser's side of TestBrowser: it calls the functions of web_test from
// WebAssembly and prints what comes back. Its argument is the URL of the server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/web"
)

type note struct {
	ID    int               `json:"id"`
	Title string            `json:"title"`
	Tags  []string          `json:"tags,omitempty"`
	When  time.Time         `json:"when"`
	Data  []byte            `json:"data"`
	Extra map[string]*int64 `json:"extra"`
}

type ask struct {
	What string
	N    int
}

var (
	queryAnswers  = web.Query[ask, note]("test.query", web.Timeout(200*time.Millisecond))
	changeAnswers = web.Mutation[ask, note]("test.change")
	countTo       = web.Stream[ask, *int]("test.count")
	setPlain      = web.Mutation[string, string]("session.cookie")
)

func main() {
	ctx := context.Background()
	base := os.Args[1]
	say := func(what string, v ...any) { fmt.Println(append([]any{what + ":"}, v...)...) }

	_, err := queryAnswers.Call(ctx, ask{})
	say("no page", err)

	// A page with a base element, as web.Handler writes it.
	js.Global().Set("document", map[string]any{"querySelector": js.FuncOf(func(_ js.Value, a []js.Value) any {
		if a[0].String() == "base[href]" {
			return map[string]any{"href": base + "#x"}
		}
		return nil
	})})

	n, err := queryAnswers.Call(ctx, ask{"note", 7})
	say("query", n.ID, fmt.Sprintf("%q", n.Title), n.When.Format(time.RFC3339Nano), n.Data, *n.Extra["n"], n.Extra["nil"] == nil, err)
	n, err = changeAnswers.Call(ctx, ask{"note", 8})
	say("mutation", n.ID, err)
	n, err = queryAnswers.Call(ctx, ask{"big", 3 << 20})
	say("big", len(n.Title), err)
	_, err = queryAnswers.Call(ctx, ask{What: strings.Repeat("ü", 3000)})
	say("by POST", err)

	_, err = changeAnswers.Call(ctx, ask{What: "typed"})
	e, _ := errors.AsType[*web.Error](err)
	say("typed", e.Code, e.Message, e.Fields, errors.Is(err, web.Invalid))
	_, err = changeAnswers.Call(ctx, ask{What: "panic"})
	say("panic", errors.Is(err, web.Internal), strings.Contains(err.Error(), "hunter2"))

	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	_, err = queryAnswers.Call(short, ask{What: "slow"})
	cancel()
	say("deadline", err)
	gone, cancel := context.WithCancel(ctx)
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err = queryAnswers.Call(gone, ask{What: "slow"})
	say("cancel", err)

	count := 0
	for v, err := range countTo.Call(ctx, ask{"nil", 500}) {
		if err != nil {
			say("stream", err)
		} else if v == nil || *v == count {
			count++
		}
	}
	say("stream", count)
	for _, err := range countTo.Call(ctx, ask{"fails", 1}) {
		if err != nil {
			say("stream error", err)
		}
	}
	for v := range countTo.Call(ctx, ask{"waits", 5}) { // the handler is told
		if *v == 4 {
			break
		}
	}
	say("left")

	resp, err := web.Fetch(ctx, "/echo", web.RequestInit{Method: "PUT", Headers: map[string]string{"X-A": "a"}, Body: strings.NewReader("hello")})
	if err != nil {
		say("fetch", err)
		return
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	say("fetch", resp.OK(), resp.Header("Content-Type"), string(b), err)
	resp, err = web.Fetch(ctx, "missing")
	say("missing", resp.Status, resp.OK(), err)

	_, err = web.Fetch(ctx, "http://127.0.0.1:1/")
	say("unreachable", errors.Is(err, web.Unavailable))
	web.SetServer(base + "other/")
	_, err = queryAnswers.Call(ctx, ask{})
	say("another path", errors.Is(err, web.Unimplemented))
	say("in the browser", web.InBrowser)

	// A call in an app's effect, which no browser would answer.
	web.SetServer(base)
	screen := headless.New(headless.Options{})
	host, err := core.NewHost(screen, core.Options{Config: core.Config{Dev: true}, Root: core.Component(func() core.Node {
		tela.UseMount(func() func() {
			defer func() { say("in an effect", recover()) }()
			n, err := queryAnswers.Call(ctx, ask{"note", 7})
			say("in an effect", "answered", n.ID, err)
			return nil
		})
		return h.Div()
	})})
	if err != nil {
		say("app", err)
		return
	}
	defer host.Tree().ReceivePosts()() // as tela.Run does
	screen.Drain(host)
	screen.Advance(screen.FrameInterval())
	screen.Drain(host)
}
