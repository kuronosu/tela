# Recipe: web

Questions: server data; one app in a browser and on a desktop; errors; sign-in; live updates; pages; deploying; testing.

Screens call functions that the server runs. Declare each once, in a file both sides have (whole app: `examples/whiteboard`).

```go
package notebook

import "github.com/kuronosu/tela/web"

type Note struct {
	ID    int64
	Title string
}
type Filter struct{ Folder string }
type NewNote struct{ Folder, Title string }

var (
	ListNotes   = web.Query[Filter, []Note]("notes.list")       // GET, repeated on failure
	AddNote     = web.Mutation[NewNote, Note]("notes.add")      // POST, never repeated
	NoteChanges = web.Stream[web.None, int64]("notes.changes")  // goes on
	SignIn      = web.Mutation[string, web.None]("auth.signin") // None: nothing
)
```

Answer them in a server file:

```go
//go:build !js

package notebook

import (
	"context"
	"os"

	"github.com/kuronosu/tela/web"
)

type User struct{ Name string }
type userKey struct{}

var sessions = web.Sessions[User]{Keys: []string{os.Getenv("SESSION_KEY")}} // openssl rand -hex 32

func init() {
	web.Use("notes.*", func(ctx context.Context, name string, next func(context.Context) error) error {
		u, ok := sessions.Get(ctx)
		if !ok {
			return web.Unauthorized
		}
		return next(context.WithValue(ctx, userKey{}, u))
	})
	SignIn.Handle(func(ctx context.Context, name string) (web.None, error) {
		return web.None{}, sessions.Set(ctx, User{name}) // after checking a password
	})
	ListNotes.Handle(func(ctx context.Context, f Filter) ([]Note, error) {
		return []Note{{1, "Milk"}}, nil // the database's, of ctx's user
	})
	AddNote.Handle(func(ctx context.Context, n NewNote) (Note, error) {
		if n.Title == "" {
			return Note{}, &web.Error{Code: web.Invalid, Fields: map[string]string{"Title": "Write a title"}}
		}
		return Note{2, n.Title}, nil
	})
	NoteChanges.Handle(func(ctx context.Context, _ web.None, send func(int64) error) error {
		<-ctx.Done() // send(id) on each change until then
		return ctx.Err()
	})
}
```

Hooks are named as TanStack Query's; equal queries share a call.

```go
package notebook

import (
	"cmp"
	"context"
	"errors"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/web"
)

func Notes() tela.Node {
	title, setTitle := tela.UseState("")
	notes := web.UseQuery(ListNotes, Filter{Folder: "home"})
	add := web.UseMutation(AddNote, web.Invalidates(ListNotes))
	tela.UseGo(func(ctx context.Context) {
		for _, err := range NoteChanges(ctx, web.None{}, web.Reconnect(nil)) {
			if err == nil {
				ListNotes.Invalidate() // asks again if a screen shows it
			}
		}
	}, tela.Once)

	problem := ""
	if e, ok := errors.AsType[*web.Error](add.Err); ok {
		problem = cmp.Or(e.Fields["Title"], e.Message)
	}
	return Div(Class("p-4 space-y-2"),
		If(notes.Err != nil, kit.Button{Children: Text("Try again"), OnClick: notes.Refetch}),
		Map(notes.Data, func(n Note) tela.Node { return P(Key(n.ID), Text(n.Title)) }),
		Input(AriaLabel("Title"), Bind(title, setTitle)), Text(problem),
		kit.Button{Children: Text("Add"), Disabled: add.IsPending, OnClick: func() {
			add.Mutate(NewNote{"home", title}, func(_ Note, err error) {
				if err == nil {
					setTitle.Set("")
				}
			})
		}})
}
```

- **`UseQuery` options:** `StaleTime(d)` (0: asks again on mount and focus), `Enabled(cond)`, `RefetchInterval(d)`, `KeepPreviousData()`. Results: `Data`, `Err` (Data stays), `IsPending` (no Data yet), `IsFetching`, `IsPlaceholder`, `Refetch`.
- **`UseMutation` options:** `Invalidates(queries...)`; `Resets()`, to sign in and out, forgets every answer; `Optimistic(ListNotes, func(old []Note, f Filter, n NewNote) []Note {...})` shows it until a failure (copy `old`). `Mutate`'s callback does not run if its component left.
- **Without a hook:** call it as any func, `notes, err := ListNotes(ctx, f)`. It waits: do it in `UseGo` or `UseAsync`, not in a handler (panics).

**Both ways, many times a second**: `var Live = web.Socket[Req, In, Out]("board.live")`; server `Live.Handle(func(ctx, r Req, c *web.Conn[Out, In]) error {...})`; client, in `UseGo`, `Live(ctx, r, func(ctx, c *web.Conn[In, Out]) error {...}, web.Reconnect(nil))`. It closes when either func returns. Loop on `v, err := c.Receive()` and return its error. `c.Send(v)` waits: send on another goroutine; a handler leaves it the last value in a channel of one (`select { case <-latest: default: }; latest <- v`).

**Where a call goes:** the page's server in a browser; else the handler in the program (a desktop app, a test). Desktop client: `if !web.InBrowser { web.SetServer("https://example.com") }` before `web.Main`. A handler's calls carry no cookies.

**Errors.** `web.Errorf(web.Conflict, "...")`, a `*web.Error` or a code (`web.NotFound`) reach the screen (`errors.Is`). Others, and panics, are logged; the client reads "internal error".

**One package main** (`tela new -template web`) with `func main() { web.Main(App) }` is the app in a browser, the server as `myapp serve` or as built by `tela build -web` (`myapp-server`, linux/amd64 or `-server os/arch`), and else a window. `tela dev -web` rebuilds on save. A server file's `init` also runs in the desktop app and tests: open databases when first used (`sync.OnceValue`).

**Deploy:** `./myapp-server -addr 127.0.0.1:8080` behind a proxy with the certificate that passes `Host` (nginx: `proxy_set_header Host $host`; for sockets `Upgrade` and `Connection` too).

**Pages.** The server renders each `router` path as HTML with the answers of its `UseQuery` calls; effects and `UseAsync` do not run there. A screen without handlers or effects has no program (5 MB); a wrapper such as `kit.Toaster` has them. `web.Head{Title, Description, Image, Canonical, Status, NoIndex, MaxAge}` in a screen describes it; `MaxAge` is for a page that all see alike. `*` and a `web.NotFound` answer are a 404; `router.Navigate{To: "/signin"}` redirects.

**Forms without a program:** `Form(web.SubmitTo(add), Input(Name("title")), Button(Text("Add")))`: a flat request, by JSON name; no `Bind` or `OnSubmit`. Show `add.Err`; go on with `if add.IsSuccess { return router.Navigate{To: "/done"} }`.

**Options,** in that `init`: `web.Configure(web.CSP("connect-src", "https://api.example.com"), web.Handle("POST /hooks/pay", h))`, also `BasePath`, `Header`, `TrustOrigins`. Own mux: `web.Handler(web.Site(files), web.Pages(App))`. Who may call: `web.Use`; whose data the request names, each handler checks. HTTP: `web.Request(ctx)`, `web.SetCookie(ctx, c)`. Per function: `web.Timeout(d)` (30 s; streams, sockets none), `web.MaxRequest(n)` (1 MB; per socket message), `web.MaxAge(d)`. Files: `web.Handle` and `web.Fetch`.

**One side:** `if web.InBrowser {...}` (a constant), or a `//go:build js` file; tests of server code need `!js`. A browser has one thread, its storage as `os`, and no secrets, trays, native menus or system fonts. Keep `net/http` (1.8 MB) and what does not build for `js` (`modernc.org/sqlite`) in server files.

**Testing:**

```go
package notebook

import (
	"context"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

func TestNotes(t *testing.T) {
	app := telatest.Mount(t, web.WithFakes(tela.C(Notes),
		ListNotes.Fake(func(context.Context, Filter) ([]Note, error) { return []Note{{1, "Milk"}}, nil }),
		AddNote.Fake(func(context.Context, NewNote) (Note, error) { return Note{}, web.Errorf(web.Forbidden, "not yours") }),
		NoteChanges.Fake(func(context.Context, web.None, func(int64) error) error { return nil })))
	app.ExpectText("Milk")
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("not yours")
}
```

Who may call what, over HTTP: `httptest.NewServer(web.Handler())`, then `web.SetServer(url, web.HTTPClient(&http.Client{Jar: jar}))` per person (global: no `t.Parallel`; `""` undoes it). `telatest.OpenPage(t, web.Handler(web.Pages(App)), "/notes")` gets a page: `Status`, `Title`, `Links`, `ExpectText`, `ExpectNoProgram`, `Start(App)`.

## Common mistakes

- **No answer.** Symptom: "has no handler in this program". Cause: the file that calls `Handle` is not linked, or a desktop client did not call `web.SetServer`. Fix: import it, or set the server. (lint: no)
- **A field arrives empty.** Symptom: it is zero. Cause: not exported, or `json:"-"`. Fix: export it. (lint: no)
- **Sessions that end.** Symptom: a restart signs everyone out. Cause: `Sessions.Keys` is empty. Fix: set them. (lint: no)
