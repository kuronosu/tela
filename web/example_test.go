//go:build !js

package web_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

// exampleT stands in for the *testing.T that examples do not have.
type exampleT struct {
	testing.TB // nil: the methods telatest uses are below
	cleanups   []func()
}

func (e *exampleT) Helper()                      {}
func (e *exampleT) Name() string                 { return "example" }
func (e *exampleT) Cleanup(f func())             { e.cleanups = append(e.cleanups, f) }
func (e *exampleT) Logf(string, ...any)          {}
func (e *exampleT) Errorf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }
func (e *exampleT) Fatalf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }
func (e *exampleT) Failed() bool                 { return false }
func (e *exampleT) close() {
	for _, f := range slices.Backward(e.cleanups) {
		f()
	}
}

type (
	Note struct {
		ID    int
		Title string
	}
	Filter  struct{ Folder string }
	NewNote struct{ Title string }
	Point   struct{ X, Y float32 }
	Cursor  struct {
		Who string
		At  Point
	}
)

// What both sides have.
var (
	ListNotes   = web.Query[Filter, []Note]("notes.list", web.MaxAge(time.Minute))
	AddNote     = web.Mutation[NewNote, Note]("notes.add", web.Timeout(5*time.Second), web.MaxRequest(10_000))
	NoteChanges = web.Stream[web.None, Note]("notes.changes")
	Cursors     = web.Socket[string, Point, Cursor]("notes.cursors")
	Visits      = web.Mutation[web.None, int]("site.visits")
	WhoAmI      = web.Query[web.None, string]("account.me")
	SignIn      = web.Mutation[string, web.None]("account.signin")
	SignOut     = web.Mutation[web.None, web.None]("account.signout")
)

// What the server has, in a file that starts with "//go:build !js".
func init() {
	ListNotes.Handle(func(ctx context.Context, f Filter) ([]Note, error) {
		return []Note{{1, "Milk"}, {2, "Bread"}}, nil
	})
	AddNote.Handle(func(ctx context.Context, n NewNote) (Note, error) {
		if n.Title == "" {
			return Note{}, &web.Error{Code: web.Invalid, Message: "The note is not complete", Fields: map[string]string{"Title": "Write a title"}}
		}
		return Note{3, n.Title}, nil
	})
	NoteChanges.Handle(func(ctx context.Context, _ web.None, send func(Note) error) error {
		for i := range 3 { // until ctx is done, in a real one
			if err := send(Note{i, "Changed"}); err != nil {
				return err // the client left
			}
		}
		return nil
	})
	Cursors.Handle(func(ctx context.Context, note string, c *web.Conn[Cursor, Point]) error {
		if err := c.Send(Cursor{"Ana", Point{1, 1}}); err != nil { // those that are there
			return err
		}
		for {
			at, err := c.Receive()
			if err != nil {
				return err // the client left
			}
			// In a real one, to the others who have the note open.
			if err := c.Send(Cursor{"you", at}); err != nil {
				return err
			}
		}
	})
	Visits.Handle(func(ctx context.Context, _ web.None) (int, error) {
		n := 0
		if c, err := web.Request(ctx).Cookie("visits"); err == nil {
			fmt.Sscan(c.Value, &n)
		}
		n++
		return n, web.SetCookie(ctx, &http.Cookie{Name: "visits", Value: fmt.Sprint(n), Path: "/"})
	})

	web.Use("account.me", func(ctx context.Context, name string, next func(context.Context) error) error {
		who, ok := accounts.Get(ctx)
		if !ok {
			return web.Unauthorized
		}
		return next(context.WithValue(ctx, whoKey{}, who))
	})
	WhoAmI.Handle(func(ctx context.Context, _ web.None) (string, error) { return ctx.Value(whoKey{}).(Account).Name, nil })
	SignIn.Handle(func(ctx context.Context, name string) (web.None, error) {
		return web.None{}, accounts.Set(ctx, Account{Name: name})
	})
	SignOut.Handle(func(ctx context.Context, _ web.None) (web.None, error) { return web.None{}, accounts.Clear(ctx) })
}

type whoKey struct{}

type Account struct{ Name string }

// In a program: Keys: []string{os.Getenv("SESSION_KEY")}.
var accounts = web.Sessions[Account]{Name: "account", Keys: []string{strings.Repeat("example ", 4)}, MaxAge: 7 * 24 * time.Hour}

func ExampleQuery() {
	// Both sides:	var ListNotes = web.Query[Filter, []Note]("notes.list")
	// The server:	ListNotes.Handle(func(ctx context.Context, f Filter) ([]Note, error) {...})
	notes, err := ListNotes(context.Background(), Filter{Folder: "home"})
	fmt.Println(ListNotes.Name(), notes, err)
	// Output: notes.list [{1 Milk} {2 Bread}] <nil>
}

func ExampleMutation() {
	// var AddNote = web.Mutation[NewNote, Note]("notes.add",
	//     web.Timeout(5*time.Second), web.MaxRequest(10_000))
	note, err := AddNote(context.Background(), NewNote{"Eggs"})
	fmt.Println(note, err)
	_, err = AddNote(context.Background(), NewNote{strings.Repeat("a", 20_000)})
	fmt.Println(err)
	// Output:
	// {3 Eggs} <nil>
	// the request of notes.add is over its limit of 10000 bytes (web.MaxRequest)
}

func ExampleStream() {
	for note, err := range NoteChanges(context.Background(), web.None{}) {
		if err != nil {
			fmt.Println("lost:", err)
			break
		}
		fmt.Println(note)
	}
	// Output:
	// {0 Changed}
	// {1 Changed}
	// {2 Changed}
}

func ExampleSocket() {
	// Both sides:	var Cursors = web.Socket[string, Point, Cursor]("notes.cursors")
	// The server:	Cursors.Handle(func(ctx context.Context, note string, c *web.Conn[Cursor, Point]) error {...})
	err := Cursors(context.Background(), "milk", func(ctx context.Context, c *web.Conn[Point, Cursor]) error {
		if err := c.Send(Point{3, 4}); err != nil {
			return err
		}
		for range 2 {
			cursor, err := c.Receive()
			if err != nil {
				return err
			}
			fmt.Println(cursor)
		}
		return nil // and the socket closes
	})
	fmt.Println(err)
	// Output:
	// {Ana {1 1}}
	// {you {3 4}}
	// <nil>
}

// A screen that shows the pointers of others, and sends its own.
func ExampleSocketFunc() {
	screen := func() tela.Node {
		cursors, setCursors := tela.UseState(map[string]Point{})
		latest := tela.UseOnce(func() chan Point { return make(chan Point, 1) })
		tela.UseGo(func(ctx context.Context) {
			_ = Cursors(ctx, "milk", func(ctx context.Context, c *web.Conn[Point, Cursor]) error {
				go func() {
					for {
						select {
						case p := <-latest:
							if c.Send(p) != nil {
								return
							}
						case <-ctx.Done():
							return
						}
					}
				}()
				for {
					cursor, err := c.Receive()
					if err != nil {
						return err
					}
					setCursors.Update(func(m map[string]Point) map[string]Point {
						m = maps.Clone(m)
						m[cursor.Who] = cursor.At
						return m
					})
				}
			}, web.Reconnect(nil))
		}, tela.Once)
		return Div(Class("size-full"), Textf("%d pointers", len(cursors)),
			OnPointerMove(func(e tela.PointerEvent) {
				select {
				case <-latest: // it did not go yet, and is old now
				default:
				}
				latest <- Point{e.LocalX, e.LocalY}
			}))
	}
	t := &exampleT{}
	defer t.close()
	app := telatest.Mount(t, tela.C(screen))
	app.ExpectText("1 pointers")
	app.Hover(telatest.ByText("1 pointers"))
	app.ExpectText("2 pointers")
	// Output:
}

// A program that is no screen listens in a loop, and calls again when the
// connection is lost. A component uses UseStream, which does it by itself.
func ExampleReconnect() {
	lost := func(err error) { log.Print("calling again: ", err) }
	for note, err := range NoteChanges(context.Background(), web.None{}, web.Reconnect(lost)) {
		if err != nil {
			fmt.Println("over:", err)
			break
		}
		fmt.Println(note)
	}
	// Output:
	// {0 Changed}
	// {1 Changed}
	// {2 Changed}
}

// The last event is on the screen, and a query shows what changed.
func ExampleUseStream() {
	view := func() tela.Node {
		notes := web.UseQuery(ListNotes, Filter{"home"})
		change := web.UseStream(NoteChanges, web.None{}, func(Note) { ListNotes.Invalidate() })
		return Div(
			If(errors.Is(change.Err, web.Unavailable), Text("Connecting...")),
			Textf("%d notes, the last change is of %d", len(notes.Data), change.Last.ID))
	}
	t := &exampleT{}
	defer t.close()
	telatest.MountFunc(t, view).ExpectText("2 notes, the last change is of 2")
	// Output:
}

func ExampleError() {
	_, err := AddNote(context.Background(), NewNote{})
	if e, ok := errors.AsType[*web.Error](err); ok {
		fmt.Println(e.Code == web.Invalid, e.Message, e.Fields)
	}
	fmt.Println(errors.Is(err, web.Invalid), errors.Is(err, web.NotFound))
	// Output:
	// true The note is not complete map[Title:Write a title]
	// true false
}

func ExampleErrorf() {
	find := func(id int) error { return web.Errorf(web.NotFound, "there is no note %d", id) }
	fmt.Println(find(7))
	fmt.Println(web.Unauthorized) // a code is an error too, with a text of its own
	// Output:
	// there is no note 7
	// sign in to continue
}

func ExampleUseQuery() {
	notes := func() tela.Node {
		folder, _ := tela.UseState("home")
		q := web.UseQuery(ListNotes, Filter{folder},
			web.StaleTime(time.Minute), // up to date for a minute
			web.KeepPreviousData(),     // while another folder loads
			web.Enabled(folder != ""),  // nothing to ask for yet
			web.RefetchInterval(5*time.Minute))
		switch {
		case q.IsPending:
			return Text("Loading...")
		case q.Err != nil && len(q.Data) == 0:
			return Div(Text(q.Err.Error()), Button(OnClick(q.Refetch), Text("Try again")))
		}
		return Div(Role("list"), Map(q.Data, func(n Note) tela.Node { return Div(Role("listitem"), Key(n.ID), Text(n.Title)) }))
	}
	t := &exampleT{}
	defer t.close()
	app := telatest.MountFunc(t, notes)
	app.ExpectText("Bread")
	fmt.Println(app.Count(telatest.ByRole("listitem", "")), "notes")
	// Output: 2 notes
}

func ExampleUseMutation() {
	form := func() tela.Node {
		title, setTitle := tela.UseState("")
		add := web.UseMutation(AddNote, web.Invalidates(ListNotes))
		problem := ""
		if e, ok := errors.AsType[*web.Error](add.Err); ok {
			problem = e.Fields["Title"]
		}
		return Div(
			Input(AriaLabel("Title"), Bind(title, setTitle)),
			Text(problem),
			Button(Disabled(add.IsPending), Text("Add"), OnClick(func() {
				add.Mutate(NewNote{title}, func(n Note, err error) {
					if err == nil {
						setTitle.Set("")
						fmt.Println("added", n)
					}
				})
			})))
	}
	t := &exampleT{}
	defer t.close()
	app := telatest.MountFunc(t, form)
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("Write a title")
	app.Fill(telatest.ByRole("textbox", "Title"), "Eggs")
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectNoText("Write a title")
	// Output: added {3 Eggs}
}

func ExampleSubmitTo() {
	form := func() tela.Node {
		add := web.UseMutation(AddNote)
		if add.IsSuccess { // a router.Navigate, for a page without the program
			return Text(fmt.Sprint("Added ", add.Data))
		}
		problem := ""
		if e, ok := errors.AsType[*web.Error](add.Err); ok {
			problem = e.Fields["Title"]
		}
		return Form(web.SubmitTo(add),
			Label(Text("Title "), Input(Name("title"))),
			Text(problem),
			Button(Disabled(add.IsPending), Text("Add")))
	}
	t := &exampleT{}
	defer t.close()
	page := telatest.OpenPage(t, web.Handler(web.Pages(tela.App{Root: tela.C(form)})), "/")
	fmt.Println(len(page.Needs), "reasons for a program")

	app := telatest.MountFunc(t, form)
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("Write a title")
	app.Fill(telatest.ByRole("textbox", "Title"), "Eggs")
	app.Press("Enter")
	app.ExpectText("Added {3 Eggs}")
	// Output: 0 reasons for a program
}

func ExampleOptimistic() {
	notes := func() tela.Node {
		q := web.UseQuery(ListNotes, Filter{})
		add := web.UseMutation(AddNote, web.Optimistic(ListNotes, func(old []Note, _ Filter, n NewNote) []Note {
			return append(slices.Clone(old), Note{Title: n.Title}) // shown until the server's answer
		}))
		return Div(Map(q.Data, func(n Note) tela.Node { return P(Key(n.ID), Text(n.Title)) }),
			Button(Text("Add eggs"), OnClick(func() { add.Mutate(NewNote{"Eggs"}) })))
	}
	t := &exampleT{}
	defer t.close()
	app := telatest.MountFunc(t, notes)
	app.Click(telatest.ByRole("button", "Add eggs"))
	app.ExpectText("Bread")
	// Output:
}

// A test, or a preview, of a screen without its server.
func ExampleWithFakes() {
	screen := func() tela.Node {
		q := web.UseQuery(ListNotes, Filter{})
		if q.Err != nil {
			return Text("Error: " + q.Err.Error())
		}
		return Textf("%d notes", len(q.Data))
	}
	t := &exampleT{}
	defer t.close()
	one := telatest.Mount(t, web.WithFakes(tela.C(screen), ListNotes.Fake(func(context.Context, Filter) ([]Note, error) {
		return []Note{{1, "Fake"}}, nil
	})))
	one.ExpectText("1 notes")
	broken := telatest.Mount(t, web.WithFakes(tela.C(screen), ListNotes.Fake(func(context.Context, Filter) ([]Note, error) {
		return nil, web.Unavailable
	})))
	broken.ExpectText("Error: the server cannot be reached; try again")
	// Output:
}

// The whole server of an app.
func ExampleListenAndServe() {
	root, err := os.OpenRoot("dist") // or an embed.FS
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(web.ListenAndServe(":8080", web.Site(root.FS())))
}

// The app under a path of a larger server.
func ExampleHandler() {
	site := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Notes</title>")}}
	mux := http.NewServeMux()
	mux.Handle("/notes/", web.Handler(web.BasePath("/notes/"), web.Site(site)))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })

	s := httptest.NewServer(mux)
	defer s.Close()
	get := func(path string) {
		resp, err := http.Get(s.URL + path)
		if err != nil {
			fmt.Println(err)
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		fmt.Println(resp.StatusCode, resp.Header.Get("Content-Type"), string(b))
	}
	get("/notes/folders/home") // a screen: the app opens and shows it
	get("/notes/missing.png")
	get("/notes/_tela/fn/notes.list")
	get("/healthz")
	// Output:
	// 200 text/html; charset=utf-8 <!doctype html><base href="/notes/"><title>Notes</title>
	// 404 text/plain; charset=utf-8 404 page not found
	//
	// 200 application/json [{"ID":1,"Title":"Milk"},{"ID":2,"Title":"Bread"}]
	// 200 text/plain; charset=utf-8 ok
}

// The security headers of the pages, changed where the app needs it.
func ExampleCSP() {
	site := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	h := web.Handler(web.Site(site),
		web.CSP("connect-src", "https://api.example.com"),
		web.Header("Strict-Transport-Security", "max-age=31536000"),
		web.CrossOriginIsolated(),
		web.TrustOrigins("https://app.example.org"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	for p := range strings.SplitSeq(w.Header().Get("Content-Security-Policy"), "; ") {
		if strings.HasPrefix(p, "connect-src") {
			fmt.Println(p)
		}
	}
	fmt.Println(w.Header().Get("Cross-Origin-Embedder-Policy"))
	// Output:
	// connect-src 'self' https://api.example.com
	// require-corp
}

// What a search engine reads, and what shows before the program arrives.
func ExampleRender() {
	site := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><head><title>App</title></head><body></body>")}}
	h := web.Handler(web.Site(site), web.Render(func(r *http.Request) (*web.Page, error) {
		if r.URL.Path != "/about" {
			return nil, web.NotFound
		}
		return &web.Page{Title: "About us", Body: "<h1>About us</h1>"}, nil
	}))
	for _, path := range []string{"/about", "/other"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		fmt.Println(w.Code, w.Body)
	}
	// Output:
	// 200 <!doctype html><head><base href="/"><title>About us</title></head><body><h1>About us</h1></body>
	// 404 <!doctype html><head><base href="/"><title>App</title></head><body></body>
}

// A desktop client of a server, which keeps its cookies.
func ExampleSetServer() {
	s := httptest.NewServer(web.Handler())
	defer s.Close()

	jar, _ := cookiejar.New(nil) // one that is kept in a file, for a session that outlives the program
	if err := web.SetServer(s.URL, web.HTTPClient(&http.Client{Jar: jar})); err != nil {
		fmt.Println(err)
	}
	defer web.SetServer("")
	ctx := context.Background()
	for range 3 {
		n, err := Visits(ctx, web.None{})
		fmt.Println("visit", n, err)
	}
	// Output:
	// visit 1 <nil>
	// visit 2 <nil>
	// visit 3 <nil>
}

// A handler reads the request it answers, and sets cookies.
func ExampleRequest() {
	// Visits.Handle(func(ctx context.Context, _ web.None) (int, error) {
	//     n := 0
	//     if c, err := web.Request(ctx).Cookie("visits"); err == nil {
	//         fmt.Sscan(c.Value, &n)
	//     }
	//     n++
	//     return n, web.SetCookie(ctx, &http.Cookie{Name: "visits", Value: fmt.Sprint(n), Path: "/"})
	// })
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/_tela/fn/site.visits", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "visits=41")
	web.Handler().ServeHTTP(w, r)
	fmt.Println(w.Body, w.Header().Get("Set-Cookie"))
	// Output: 42 visits=42; Path=/
}

// Who is signed in, kept in a cookie and asked for in one place.
func ExampleSessions() {
	// var accounts = web.Sessions[Account]{Keys: []string{os.Getenv("SESSION_KEY")}}
	//
	// web.Use("account.*", func(ctx context.Context, name string, next func(context.Context) error) error {
	//     who, ok := accounts.Get(ctx)
	//     if !ok {
	//         return web.Unauthorized
	//     }
	//     return next(context.WithValue(ctx, whoKey{}, who))
	// })
	account := func() tela.Node {
		me := web.UseQuery(WhoAmI, web.None{})
		// Another user must not see the answers for this one.
		in, out := web.UseMutation(SignIn, web.Resets()), web.UseMutation(SignOut, web.Resets())
		if errors.Is(me.Err, web.Unauthorized) {
			return Button(OnClick(func() { in.Mutate("Ana") }), Text("Sign in"))
		}
		return Button(OnClick(func() { out.Mutate(web.None{}) }), Text("Sign out "+me.Data))
	}
	t := &exampleT{}
	defer t.close()
	app := telatest.MountFunc(t, account)
	app.Click(telatest.ByRole("button", "Sign in"))
	app.Click(telatest.ByRole("button", "Sign out Ana"))
	app.ExpectText("Sign in")
	// Output:
}

// Something around the handlers of a group of functions.
func ExampleUse() {
	// Before ListNotes.Handle(...), in an init function:
	timed := func(ctx context.Context, name string, next func(context.Context) error) error {
		start := time.Now()
		err := next(ctx)
		log.Println(name, time.Since(start), err)
		return err
	}
	_ = func() { web.Use("notes.*", timed) }
}

// A file goes to a handler beside the functions'.
func ExampleFetch() {
	mux := http.NewServeMux()
	mux.Handle("/", web.Handler())
	mux.HandleFunc("PUT /files/{name}", func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 100<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, "%s has %d bytes", r.PathValue("name"), n)
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	web.SetServer(s.URL) // not in a browser, where it is the page's
	defer web.SetServer("")

	resp, err := web.Fetch(context.Background(), "/files/a.txt", web.RequestInit{Method: "PUT", Body: strings.NewReader("hello")})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	fmt.Println(resp.OK(), resp.Status, resp.Header("Content-Type"), string(b))
	// Output: true 201 text/plain; charset=utf-8 a.txt has 5 bytes
}
