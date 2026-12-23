# Recipe: web

Questions: server data; one app in a browser and on a desktop; errors; sign-in; live updates; server-made pages; deploying; testing.

Package `web` has functions that the screens call and the server runs. Declare each once, in a file both sides have; `examples/board` in the repository is a whole app.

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
	SignIn      = web.Mutation[string, web.None]("auth.signin") // web.None: nothing to send or answer
)
```

Answer them in a file the browser's program leaves out, database and all:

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
			return Note{}, &web.Error{Code: web.Invalid, Message: "Check the form", Fields: map[string]string{"Title": "Write a title"}}
		}
		return Note{2, n.Title}, nil
	})
	NoteChanges.Handle(func(ctx context.Context, _ web.None, send func(int64) error) error {
		<-ctx.Done() // send(id) on each change, until the client leaves
		return ctx.Err()
	})
}
```

Screens use hooks with TanStack Query's names; equal queries share one call.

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
		for _, err := range NoteChanges.Call(ctx, web.None{}, web.Reconnect(nil)) {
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

- **`UseQuery` options:** `StaleTime(d)` (default 0: asks again on mount and on focus), `Enabled(cond)`, `RefetchInterval(d)`, `KeepPreviousData()`. Results: `Data`, `Err` (Data stays), `IsPending` (nothing yet), `IsFetching`, `IsPlaceholder`, `Refetch`.
- **`UseMutation` options:** `Invalidates(queries...)`; `Resets()` for signing in and out, which forgets every answer at once; `Optimistic(ListNotes, func(old []Note, f Filter, n NewNote) []Note {...})` shows the change at once, until a failure (copy `old`). `Mutate`'s callback does not run if its component left the screen: mutate in a parent that stays.
- **Without a hook:** `ListNotes.Call(ctx, f)` waits: use a `UseGo`, `UseAsync` or goroutine.

**Where a call goes:** the page's server in a browser; the handler itself in a program that has it (a desktop app, a test). Desktop client: `if !web.InBrowser { web.SetServer("https://example.com") }` before `web.Main`, whose server ignores it. A handler's calls carry no cookies.

**Errors.** `web.Errorf(web.Conflict, "...")`, a `*web.Error` or a code alone (`web.NotFound`) reach the screen (`errors.Is`). Others, and panics, are logged; the client reads "internal error".

**One package main** (`tela new -template web`) with `func main() { web.Main(App) }` runs the app in a browser, is the server as `myapp serve` or the program of `tela build -web` (`myapp-server`, linux/amd64 or `-server os/arch`), and else opens a window. `tela dev -web` rebuilds on save. A server file's `init` also runs in the desktop app and in tests: open databases when first used (`sync.OnceValue`).

**Deploy:** `./myapp-server -addr 127.0.0.1:8080` behind a proxy that has the certificate and passes `Host` (nginx: `proxy_set_header Host $host`). Settings come from the environment, not arguments. Under a path, passed as it came: `web.BasePath("/app/")`.

**Pages.** The server renders each `router` path as HTML with the answers of its `UseQuery` calls; effects and `UseAsync` do not run there. A screen without handlers or effects has no program; one handler anywhere, also in a wrapper around the router such as `kit.Toaster`, adds it (about 5 MB). Navigate with `router.Link` and test with `ExpectNoProgram`. `web.Head{Title, Description, Image, Canonical, Status, NoIndex, MaxAge}` anywhere in a screen describes it; `MaxAge` keeps a page that is the same for everyone. `*` and a `web.NotFound` answer are a 404; `router.Navigate{To: "/signin"}` is a redirect.

**The server's options,** in that `init`: `web.Configure(web.CSP("connect-src", "https://api.example.com"), web.Handle("POST /hooks/pay", h))`, also `BasePath`, `Header`, `TrustOrigins`. For your own mux: `web.Handler(web.Site(files), web.Pages(App))`. Who may call is yours: `web.Use`; whose data the request names, each handler checks. HTTP: `web.Request(ctx)`, `web.SetCookie(ctx, c)`. Per function: `web.Timeout(d)` (30 s; streams none), `web.MaxRequest(n)` (1 MB), `web.MaxAge(d)`. Files: `web.Handle`, and `web.Fetch` on the client.

**Only one side:** `if web.InBrowser {...}` (a constant), or a `//go:build js` file; tests of the server's code need `!js`. In a browser `os` is its storage, there is one thread, and no secrets, trays, global shortcuts, native menus, audio or system fonts. Keep `net/http` (1.8 MB) and what does not build for `GOOS=js` (`modernc.org/sqlite`) in the server's files.

**Testing.** The program's handlers answer, or the test's own:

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

Fakes belong to that app, so tests may run in parallel. Test who may call what over HTTP: `httptest.NewServer(web.Handler())`, then `web.SetServer(url, web.HTTPClient(&http.Client{Jar: jar}))` per person (global: no `t.Parallel`; `""` undoes it). `telatest.OpenPage(t, web.Handler(web.Pages(App)), "/notes")` asks for a page: `Status`, `Title`, `Links`, `ExpectText`, `ExpectNoProgram`, `Start(App)`.

## Common mistakes

- **No answer.** Symptom: "has no handler in this program and no server is set". Cause: the file that calls `Handle` is not linked, or a desktop client did not call `web.SetServer`. Fix: import the package, or set the server. (lint: no)
- **A field arrives empty.** Symptom: it is zero on the other side. Cause: not exported, or `json:"-"`. Fix: export it. (lint: no)
- **Sessions that end.** Symptom: a restart signs everyone out. Cause: `Sessions.Keys` is empty. Fix: set the secret in the environment. (lint: no)
