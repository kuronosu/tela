# Web Apps

A Tela app also runs in a browser, from the same code: a page of text, a whole
app, or an app with its server. Package `web` joins the two sides.

- [Which one do you need](#which-one-do-you-need)
- [An app with a server](#an-app-with-a-server)
- [Functions](#functions)
- [Pages](#pages)
- [Forms](#forms)
- [Users](#users)
- [Before the program starts](#before-the-program-starts)
- [Desktop and browser](#desktop-and-browser)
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

In all three, a screen that needs no program is sent without one.
[`examples/whiteboard`](https://github.com/kuronosu/tela/tree/main/examples/whiteboard) is
an app with a server: what several people draw at once, live, in a browser and in a window.

**A page or a program?** Decide for each address:

| | Without a program | With the program |
|---|---|---|
| For | What people read and leave: a landing page, docs, a public record, a contact form | Where people work: editors, menus, drag and drop, live data |
| A visitor downloads | A few kB of HTML and CSS, and a font | About 5 MB more (7 with gzip) |
| It can have | Text, links (`router.Link`, `A(Href(...))`), images, `dark:`, `md:` and `hover:` classes, data that the server read, [forms](#forms) that it takes | Handlers, effects, `UseAsync`, most of `kit`'s controls |

One handler anywhere in the first render of a screen makes its page one with a
program, and so does most of `kit`'s controls. So a
component with handlers around the whole router, such as `kit.Toaster` or a
theme switch, gives the program to every page: put it around the screens that
use it. A test says what on a page needs the program
(`ExpectNoProgram`, [Testing](#testing)), and so do `tela build -web`, which
lists the pages that need the program and why, and the log of a server that has
none (`go run . serve`).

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

| Function | For | Over HTTP |
|---|---|---|
| `web.Query` | Reading | GET, repeated on failure |
| `web.Mutation` | Changing something | POST, never repeated |
| `web.Stream` | Values from the server, as they come | One request that goes on |
| `web.Socket` | Values both ways, many times a second | A WebSocket |

Each declares a Go function of the types you give it, and a goroutine calls it as
any other: in a `tela.UseGo`, in another handler, in a test. The compiler checks
the request and the result:

```go
post, err := GetPost(ctx, "green-tea") // post is a Post
```

A call takes one value besides `ctx`: a struct for several, `web.None{}` for
none. It waits for the answer, so a handler of the screen, such as `OnClick`,
does not call it. Give the variable itself to `web.UseQuery` and to the other
functions of `web`: a func of yours with the same types compiles there, and
panics when it runs.

The screens show the first two with `web.UseQuery` and `web.UseMutation`, which
have TanStack Query's names, and a stream with [`web.UseStream`](#a-stream-on-the-screen). The function given to `Mutate` is not called when
its component is gone; `web.OnSettled`, an option of `UseMutation`, is. The
[package documentation](https://pkg.go.dev/github.com/kuronosu/tela/web)
and the recipe [`llms/web.md`](https://github.com/kuronosu/tela/blob/main/docs/llms/web.md)
have the options, errors, sessions and uploads.

A function is open to whoever can reach the server: check in its handler, or
with `web.Use` for every name that matches a pattern. A session says who calls;
whether the thing that the request names is theirs is the handler's to check,
since the client chose the ID.

## Live: a stream or a socket

**Take a stream** when the server has the news: a list that others change, a
progress, a notification. What the client says goes by mutations. It is plain
HTTP, so a proxy needs no setting for it.

**Take a socket** when the client speaks many times a second: the pointers of the
others on a board, a game, a drawing. A mutation for each waits for the one
before, so they are as many a second as the network has round trips:

| Round trip | Stream and mutations | Socket |
|---|---|---|
| 0 ms | 60 updates/s, 616 bytes each | 60 updates/s, 118 bytes each |
| 100 ms | 10 updates/s | 59 updates/s |
| 200 ms | 5 updates/s | 58 updates/s |

(A pointer that moves 60 times a second, seen by one other client.)

### A stream on the screen

`web.UseStream` listens while its component is on the screen:

```go
var Prices = web.Stream[Symbol, Price]("prices.watch") // both sides

func Ticker(symbol Symbol) tela.Node {
	price := web.UseStream(Prices, symbol)
	return Div(
		Textf("%.2f", price.Last.Amount),
		If(price.Err != nil, P(Textf("%v", price.Err))),
	)
}
```

`Last` is the last event. To get each of them, give it a function, which runs on
the UI thread: `func(m Msg) { chat.Add(m) }`, or
`func(int64) { ListNotes.Invalidate() }` for a query that the news makes old.

| | `IsConnected` | `Err` | `Last` |
|---|---|---|---|
| Calling the server | false | nil | the zero value |
| The server let it in, with or without events | true | nil | the last event |
| The connection was lost; it calls again by itself, after a second at first and up to 30 | false | `web.Unavailable` | stays |
| The handler failed, such as with `web.Unauthorized`: the stream is over | false | that error | stays |
| The handler returned nil: the stream is over | false | nil | stays |

- **Events sent while it was not connected are lost**: send first how things are.
- **Another request** ends the call and starts one, with `Last` empty again. To
  call again after an error, give the component another `Key`.
- **Each component has a call of its own.** Call it once, above those that show
  it: over HTTP/1.1 a browser opens six connections to a server and no more.
- **The answer begins before the handler runs**, so that the screen knows it is
  connected: set a cookie in a middleware (`web.Use`). An error of the middleware
  has its HTTP status; one of the handler goes in an answer with the status 200.

In a test, the function that `Prices.Fake` takes sends the events.

### A socket

```go
var Cursors = web.Socket[BoardID, Point, Cursor]("board.cursors") // both sides

// The server. The socket closes when the function returns.
Cursors.Handle(func(ctx context.Context, board BoardID, c *web.Conn[Cursor, Point]) error {
	others, leave := join(ctx, board) // a channel of what the others do
	defer leave()
	go func() {
		for cursor := range others {
			if c.Send(cursor) != nil {
				return
			}
		}
	}()
	for {
		at, err := c.Receive()
		if err != nil {
			return err // the client left
		}
		tell(ctx, board, at)
	}
})
```

The client is the same with the types the other way: `Cursors(ctx, board,
func(ctx context.Context, c *web.Conn[Point, Cursor]) error {...}, web.Reconnect(nil))`,
on a goroutine (`tela.UseGo`). With `web.Reconnect` the function runs again after
a lost connection, so it starts by saying what the server must know.

- **Receive all the time**, on a goroutine that does nothing slow, and send on
  another. What waits for a minute without a `Receive` ends the socket.
- **`Send` waits** when the network does not take more, so a handler of the
  screen does not send (a browser has one thread): it leaves the last position in
  a channel of one for the goroutine that sends. The
  [example of `SocketFunc`](https://pkg.go.dev/github.com/kuronosu/tela/web#example-SocketFunc)
  does it.
- **Who may open one** is decided once, by `web.Use` and the handler, with the
  cookies of the request: a session that ends later does not close it. A page of
  another origin is refused, as for every function.
- **A client that vanished** is noticed in under a minute: the server asks each
  15 seconds whether it is there.
- **Cookies** go with the answer that opens the socket. The handler runs after
  it, so it cannot set one: a mutation, or the middleware, can.
- A page that calls the sockets of another server names it in its policy with
  both schemes: `web.CSP("connect-src", "https://api.example.com", "wss://api.example.com")`.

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
A page with a form of [`web.SubmitTo`](#forms) is kept by the server alone: it
has a token of each visitor, so it goes out as `private`.
A page whose handlers read the session or the request is the visitor's own: it
is never kept, whatever `MaxAge` says, and the log says so. It is compressed when
your own pages or the visitor asked for it, and sent whole when another site did,
which could otherwise guess at what it has from its length. If a proxy in front
compresses, it does not know that rule: let the server do it.

`web.Pages(App)` is the same for a server of your own:
`web.Handler(web.Site(files), web.Pages(App))` is an `http.Handler`.

With catalogs of package `i18n`, a page that the server makes is in the
visitor's language: the first of the request's `Accept-Language` that the app
has, else its fallback. All of `i18n` follows it while a component is built,
`i18n.T` and `FormatDate` as the hooks, and so do Tela's own labels. A kept page
is kept for each language apart. `i18n.SetLocale` or an `i18n.Provider` wins.
What runs outside a build has the server's language: the functions of
`web.Query`, a goroutine, and a text made once, in a package variable or in
`main`.

A static site has no server to make pages, so a route with parameters lists
the pages that `tela build -web` writes for it:

```go
router.Route{Path: "posts/:slug", Element: tela.C(Post),
	Prerender: []router.Params{{"slug": "tea"}, {"slug": "milk"}}}
```

## Forms

`web.SubmitTo` makes a form send its fields to a mutation. A page with nothing
else to do is sent without the program: the browser sends the form itself, also
with JavaScript off.

```go
type Message struct {
	Email string `json:"email"`
	Text  string `json:"text"`
}

var Contact = web.Mutation[Message, web.None]("contact.send")

func ContactPage() tela.Node {
	send := web.UseMutation(Contact)
	if send.IsSuccess {
		return router.Navigate{To: "/thanks"}
	}
	return Form(web.SubmitTo(send),
		Label(Text("Email "), Input(Name("email"), Type("email"))),
		Label(Text("Message "), Textarea(Name("text"))),
		If(send.Err != nil, P(Text(fmt.Sprint(send.Err)))),
		Button(Disabled(send.IsPending), Text("Send")))
}
```

- **The request** is a struct of strings, numbers, bools and [files](#files); each field gets the
  text of the input with its `Name`, the name in the JSON. A number that is none
  is an error before the handler, which checks the rest: nothing in the page does.
  An empty text is 0, or nil for a pointer to a number, as `*int`.
  (From an `Input` of `Type("number")` a browser sends no such text: it is 0.)
- **What is checked or chosen** is a field too, with a `Name` on the component:

  ```go
  type Order struct {
  	Terms bool   `json:"terms"`
  	Plan  string `json:"plan"`
  	Seats *int   `json:"seats"` // nil when none is chosen
  }

  kit.Field{Label: "I accept the terms", Orientation: kit.Horizontal, Children: kit.Checkbox{Name: "terms"}},
  kit.Field{Label: "Plan", Children: kit.RadioGroup[string]{Name: "plan", DefaultValue: new("free"), Items: plans}},
  kit.Field{Label: "Seats", Children: kit.Select[int]{Name: "seats", Placeholder: "How many", Items: seats}},
  ```

  A `kit.Switch` is as a `kit.Checkbox`. What is not checked or chosen is not sent:
  it is false, `""`, 0 or nil. `Required` is only announced: the handler checks it.
  Without the program they are the browser's own fields with the look of `kit`, and
  Enter on a checkbox sends the form. The list of a select has the look of `kit` and
  the icons of the items in Chromium's browsers (since 135) and in Safari 27; in the
  others, Firefox among them, it is the system's, with the text alone. One of
  your own is `Button(box.Props, Name("terms"), ...)` with
  [`aria.UseCheckbox`](Aria), and shows its state with `checked:` and
  `group-checked:`, since nothing is built again.
- **After an error** the page comes again with `send.Err`, and with what was typed,
  checked and chosen, but for passwords, `ReadOnly` fields and hidden ones.
- **When it worked** the browser goes where `router.Navigate` says, which may be
  made from `send.Data`, else to the same page again, without the result: say
  thanks in another screen. Loading that page again sends nothing.
- **In a running program**, on a desktop too, the same form calls the mutation and
  stays in the page. `OnSubmit` runs before, and `PreventDefault` in it stops it.
- `Bind`, `OnChange` and `OnSubmit` need the program, and so do `Checked`, `Value`,
  `OnCheckedChange` and `OnValueChange` of a checkbox, a radio or a select: leave the
  state to it, with `DefaultChecked` or `DefaultValue`. One without a `Name` needs it
  too. `ExpectNoProgram` says so in a test.

The function is called as any other: `web.Use`, sessions, `web.MaxRequest` and
`web.Timeout` count, and a form of another site is refused: by its origin, and by
a token in the form that a cookie, `__Host-tela-form`, has too. There is nothing to
set up. Without a good token (the cookies were deleted, or are blocked) the function
does not run: the page comes again with what was typed and `send.Err`, a
`web.Forbidden` that says to send it again. A test that posts a form by hand sends
the cookie and the field `_tela` of the page. A proxy that limits
the calls by their address has to count the `POST` of a page too.

### Files

A `web.File` in the request is the file of the `kit.FileInput` with its name:

```go
type Report struct {
	What  string   `json:"what"`
	Photo web.File `json:"photo"`
}

var Send = web.Mutation[Report, web.None]("report.send", web.MaxRequest(10<<20))

// In the form.
kit.Field{Label: "Photo", Children: kit.FileInput{Name: "photo",
	Filters: []desktop.FileFilter{{Name: "Images", Patterns: []string{"*.png", "*.jpg"}}}}},

// In the server.
Send.Handle(func(ctx context.Context, r Report) (web.None, error) {
	photo, err := r.Photo.Open()
	if err != nil {
		return web.None{}, err // nobody chose one, for example
	}
	defer photo.Close()
	...
})
```

- **The limit** is `web.MaxRequest`, for all that the form sends: 1 MB unless the
  function says another. Over it the page comes again with `send.Err` and what was
  typed. A proxy has its own: nginx refuses over 1 MB until its
  `client_max_body_size` says more, with a page of its own.
- **On the server** the files over 1 MB in all are in the folder for temporary
  files (`TMPDIR`) until the handler returns: read them before.
- **Do not trust it.** `Filters` help who chooses and check nothing; `Name` is what
  the visitor's file is called, without folders: look at the content, and save it
  under a name of your own.
- **After an error** the visitor chooses the file again: no page can do it for them.
- **From a program** the file goes in the JSON of the call, a third larger, and both
  ends have it in memory. For large files, or with a progress, send it with
  `web.Fetch` to an `http.Handler` of yours (`web.Handle`). `web.NewFile` makes one
  to call the function without a form, as in a test.

### The same rules in the page and the server

Anyone can call a function, so its handler checks what it got. With the rules in a
method of the request, written for package [`form`](https://pkg.go.dev/github.com/kuronosu/tela/form), the page has them too: [`kit.UseForm`](Kit#forms-that-check-themselves-useform)
shows them while the user writes.

```go
type NewUser struct{ Name string }

func (n *NewUser) Check(e *form.Errors) {
	if n.Name == "" {
		e.Add(&n.Name, "Write your name.")
	}
}

// In the server.
AddUser.Handle(func(ctx context.Context, n NewUser) (User, error) {
	if wrong := form.Check(&n, (*NewUser).Check); wrong.Len() > 0 {
		return User{}, &web.Error{Code: web.Invalid, Fields: wrong.Fields()}
	}
	...
})

// In the page: what only the server knows, such as that a name is taken, shows at its field.
user.OnSubmit(func(n NewUser) {
	add.Mutate(n, func(_ User, err error) {
		if err := user.Refuse(err); err != nil {
			toast.Error(err.Error())
		}
	})
})
```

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

A desktop window starts at the site's `/`, which is often a landing page. Set
`router.Router.Initial` for it, only `if !web.InBrowser`: in a browser it counts
when the address is the root.

## Before the program starts

The program is several MB, so the page is there first. In the time it takes to
arrive its links work.
What a visitor types, checks or chooses, the focus and the selection are given to the
program when it takes over, and the last button pressed is pressed then, once.
The app opens scrolled as the page was, and so do the boxes in it that scroll.
An element is recognized by its place and its words; when that is not certain,
the press is dropped.

A form with `OnSubmit` needs the program, whose Go code that is; one with
`web.SubmitTo` does not ([Forms](#forms)).

## Desktop and browser

The same screens run in both. What each system supports is in
[Platform Support](Platform-Support). What changes between a desktop window and a
browser:

| | Desktop window | Browser |
|---|---|---|
| Files | The user's disk | `os` works on files kept in the browser's storage, which the user or the browser may clear; dialogs start from a click or a key ([more](Windows-and-Desktop#in-a-browser)) |
| Secrets | `desktop.SetSecret`, the system's keychain | `ErrUnsupported`: keep them on the server |
| Windows | Windows of the system | The page is one; other windows are boxes inside it |
| Closing with unsaved changes | `tela.UseCloseRequest` asks | `tela.UseUnsavedChanges`: the browser asks ([more](Windows-and-Desktop#quitting-hiding-and-opening-things)) |
| [Sharing](Windows-and-Desktop#sharing) | Keep a fallback for `ErrUnsupported` | The same, and only from a click or a key |
| Tray, global shortcuts, native menus, start at login, file and link associations | Package `desktop` | `ErrUnsupported` |
| Fonts | The app's, then the system's | The app's and Tela's, fetched when text first needs them ([more](Fonts#in-a-browser)) |
| Threads | Goroutines run on every core | All on one thread: a long computation freezes the page, so give it to the server |
| Audio | Plays and records | The same, once the user clicked or pressed a key in the page; the microphone needs https ([more](Audio#in-a-browser)) |
| Location | `desktop.CurrentLocation` and `UseLocation` | The same, on pages over https ([more](Desktop-Integration#location)). `web.Handler` lets its own pages ask; a frame of another site needs `allow="geolocation"` |
| Camera | `camera.UseCamera` | The same, over https ([more](Camera)) |
| Other servers | Any | CORS, and the page's policy: `web.CSP("connect-src", ...)` |
| Links | Your `OnClick` follows them, with `tela.OpenURL`; `router.Link` goes to a page of the app | The same, and in a page without a program the browser follows them. With the middle button, or a click or Enter with Ctrl, Command or Shift, they open in another tab or window. An `OnClick` that takes the event keeps such a click with `PreventDefault` |
| Keys | The app's | The browser keeps some, such as Ctrl+T and Ctrl+W |
| Ctrl and the wheel, a touchpad's pinch | `OnWheel` with `Ctrl` | The same, and the page zooms unless the handler calls `PreventDefault` |
| [Locking the mouse](Events#games-and-cameras) (`RequestPointerLock`) | The system grants it while the window has the focus | Only after a click or a key, with a message of the browser's, and not in the browsers of phones. For about a second after the user leaves with Escape, the browser may refuse another |
| Gamepads (`Pad` of `UseGameInput`) | From the start | From the first button that the user presses on one, on pages over https, and only the makes that the browser knows. No rumble in Firefox |
| Fingers | Scroll the app, on Linux and Windows | Scroll the app, and scroll and zoom the page, unless a class such as `touch-none` keeps them for the app ([more](Events#fingers)) |

Code that the browser cannot build goes in a file with `//go:build !js`, tests
that use it too. Some packages do not build for it at all, such as
`modernc.org/sqlite`: import them from the server's files only. Do not import
`net/http` in the browser's side: it adds 1.8 MB compressed. `web.InBrowser` is
a constant for the rest.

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
container (add the CA certificates if a handler calls another server over
HTTPS):

```dockerfile
FROM scratch
COPY blog-server /
ENTRYPOINT ["/blog-server"]
```

A server that you build with `go build` instead needs
[`-tags telacpu`](CLI#without-the-gpu) for that.

It speaks HTTP: put it behind what has the certificate (Caddy, nginx, the
platform's proxy), which has to pass the `Host` header, and have it listen only
there (`-addr 127.0.0.1:8080`). Caddy passes the header by itself; nginx does
not:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;

    # For web.Socket.
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $connection_upgrade;
}
```

```nginx
# Beside the server block.
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      '';
}
```

Without it the server is asked for `localhost` from its own computer. When no
header such as `X-Forwarded-For` says otherwise, it takes the visitor for its
developer, and gives a session a cookie that needs no https.

The server does not read `X-Forwarded-Proto`, which anyone can send, until you
name the proxies that it may believe:

```go
web.Configure(web.TrustProxies("127.0.0.1", "::1")) // or "10.0.0.0/8"
```

Then `web.Request(ctx).URL.Scheme` is what the visitor used, `https` or `http`,
for a redirect address or a link in a mail, and the pages say their own address
with it. The proxy that connects to the server has to set the header (in nginx,
`proxy_set_header X-Forwarded-Proto $scheme;`; Caddy does by itself). No other
header of a proxy is read, since nothing in the server goes by the address of the
visitor: a limit of your own takes it from `web.Request(ctx).Header`, from the last
address that your proxy wrote in `X-Forwarded-For`, as the others are what anyone sent.

Streams need no setting there: the server asks nginx not to buffer them, and
sends an empty line every 15 seconds when there is nothing to say. Sockets need
the last lines above in nginx, and nothing in Caddy. Behind a proxy that does
not pass them a call says so in its error; nothing else is tried in their place.
A socket opens with a request of HTTP/1.1 of its own, also when the rest of the
page goes over HTTP/2: an `http.Server` with TLS takes both, and
`web.ListenAndServe`, to which a proxy speaks, has only HTTP/1.1.

- **Under a path** (`example.com/blog/`), give the server
  `web.Configure(web.BasePath("/blog/"))` and have the proxy pass the path as it
  came.
- **Settings** come from the environment: the server takes `-addr`, `-site`
  and the flags of [`ParseFlags`](#the-desktop-app), and refuses other
  arguments. Set the keys of `web.Sessions` in the environment, or everyone is
  signed out at each start.
- **Several copies** share the sessions when they have the same keys, since a
  session is in its cookie. What one copy keeps in memory, and what its streams
  send, the others do not have. The same goes for sockets: a load balancer that
  sends each visitor to one copy is not enough when they share a board.
- **Stopping** it (SIGTERM, Ctrl+C) ends the streams and the sockets, whose clients
  come back with `web.Reconnect`, and gives the other requests 15 seconds to
  finish.
- **A static host** (GitHub Pages, a bucket) runs no Go: it takes the folder of
  an app without functions ([Web apps](CLI#web-apps)). Functions need the program
  running somewhere.

`tela package -web` writes the server, or the folder of a site, as one zip to
upload ([CLI](CLI#a-web-apps-package)).

`tela build -web -server none` writes the site's folder instead of the server,
for a server that you build yourself: `go build .`, then
`./blog serve -site blog-web`.

## Offline use

```bash
tela build -web -offline .
```

The site then has a service worker, `tela-sw.js`: after a visit the app opens
with no network, at the site's root or under a path. It is off unless you ask,
since a browser that keeps an app is one more place where an old version can
hide.

- **What it keeps**: the program, the fonts (all of them, about 5 MB compressed
  with Tela's own, so that any text shows) and the pages of the build. For an app
  with a server it keeps the page of the program, and the last 50 pages that the
  visitor opened with it there and that the server says are the same for everyone:
  those with a `web.Head{MaxAge: ...}` that read nothing of who asks. No other page
  is kept, since the next person at the same browser would see it: offline, its
  address opens the program.
- **What it never keeps** or answers: functions, streams and sockets
  (`/_tela/...`), and any request that is not for a file of the build. Offline, a
  `web.UseQuery` fails as any call does, and the app says what it wants to then.
  Keep what has to be there with `os` or `tela.UseSetting`.
- **Notifications** are shown by the worker, so a click after the page closed
  [opens the app](Windows-and-Desktop#a-click-after-the-app-ended) with their `Open`,
  and they have buttons where the browser does.
- **A new build** shows at the next load: the network comes first for the pages,
  and the worker takes the new files beside and deletes the former ones, with the
  pages of the server, so a page and a program are of one build.
- **Where**: browsers run service workers on `https` and on `localhost` only.
  A browser may empty what a site keeps when the disk is short.
- With `web.Handler` it needs no setting: it fits its `Content-Security-Policy`.
  A host of your own has to serve `tela-sw.js` without caching it for long
  (`Cache-Control: no-cache`).

**To stop**, build once with `-offline=false` and publish that. It writes a
`tela-sw.js` that deletes what the former one kept and removes itself, at the
visitor's next visit with a network. A build without the flag does the same in a
folder that has a `tela-sw.js`, but not in an empty one, as in CI. Keep the file
published for as long as former visitors may come back; a file that is just gone
leaves their worker in place.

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
They are kept between runs, in a file of `desktop.DataDir` that only the user
can read, so a person signs in once; those without an expiry end with the
program, and `web.CookiesInMemory()` keeps none. Set `App.AppID`, which names
the folder.
In the browser the calls go where the page came from. The server that `web.Main`
runs ignores `SetServer` and answers its own functions; one that you run
yourself with `web.ListenAndServe` or `web.Handler` must not call it with its
own address.

An app with flags or arguments of its own defines them with package `flag` and
calls `web.ParseFlags` before `Main`. It reads the command line as `Main` does,
with `-addr` and `-site` beside the app's flags, and reports whether this run is
the server:

```go
var server = flag.String("server", "", "the URL of the server")

func main() {
	if !web.ParseFlags() && *server != "" {
		web.SetServer(*server)
	}
	web.Main(App)
}
```

A window leaves the other arguments to `flag.Args`. Without `ParseFlags`, it
warns in development of arguments that nothing reads.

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

A handler is tested by calling it. `sessions.SignedIn` gives the calls of a
context a session, with no server and no password:

```go
ctx := sessions.SignedIn(t.Context(), User{ID: 1})
notes, err := ListNotes(ctx, Filter{})
```

To test who may call what over HTTP, run a server and call it, with cookies of
their own for each person. `web.SetServer` is for the whole program, so such a
test is not parallel, and undoes it at its end:

```go
server := httptest.NewServer(web.Handler())
t.Cleanup(func() { server.Close(); web.SetServer("") })
jar, _ := cookiejar.New(nil) // one person
web.SetServer(server.URL, web.HTTPClient(&http.Client{Jar: jar}))
```

## Limits

- **The GPU** draws the page where the browser has WebGPU, and the CPU where it has none: the same picture, slower on a large screen. Browsers have it on secure pages only: `https`, or `localhost`; a page opened by the address of another computer (`http://192.168.1.5:8080`) is drawn by the CPU. On Linux browsers often have it off: Firefox turns it on with `dom.webgpu.enabled` in `about:config`, and Chromium with `--enable-features=Vulkan`. `Texture.Device().Name` is empty when the CPU draws.
- Effects, `UseAsync` and `web.UseStream` do not run on the server; `web.UseQuery`
  does.
- A request, or a message of a socket's client, is 1 MB at most, and a call that
  is no stream or socket takes 30 seconds at most, unless its function says
  otherwise (`web.MaxRequest`, `web.Timeout`); send large files to a handler of
  your own (`web.Handle`).
- The color scheme of a page is the app's. With `dark:` classes a page follows
  the visitor's.
- A browser runs the program several times slower than a desktop, on one
  processor. Show a list of hundreds of rows with `h.VirtualList`, which builds
  those in view: the first frame of 300 rows of three texts takes about 0.05 s
  instead of 0.22.
- The server builds components one at a time, about 0.4 ms for a page of text and
  27 ms for a full dashboard, so a `Build` must not wait for anything: that is
  what a query is for. Give what is the same for everyone a `MaxAge`.
