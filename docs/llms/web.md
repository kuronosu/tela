# Recipe: web

Questions: how a screen gets data from a server; how one app runs in a browser and on a desktop; errors from the server; sign-in; live updates; how the server makes the pages; how to develop, secure, deploy and test it.

Package `web` has functions that the screens call and the server runs. Declare each once, in a file both sides have. The repository's `examples/board` is a whole app with all of this.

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
	ListNotes   = web.Query[Filter, []Note]("notes.list")       // reads: GET, repeated if the network fails
	AddNote     = web.Mutation[NewNote, Note]("notes.add")      // changes: POST, never repeated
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

Screens use hooks with TanStack Query's names. Those that ask the same share one call.

```go
package notebook

import (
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
		problem = cmpOr(e.Fields["Title"], e.Message)
	}
	return Div(Class("p-4 space-y-2"),
		If(notes.IsPending, Text("Loading...")),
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

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
```

- **`UseQuery` options:** `StaleTime(d)` (default 0: asks again on mount and when the window or tab gets the focus back, showing what it has meanwhile), `Enabled(cond)`, `RefetchInterval(d)`, `KeepPreviousData()` for pages and search. Results: `Data`, `Err` (Data stays), `IsPending` (nothing yet), `IsFetching`, `IsPlaceholder`, `Refetch`.
- **`UseMutation` options:** `Invalidates(queries...)`; `Resets()` for signing in and out, which forgets every answer at once (`Invalidates` shows the last user's until the new ones come); `Optimistic(ListNotes, func(old []Note, f Filter, n NewNote) []Note {...})` shows the change at once and takes it back on failure (copy `old`, do not write to it).
- **Without a hook:** `ListNotes.Call(ctx, f)` waits, so call it in a `UseGo`, a `UseAsync` or a goroutine.

**Where a call goes:** the page's server in a browser; the handler itself in a program that has it (a desktop app with its own backend, a test); the server of `web.SetServer("https://notes.example.com")`, called in `main`, for a desktop client. Values cross as JSON on every way: exported fields only.

**Errors.** `web.Errorf(web.Conflict, "...")`, a `*web.Error` or a code alone (`web.NotFound`) reach the screen; test with `errors.Is(err, web.NotFound)`. Any other error or panic is logged on the server, and the client reads "internal error" with a reference.

**One package main** (`tela new -template web` starts one) with `func main() { web.Main(App) }`: in a browser it runs the app, as `myapp serve` or the program of `tela build -web` it is the server, else a window. `tela dev -web` rebuilds and restarts both sides; `tela build -web` writes `myapp-server`, a linux/amd64 program with the site in it (`-server linux/arm64`), to run with `-addr :8080` behind a proxy with the certificate. Open databases when first used (`sync.OnceValue`): a server file's `init` also runs in the desktop app and in tests.

**Pages.** The server renders the `router` path of each request as HTML, with the answers of its `UseQuery` calls; the program starts with them, without a loading state or a second request, and a screen without handlers or effects has no program at all. Effects and `UseAsync` do not run there. `web.Head{Title, Description, Image, Canonical, Status, NoIndex, MaxAge}` anywhere in a screen describes it (the Title is the window's too); `MaxAge` keeps a page that is the same for everyone. The route `*` and a `web.NotFound` answer are a 404; `router.Navigate{To: "/signin"}` is a redirect.

**The server's options,** in that `init`: `web.Configure(web.CSP("connect-src", "https://api.example.com"), web.Handle("POST /hooks/pay", h))`, also `BasePath`, `Header`, `TrustOrigins`. For your own mux: `web.Handler(web.Site(files), web.Pages(App))`. Cross-origin calls, oversized requests and panics are handled; who may call is yours: `web.Use`. `web.Request(ctx)` and `web.SetCookie(ctx, c)` reach HTTP. Per function: `web.Timeout(d)` (30 s; a stream has none), `web.MaxRequest(n)` (1 MB), `web.MaxAge(d)`. Its settings come from the environment: it refuses arguments other than `-addr` and `-site`. The proxy in front passes `Host` (nginx: `proxy_set_header Host $host`); under a path, `web.BasePath("/app/")` and the path as it came.

**Files:** `web.Handle`, and `web.Fetch(ctx, "/files/a.pdf")` on the client. Do not import `net/http` in code the browser runs: it adds 1.8 MB.

**Only one side:** `if web.InBrowser {...}` (a constant), or a `//go:build js` file. Tests and anything else that use the server's code need `//go:build !js`.

**Page or program:** a screen without handlers or effects is a page of a few kB; one handler anywhere in it, also in a wrapper around the router such as `kit.Toaster`, adds the program (about 5 MB on the wire). Put wrappers around the screens that use them, navigate with `router.Link`, and keep it so with `ExpectNoProgram`, which names what asks for the program. `router.Router.Initial` starts a desktop window elsewhere than `/`: set it only `if !web.InBrowser`.

**In a browser** `os` works on files in the browser's storage; `desktop.SetSecret`, trays, global shortcuts and native menus answer `ErrUnsupported`; audio has no device; goroutines share one thread; fonts are the app's and Tela's, never the system's. A package that does not build for `GOOS=js` (`modernc.org/sqlite`) is imported by the server's files only.

**Testing.** The handlers of the program answer, or the test's own:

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

Fakes belong to that app, so tests may run in parallel. Test who may call what over HTTP, with cookies for each person (`web.SetServer` is for the whole program: no `t.Parallel`):

```go
package notebook

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"github.com/kuronosu/tela/web"
)

func TestStranger(t *testing.T) {
	server := httptest.NewServer(web.Handler())
	t.Cleanup(func() { server.Close(); web.SetServer("") })
	jar, _ := cookiejar.New(nil)
	web.SetServer(server.URL, web.HTTPClient(&http.Client{Jar: jar}))
	if _, err := ListNotes.Call(context.Background(), Filter{}); !errors.Is(err, web.Unauthorized) {
		t.Errorf("a stranger: %v", err)
	}
}
```
 `page := telatest.OpenPage(t, web.Handler(web.Pages(App)), "/notes")` asks the server for a page: `Status`, `Title`, `Links`, `ExpectText`, `ExpectNoProgram`, and `Start(App)`.

## Common mistakes

- **No answer.** Symptom: "has no handler in this program and no server is set". Cause: the file that calls `Handle` is not linked (another package, a build constraint), or a desktop client did not call `web.SetServer`. Fix: import the package, or set the server. (lint: no)
- **Anyone changes anyone's data.** Symptom: a signed-in user reads or changes another's by sending its ID. Cause: `web.Use` checked only that there is a session. Fix: each handler checks that what the request names is the caller's. (lint: no)
- **The `Mutate` callback never runs.** Symptom: a dialog stays open or a form keeps its text. Cause: the component left the screen first, as when an optimistic change moves its card elsewhere. Fix: `web.UseMutation` in a parent that stays. (lint: no)
- **A field arrives empty.** Symptom: the server, or the screen, sees its zero value. Cause: it is not exported, or has the tag `json:"-"`. Fix: export it. (lint: no)
- **Sessions that end.** Symptom: everyone is signed out when the server restarts. Cause: `Sessions.Keys` is empty, so the server made a key up. Fix: set the secret in the environment. (lint: no)
