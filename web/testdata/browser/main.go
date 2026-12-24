//go:build js

// The browser's side of TestBrowser: it calls the functions of web_test from
// WebAssembly and prints what comes back. Its argument is the URL of the server,
// and a second one is what it does in the page of TestSocketInChromium.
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
	stay          = web.Stream[web.None, int]("leavetest.stay")
	setPlain      = web.Mutation[string, string]("session.cookie")
	talk          = web.Socket[hello, said, said]("sockettest.talk")
	private       = web.Socket[web.None, said, said]("sockettest.private")
	enter         = web.Mutation[string, web.None]("sockettest.enter")
	notThere      = web.Socket[web.None, said, said]("sockettest.nothing")
)

type hello struct {
	Do string
	N  int
}

type said struct {
	Text string
	N    int
}

// inPage is what a page of a real browser does.
func inPage(ctx context.Context, what string, say func(what string, v ...any)) {
	count := func(ctx context.Context, c *web.Conn[said, said]) error {
		if err := c.Send(said{N: 1}); err != nil {
			return err
		}
		for {
			m, err := c.Receive()
			if err != nil {
				return err
			}
			say("count", m.N)
			time.Sleep(50 * time.Millisecond)
			if err := c.Send(said{N: m.N + 1}); err != nil {
				return err
			}
		}
	}
	switch what, server, _ := strings.Cut(what, "@"); what {
	case "all":
		sockets(ctx, say)
		if _, err := enter.Call(ctx, "Ana"); err != nil {
			say("sign in", err)
		}
		err := private.Call(ctx, web.None{}, func(ctx context.Context, c *web.Conn[said, said]) error {
			m, _ := c.Receive()
			say("signed in", m.Text)
			_, err := c.Receive()
			return err
		})
		say("done", err)
	case "reconnect":
		say("done", talk.Call(ctx, hello{Do: "echo"}, count, web.Reconnect(func(err error) { say("dropped", err) })))
	case "stream":
		for n, err := range stay.Call(ctx, web.None{}, web.Reconnect(func(error) { say("dropped") })) {
			say("listening", n, err)
		}
	case "leave":
		say("done", talk.Call(ctx, hello{Do: "send for ever"}, func(ctx context.Context, c *web.Conn[said, said]) error {
			go func() {
				for c.Send(said{Text: strings.Repeat("x", 5000)}) == nil {
				}
			}()
			for {
				if _, err := c.Receive(); err != nil {
					return err
				}
			}
		}))
	case "other":
		web.SetServer("http://" + server)
		say("done", talk.Call(ctx, hello{Do: "fail"}, func(ctx context.Context, c *web.Conn[said, said]) error {
			say("opened")
			<-ctx.Done()
			return nil
		}))
	}
}

// sockets has the browser's side of a Socket do what it can.
func sockets(ctx context.Context, say func(what string, v ...any)) {
	text := strings.Repeat("é\U0001F600", 1<<20/6-10)
	err := talk.Call(ctx, hello{Do: "echo"}, func(ctx context.Context, c *web.Conn[said, said]) error {
		go func() {
			for i := range 1000 {
				_ = c.Send(said{"é", i})
			}
			_ = c.Send(said{text, 1})
		}()
		for i := range 1000 {
			if m, err := c.Receive(); err != nil || m.N != i {
				return fmt.Errorf("message %d is %v: %w", i, m, err)
			}
		}
		m, err := c.Receive()
		say("socket", len(m.Text), m.Text == text)
		say("socket too large", errors.Is(c.Send(said{Text: strings.Repeat("a", 1<<20)}), web.TooLarge))
		return err
	})
	say("socket ends", err)

	err = talk.Call(ctx, hello{"big", 500_000}, func(ctx context.Context, c *web.Conn[said, said]) error {
		m, err := c.Receive()
		say("socket big", m.Text == strings.Repeat("é+=[{", 500_000), err)
		_, err = c.Receive()
		say("socket end", errors.Is(err, io.EOF))
		return err
	})
	say("socket big ends", err)

	err = talk.Call(ctx, hello{Do: "fail"}, func(ctx context.Context, c *web.Conn[said, said]) error { <-ctx.Done(); return nil })
	say("socket error", err, errors.Is(err, web.Conflict))
	ran := false
	f := func(context.Context, *web.Conn[said, said]) error { ran = true; return nil }
	err = private.Call(ctx, web.None{}, f)
	say("socket refused", errors.Is(err, web.Unauthorized), ran)
	err = notThere.Call(ctx, web.None{}, f)
	say("socket of nothing", errors.Is(err, web.Unimplemented), ran)

	// f that does not receive: it ends, and not with the memory.
	err = talk.Call(ctx, hello{Do: "send for ever"}, func(ctx context.Context, c *web.Conn[said, said]) error { <-ctx.Done(); return nil })
	say("socket not read", err)

	gone, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	err = talk.Call(gone, hello{Do: "deaf"}, func(ctx context.Context, c *web.Conn[said, said]) error {
		for {
			if err := c.Send(said{Text: text}); err != nil {
				return err
			}
		}
	}, web.Reconnect(nil))
	say("socket given up", err)
}

func main() {
	ctx := context.Background()
	base := os.Args[1]
	say := func(what string, v ...any) { fmt.Println(append([]any{what + ":"}, v...)...) }

	if len(os.Args) > 2 {
		inPage(ctx, os.Args[2], say)
		select {} // a page's program goes on
	}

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
	sockets(ctx, say)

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
	web.SetServer("http://127.0.0.1:1")
	err = talk.Call(ctx, hello{}, func(context.Context, *web.Conn[said, said]) error { return nil })
	say("socket unreachable", errors.Is(err, web.Unavailable))
	web.SetServer(strings.Replace(base, "/app/", "/stripped/", 1))
	err = talk.Call(ctx, hello{}, func(context.Context, *web.Conn[said, said]) error { return nil })
	say("socket not passed", errors.Is(err, web.Unavailable), err)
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
		tela.UseMount(func() func() {
			defer func() { say("a socket in an effect", recover()) }()
			_ = talk.Call(ctx, hello{}, func(context.Context, *web.Conn[said, said]) error { return nil })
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
