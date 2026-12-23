# Web Apps

A Tela app also runs in a browser, from the same code: a page of text, a whole
app, or an app with its server. Package `web` joins the two sides (ADR-350,
ADR-351, ADR-355).

- [Which one do you need](#which-one-do-you-need)
- [An app with a server](#an-app-with-a-server)
- [Functions](#functions)
- [Pages](#pages)
- [Users](#users)
- [Before the program starts](#before-the-program-starts)
- [Developing](#developing)
- [Deploying](#deploying)
- [The desktop app](#the-desktop-app)
- [Testing](#testing)
- [Limits](#limits)

## Which one do you need

| You have | You write | You get |
|---|---|---|
| Pages of text: a landing page, docs | `tela.App`, `tela.Main` | `tela build -web` writes HTML and CSS, about 5 kB a page, no program ([Simple pages](CLI#simple-pages)) |
| An app that needs no server, or talks to another's | The same | A folder for any static host: the pages, and the program that takes them over |
| An app with data | `web.Main` and a file of the server | `tela build -web` writes one program, the server, with all of it inside |

In all three, a screen that needs no program is sent without one. The build and
the server's log say what on a page needs it.

## An app with a server

`tela new -template web myapp` makes a small one. All of it is one
`package main`:

```go
// app.go: the app, on both sides.
package main

type Post struct{ Slug, Title, Text string }

var GetPost = web.Query[string, Post]("posts.get")

var App = tela.App{
	Title:     "Blog",
	RootClass: "bg-background text-foreground",
	Fonts:     []tela.Font{inter.Sans},
	Root: router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: tela.C(Home)},
		router.Route{Path: "/posts/:slug", Element: tela.C(PostPage)},
	)},
}

func main() { web.Main(App) }

func PostPage() tela.Node {
	post := web.UseQuery(GetPost, router.UseParams()["slug"])
	if post.Err != nil {
		return P(Text(post.Err.Error()))
	}
	return Div(web.Head{Title: post.Data.Title, MaxAge: time.Minute},
		H1(Text(post.Data.Title)), P(Text(post.Data.Text)))
}
```

```go
// server.go: what the browser never gets.
//go:build !js

package main

func init() {
	GetPost.Handle(func(ctx context.Context, slug string) (Post, error) {
		return db().Post(ctx, slug) // web.NotFound when there is none
	})
	web.Configure(web.Header("Strict-Transport-Security", "max-age=31536000"))
}
```

`web.Main` runs the app in the browser, its server in the program that `tela
build -web` writes (or with the argument `serve`), and a window otherwise.
Split the package when it grows: only `main` has to be in it.

The `init` functions of the server's files run in the desktop app and in tests
too. Open the database when it is first asked for, not in `init`:

```go
var db = sync.OnceValue(func() *Store { return open(os.Getenv("DATABASE")) })
```

## Functions

`web.Query` reads, `web.Mutation` changes something, `web.Stream` goes on. The
screens show them with `web.UseQuery` and `web.UseMutation`, which have TanStack
Query's names. The [package documentation](https://pkg.go.dev/github.com/kuronosu/tela/web)
and the recipe [`llms/web.md`](https://github.com/kuronosu/tela/blob/main/docs/llms/web.md)
have the options, errors, sessions and uploads.

## Pages

The server makes the page of every address: it starts the `router` there, runs
the handlers of the queries that the screen shows, with the cookies of the
request, and writes the result as HTML. A visitor reads it before any program
is there, and so do search engines.

- **A page that needs no program has none**, also when its text came from a
  database. The blog above is HTML and CSS.
- **When it needs one**, the answers go in the page. The program starts with
  them: it shows no loading state and asks for nothing twice.
- **A query that takes too long** (3 seconds for the whole page) or fails
  leaves its loading or error state in the page, and the program asks again.
  Such a page is never kept for others, whatever its `MaxAge`.

`web.Head`, anywhere in a screen, says what the page is: `Title` (the window's
and the tab's too), `Description`, `Image` for previews, `Canonical`, `NoIndex`,
`Status` and `MaxAge`.

| Answer | When |
|---|---|
| 200 | The screen was made |
| 404 | No route has the address, the route is `*`, or a query of the screen answered `web.NotFound` |
| 302 | The screen shows `router.Navigate{To: "/sign-in"}` |
| Another one | `web.Head{Status: 410}` |

**Caching.** A page is made for each request, and the browser is told to ask
whether it changed. With `MaxAge` the server makes it once in that time, and
caches such as a CDN keep it too; an old copy is served while a new one is made,
or cannot be made, for as long again.
A page whose handlers read the session or the request is the visitor's own: it
is never kept, whatever `MaxAge` says, and the log says so. It is compressed when
your own pages or the visitor asked for it, and sent whole when another site did,
which could otherwise guess at what it has from its length. If a proxy in front
compresses, it does not know that rule: let the server do it.

`web.Pages(App)` is the same for a server of your own:
`web.Handler(web.Site(files), web.Pages(App))` is an `http.Handler`.

## Users

`web.Sessions[User]{}` keeps the user in an encrypted cookie. A page reads it as
any call does:

```go
me, here := web.UseQuery(Me, web.None{}), router.UseLocation()
if errors.Is(me.Err, web.Unauthorized) {
	return router.Navigate{To: "/sign-in?next=" + url.QueryEscape(here.Path)}
}
```

On the server that is a redirect, before anything of the screen is sent; in the
running app it is a move that Back does not return to. Sign in and out with
`web.UseMutation(SignIn, web.Resets())`, which forgets what the last user saw.

## Before the program starts

A program is 4 to 6 MB, so a page is there first. In that time its links work.
What a visitor types in a field, the focus and the selection are given to the
program when it takes over, and the last button pressed is pressed then, once.
An element is recognized by its place and its words; when that is not certain,
the press is dropped.

A form needs the program: `OnSubmit` is Go code of the browser's side.

## Developing

```bash
tela dev -web .
```

builds both sides on every save, starts the server again and reloads the page
with the state of the app kept. Requests wait for the server meanwhile, users
stay signed in, and an error of either side is a panel over the page. What the
server only had in its memory is gone: keep data in a file or a database.
`tela run -web .` runs both once.

## Deploying

```bash
tela build -web .                       # blog-server, for linux/amd64
tela build -web -server linux/arm64 .
./blog-server -addr :8080               # or the port of $PORT
```

The program needs nothing beside it, no libc either, so it runs in an empty
container:

```dockerfile
FROM scratch
COPY blog-server /
ENTRYPOINT ["/blog-server"]
```

It speaks HTTP: put it behind what has the certificate (Caddy, nginx, the
platform's proxy), which has to pass the `Host` header (in nginx,
`proxy_set_header Host $host;`): a server that is asked for `localhost` from its
own computer, without a header such as `X-Forwarded-For`, takes the visitor for
its developer, and a session's cookie for one that needs no https. Set the keys
of `web.Sessions` from the environment, or everyone is signed out at each start.
`tela build -web -server none` writes the site's folder instead, for a server that
you build yourself: `go build .`, then `./blog serve -site blog-web`.

## The desktop app

`tela build` makes the desktop app of the same package, with the handlers in it.
To make it a client of the deployed server, say so before `web.Main`:

```go
func main() {
	if !web.InBrowser {
		web.SetServer("https://blog.example.com")
	}
	web.Main(App)
}
```

This `main` is right in the three programs that it makes. In the desktop app,
every call goes to that server, which keeps its cookies apart from any other's.
In the browser the calls go where the page came from. The server that `web.Main`
runs ignores `SetServer` and answers its own functions; one that you run
yourself with `web.ListenAndServe` or `web.Handler` must not call it with its
own address.

A handler may call the functions of another server, with `SetServer` in a server
of your own. It does so as your program and not as the visitor: no cookie goes
with the call and none is kept, so pass who asks in the request.

## Testing

`telatest.Mount` runs the app with its handlers, or with `web.WithFakes`.
`telatest.OpenPage` asks the server for a page:

```go
func TestPost(t *testing.T) {
	page := telatest.OpenPage(t, web.Handler(web.Pages(App)), "/posts/tea")
	page.ExpectText("Green tea")
	page.ExpectNoProgram()
	if page.Status != 200 || page.Title != "Green tea" {
		t.Errorf("%d %q", page.Status, page.Title)
	}
}
```

`page.Start(App)` starts the app in the page, as a browser does.

## Limits

- Effects and `UseAsync` do not run on the server; `web.UseQuery` does.
- The first render decides whether a page needs a program: a handler anywhere in
  it does, and so does most of `kit`'s controls.
- The language and the color scheme of a page are the app's: the server does not
  read `Accept-Language`. With `dark:` classes a page follows the visitor's
  scheme.
- Pages are made one after another, about 0.4 ms for a page of text and 27 ms
  for a full dashboard. Give what is the same for everyone a `MaxAge`.
