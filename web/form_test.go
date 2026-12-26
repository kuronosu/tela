//go:build !js

package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

type joining struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Note     string
	Age      int8 `json:"age"`
	ID       int
	News     bool
}

type joined struct{ Where string }

var (
	formJoin   = web.Mutation[joining, joined]("formtest.join", web.MaxRequest(400))
	formLeave  = web.Mutation[web.None, web.None]("formtest.leave")
	formSecret = web.Mutation[web.None, web.None]("formtest.guarded.secret")
	formWho    = web.Query[web.None, string]("formtest.who")
	formTags   = web.Mutation[struct{ Tags []string }, web.None]("formtest.tags")

	formSessions = web.Sessions[string]{Name: "formtest", Keys: []string{strings.Repeat("form key", 4)}}
	formCalls    atomic.Int32
	formGot      atomic.Value
)

func init() {
	formJoin.Handle(func(ctx context.Context, in joining) (joined, error) {
		formCalls.Add(1)
		formGot.Store(in)
		if !strings.Contains(in.Email, "@") {
			return joined{}, &web.Error{Code: web.Conflict, Message: "no address: " + in.Email}
		}
		return joined{"/welcome?age=" + fmt.Sprint(in.Age)}, formSessions.Set(ctx, in.Email)
	})
	formLeave.Handle(func(ctx context.Context, _ web.None) (web.None, error) {
		return web.None{}, formSessions.Clear(ctx)
	})
	formSecret.Handle(func(context.Context, web.None) (web.None, error) { formCalls.Add(1); return web.None{}, nil })
	web.Use("formtest.guarded.*", func(ctx context.Context, _ string, next func(context.Context) error) error {
		if _, ok := formSessions.Get(ctx); !ok {
			return web.Unauthorized
		}
		return next(ctx)
	})
	formTags.Handle(func(context.Context, struct{ Tags []string }) (web.None, error) {
		formCalls.Add(1)
		return web.None{}, nil
	})
	formWho.Handle(func(ctx context.Context, _ web.None) (string, error) {
		who, _ := formSessions.Get(ctx)
		return "<" + who + ">", nil
	})
}

func joinForm() tela.Node {
	join := web.UseMutation(formJoin)
	if join.IsSuccess {
		return router.Navigate{To: join.Data.Where}
	}
	return Form(web.SubmitTo(join), Class("flex flex-col gap-2"),
		Label(Text("Email "), Input(ID("email"), Name("email"), Type("email"), Class("border"))),
		Label(Text("Password "), Input(Name("password"), Type("password"), Class("border"))),
		Label(Text("Age "), Input(ID("age"), Name("age"), Type("number"), Class("border"))),
		Textarea(ID("note"), Name("note"), DefaultValue("a note")),
		Input(Name("id"), Class("hidden"), DefaultValue("7")),
		Input(Name("news"), Class("hidden"), ReadOnly(true), DefaultValue("true")),
		If(join.Err != nil, P(ID("error"), Textf("Sorry: %v", join.Err))),
		Button(ID("join"), Disabled(join.IsPending), Text("Join")))
}

func formApp() tela.App {
	c := func(f func() tela.Node) tela.Node { return tela.C(f) }
	return tela.App{Title: "Forms", RootClass: "bg-white p-4", Root: router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: c(joinForm)},
		router.Route{Path: "/welcome", Element: c(func() tela.Node {
			who, leave := web.UseQuery(formWho, web.None{}), web.UseMutation(formLeave)
			return Div(P(ID("who"), Text("Welcome "+who.Data+" "+router.UseLocation().Values().Get("age"))),
				Form(web.SubmitTo(leave), Button(ID("leave"), Text("Leave"))))
		})},
		router.Route{Path: "/kept", Element: c(func() tela.Node {
			n := web.UseMutation(formLeave)
			return Div(web.Head{MaxAge: time.Hour}, Form(web.SubmitTo(n), Button(Text("Leave"))), Textf("calls %d", formCalls.Load()))
		})},
		router.Route{Path: "/secret", Element: c(func() tela.Node {
			a, b := web.UseMutation(formSecret), web.UseMutation(formSecret)
			return Div(Form(web.SubmitTo(a)), P(Textf("a: %v", a.Err)), Form(web.SubmitTo(b)), P(Textf("b: %v", b.Err)))
		})},
		// A page that needs the program for something else.
		router.Route{Path: "/both", Element: c(func() tela.Node {
			return Div(tela.C(joinForm), Button(OnClick(func() {}), Text("Menu")))
		})},
		router.Route{Path: "/kit", Element: c(func() tela.Node {
			join := web.UseMutation(formJoin)
			return Form(web.SubmitTo(join),
				kit.Field{Label: "Email", Children: kit.Input{Name: "email", Type: "email"}},
				kit.Button{Type: "submit", Text: "Join"})
		})},
		router.Route{Path: "*", Element: P(Text("Nothing here"))},
	)}}
}

// formVisitor is the cookie of a visitor whose pages are for the token of it.
const formVisitor = "tela-form=AAAAAAAAAAAAAAAAAAAAAA"

// sendForm sends a form as the browser of formVisitor does.
func sendForm(h http.Handler, path, body string, headers ...string) *httptest.ResponseRecorder {
	return send(h, "POST "+path, body, append([]string{"Host", "localhost", "Origin", "http://localhost", "Sec-Fetch-Site", "same-origin",
		"Content-Type", "application/x-www-form-urlencoded", "Cookie", formVisitor}, headers...)...)
}

func TestFormPage(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()))
	page := telatest.OpenPage(t, h, "/")
	page.ExpectNoProgram()
	for _, want := range []string{`<form class="`, ` method="post" novalidate><input type="hidden" name="_tela" value="formtest.join:`, `name="email"`, `name="age"`, `type="submit"`} {
		if !strings.Contains(page.HTML, want) {
			t.Errorf("no %q in\n%s", want, brief(page.HTML))
		}
	}
	if isProgram(page.HTML) {
		t.Error("the page has the program")
	}
	telatest.OpenPage(t, h, "/kit").ExpectNoProgram()
	// Not the same page in a site without a server.
	if p := telatest.OpenPage(t, h, "/both"); len(p.Needs) != 1 || !strings.Contains(p.HTML, `method="post"`) {
		t.Errorf("%q\n%s", p.Needs, brief(p.HTML))
	}
}

// formKey returns the field of the nth form of a function in a page, which says
// what the form is, as the browser of formVisitor sends it.
func formKey(t *testing.T, h http.Handler, path, name string, n int) string {
	t.Helper()
	page := get(h, path, "Cookie", formVisitor).Body.String()
	all := regexp.MustCompile(`name="_tela" value="(`+regexp.QuoteMeta(name)+`:[^"]*)"`).FindAllStringSubmatch(page, -1)
	if n >= len(all) {
		t.Fatalf("%s has %d forms of %s, want one more than %d:\n%s", path, len(all), name, n, brief(page))
	}
	return "_tela=" + url.QueryEscape(all[n][1])
}

func TestFormWorks(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()))
	joinKey := formKey(t, h, "/", "formtest.join", 0)
	w := sendForm(h, "/?x=1", joinKey+"&email=ana%40b.c&password=p&note=one%0D%0Atwo+%2B&age=+33&id=7&news=true&other=1")
	if w.Code != 303 || w.Header().Get("Location") != "/welcome?age=33" || len(w.Header().Values("Set-Cookie")) != 1 {
		t.Fatalf("%d %v\n%s", w.Code, w.Header(), brief(w.Body.String()))
	}
	if got, want := formGot.Load(), (joining{"ana@b.c", "p", "one\ntwo +", 33, 7, true}); got != want {
		t.Errorf("the handler got %+v, want %+v", got, want)
	}
	cookie := strings.Split(w.Header().Get("Set-Cookie"), ";")[0]
	if s := get(h, "/welcome?age=33", "Cookie", cookie).Body.String(); !strings.Contains(s, "Welcome &lt;ana@b.c&gt; 33") {
		t.Errorf("the session is not there:\n%s", brief(s))
	}
	// Without a Navigate: the same page, by a GET.
	w = sendForm(h, "/welcome?age=33", formKey(t, h, "/welcome", "formtest.leave", 0), "Cookie", cookie+"; "+formVisitor)
	if w.Code != 303 || w.Header().Get("Location") != "/welcome?age=33" || !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	// A page that is kept is made again.
	kept := func() string {
		return regexp.MustCompile(`calls \d+`).FindString(get(h, "/kept").Body.String())
	}
	first := kept()
	formCalls.Add(1)
	if again := kept(); again != first {
		t.Error("the page is not kept, so the test shows nothing")
	}
	if w := sendForm(h, "/kept", formKey(t, h, "/kept", "formtest.leave", 0)); w.Code != 303 || w.Header().Get("Location") != "/kept" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	if again := kept(); again == first {
		t.Error("the page after the form is an old one")
	}
	// Under a path.
	w = sendForm(web.Handler(web.BasePath("/app/"), web.Pages(formApp())), "/app/", joinKey+"&email=ana%40b.c")
	if w.Code != 303 || w.Header().Get("Location") != "/app/welcome?age=0" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
}

func TestFormFails(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()))
	for _, path := range []string{"/", "/both"} {
		joinKey := formKey(t, h, path, "formtest.join", 0)
		w := sendForm(h, path, joinKey+"&"+url.Values{"email": {evil}, "password": {"hunter2"}, "note": {"\r\n" + evil}, "age": {"33"}, "id": {"8"}, "news": {"no"}}.Encode()+"&news=0")
		s := w.Body.String()
		if w.Code != 400 || !strings.Contains(s, "news is not true or false") {
			t.Errorf("%d\n%s", w.Code, brief(s))
		}
		w = sendForm(h, path, joinKey+"&"+url.Values{"email": {evil}, "password": {"hunter2"}, "note": {"\r\n" + evil}, "age": {"33"}, "id": {"8"}}.Encode())
		s = w.Body.String()
		if w.Code != 409 || isProgram(s) || w.Header().Get("Set-Cookie") != "" || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
			t.Errorf("%d %v", w.Code, w.Header())
		}
		for _, want := range []string{"Sorry: no address: &lt;/script&gt;", `value="&lt;/script&gt;&lt;script&gt;alert(1)`, `value="33"`, `value="7"`, "\n\n&lt;/script&gt;", `name="_tela" value="formtest.join:`} {
			if !strings.Contains(s, want) {
				t.Errorf("no %q in\n%s", want, brief(s))
			}
		}
		for _, not := range []string{"<script>alert", "<img src=x", "hunter2", `value="8"`} {
			if strings.Contains(s, not) {
				t.Errorf("%q is in\n%s", not, brief(s))
			}
		}
	}
	calls := formCalls.Load()
	if w := sendForm(h, "/", formKey(t, h, "/", "formtest.join", 0)+"&email=a%40b&age=many"); w.Code != 400 || !strings.Contains(w.Body.String(), "Sorry: age is not a whole number") || !strings.Contains(w.Body.String(), `value="many"`) {
		t.Errorf("%d\n%s", w.Code, brief(w.Body.String()))
	}
	// The error is of one of two forms with the same function, and the
	// middleware is around it.
	second := formKey(t, h, "/secret", "formtest.guarded.secret", 1)
	w := sendForm(h, "/secret", second)
	if s := w.Body.String(); w.Code != 401 || !strings.Contains(s, "a: &lt;nil&gt;") || !strings.Contains(s, "b: sign in to continue") {
		t.Errorf("%d\n%s", w.Code, brief(s))
	}
	// Nothing on the page says it.
	if w := sendForm(h, "/nowhere", second); w.Code != 401 || w.Body.String() != "sign in to continue\n" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if n := formCalls.Load(); n != calls {
		t.Errorf("the handlers ran %d times", n-calls)
	}
}

func TestFormRefused(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()), web.TrustOrigins("https://friend.example"))
	joinKey := formKey(t, h, "/", "formtest.join", 0)
	good := joinKey + "&email=ana%40b.c"
	big := joinKey + "&email=" + strings.Repeat("a", 500)
	calls := formCalls.Load()
	for _, c := range []struct {
		name, path, body string
		headers          []string
		status           int
	}{
		{"another site", "/", good, []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"}, 403},
		{"another site of the same domain", "/", good, []string{"Sec-Fetch-Site", "same-site", "Origin", "http://a.localhost"}, 403},
		{"another site, an older browser", "/", good, []string{"Sec-Fetch-Site", "", "Origin", "https://evil.example"}, 403},
		{"a hidden origin", "/", good, []string{"Sec-Fetch-Site", "", "Origin", "null"}, 403},
		{"no origin", "/", good, []string{"Sec-Fetch-Site", "", "Origin", ""}, 403},
		{"files that are none", "/", good, []string{"Content-Type", "multipart/form-data; boundary=x"}, 400},
		{"text", "/", good, []string{"Content-Type", "text/plain"}, 405},
		{"JSON", "/", "{}", []string{"Content-Type", "application/json"}, 405},
		{"compressed", "/", good, []string{"Content-Encoding", "gzip"}, 405},
		{"not a form of a page", "/", "email=ana%40b.c", nil, 400},
		{"an unknown function", "/", "_tela=formtest.nothing%3A0%3A0", nil, 404},
		{"a query", "/", "_tela=formtest.who%3A0%3A0", nil, 404},
		{"no flat request", "/", "_tela=formtest.tags%3A0%3A0" + joinKey[strings.LastIndex(joinKey, "%3A"):] + "&Tags=a", nil, 400},
		{"half an escape", "/", joinKey + "&email=%4", nil, 400},
		{"too large", "/", big, nil, 413},
		{"a long name", "/", "_tela=" + strings.Repeat("a", 1000) + "&email=ana%40b.c", nil, 400},
		{"a file", "/icon-32.png", good, nil, 405},
		{"a function", "/_tela/fn/formtest.join", good, nil, 415},
	} {
		if w := sendForm(h, c.path, c.body, c.headers...); w.Code != c.status {
			t.Errorf("%s: %d, want %d\n%s", c.name, w.Code, c.status, brief(w.Body.String()))
		}
	}
	if n := formCalls.Load(); n != calls {
		t.Errorf("the handlers ran %d times", n-calls)
	}
	if w := sendForm(h, "/", big); !strings.Contains(w.Body.String(), "Sorry: the request of formtest.join is over its limit") {
		t.Errorf("the page does not say that it is too large:\n%s", brief(w.Body.String()))
	}
	// The name that a proxy gives this server: the cookie is there, and is asked for.
	for cookie, want := range map[string]int{"__Host-" + formVisitor: 303, "": 403} {
		if w := sendForm(h, "/", good, "Sec-Fetch-Site", "cross-site", "Origin", "https://friend.example", "Cookie", cookie); w.Code != want {
			t.Errorf("a trusted origin with the cookie %q: %d, want %d", cookie, w.Code, want)
		}
	}
	// A server without pages takes none.
	if w := sendForm(web.Handler(web.Site(blogSite(t))), "/", good); w.Code != 405 {
		t.Errorf("without pages: %d", w.Code)
	}
}

// Two forms of one function are told apart by where they are, and not by which
// one was there first: that is up to the queries that they wait for.
func TestFormPlace(t *testing.T) {
	var slow atomic.Value
	places := sync.Map{} // of the mutations of the latest tree
	wait := func(name string) web.QueryFunc[web.None, string] {
		q := web.Query[web.None, string]("formtest.place." + name)
		q.Handle(func(context.Context, web.None) (string, error) {
			if slow.Load() == name {
				time.Sleep(100 * time.Millisecond)
			}
			return name, nil
		})
		return q
	}
	form := func(name string) tela.Node {
		return tela.C(func() tela.Node {
			join := web.UseMutation(formJoin)
			places.Store(name, tela.UseOnce(core.PlaceInTree))
			return Form(web.SubmitTo(join), Input(Name("email")), Textf("%s: %v", name, join.Err))
		})
	}
	part := func(q web.QueryFunc[web.None, string]) tela.Node {
		return tela.C(func() tela.Node {
			r := web.UseQuery(q, web.None{})
			if r.IsPending {
				return Text("...")
			}
			return Fragment(form(r.Data), form(r.Data+" twice"), Div(Key(r.Data), form(r.Data+" with a key")), Div(Key(new(int)), form(r.Data+" with a pointer")))
		})
	}
	a, b := wait("a"), wait("b")
	app := tela.App{Root: router.Router{Children: router.Routes(router.Route{Path: "/", Element: Div(part(a), part(b))})}}
	h := web.Handler(web.Pages(app))
	names := []string{"a", "a twice", "a with a key", "a with a pointer", "b", "b twice", "b with a key", "b with a pointer"}
	was := map[string]any{}
	for i, name := range names {
		slow.Store("a")
		key := formKey(t, h, "/", "formtest.join", i)
		slow.Store("b")
		s := sendForm(h, "/", key+"&email=typed").Body.String()
		if !strings.Contains(s, `value="typed">`+name+": no address: typed") || strings.Count(s, "typed") != 2 {
			t.Errorf("the answer to the form %q:\n%s", name, brief(s))
		}
		was[name], _ = places.Load(name)
	}
	// And in the program that takes the page over.
	places.Clear()
	telatest.Mount(t, app.Root).ExpectText("b with a pointer: <nil>")
	seen := map[any]bool{}
	for _, name := range names {
		if now, _ := places.Load(name); now != was[name] || seen[now] {
			t.Errorf("%q is at %v in the program, and at %v in the page", name, now, was[name])
		} else {
			seen[now] = true
		}
	}
}

// The same form in a program that runs.
func TestFormInTheApp(t *testing.T) {
	t.Parallel()
	refuse := web.Errorf(web.Conflict, "taken")
	var got []joining
	stop := false
	form := func() tela.Node {
		join := web.UseMutation(formJoin)
		note, setNote := tela.UseState("bound")
		return Form(web.SubmitTo(join), OnSubmit(func(e tela.SubmitEvent) {
			if stop {
				e.PreventDefault()
			}
		}),
			Label(Text("Email "), Input(Name("email"), DefaultValue("@"))), Label(Text("Age "), Input(Name("age"))),
			Label(Text("Note "), Textarea(Name("note"), Bind(note, setNote))),
			Input(Name("id"), Disabled(true), DefaultValue("9")), Label(Text("Other "), Input()),
			Button(Text("Join")), P(Textf("err=%v done=%v to=%s", join.Err, join.IsSuccess, join.Data.Where)))
	}
	app := telatest.Mount(t, web.WithFakes(tela.C(form), formJoin.Fake(func(_ context.Context, in joining) (joined, error) {
		got = append(got, in)
		if refuse != nil {
			return joined{}, refuse
		}
		return joined{"/there"}, nil
	})))
	app.ExpectText("err=<nil> done=false to=")
	email, age := telatest.ByRole("textbox", "Email"), telatest.ByRole("textbox", "Age")
	app.Fill(email, "ana@b.c")
	app.Fill(age, "x")
	app.Click(telatest.ByRole("button", "Join"))
	app.ExpectText("err=age is not a whole number done=false")
	app.Fill(age, "33")
	app.Press("Enter")
	app.ExpectText("err=taken done=false")
	stop = true
	app.Press("Enter")
	if want := (joining{Email: "ana@b.c", Age: 33, Note: "bound"}); len(got) != 1 || got[0] != want {
		t.Fatalf("the handler got %+v, want %+v once", got, want)
	}
	app.ExpectValue(email, "ana@b.c")
	stop, refuse = false, nil
	app.Press("Enter")
	app.ExpectText("err=<nil> done=true to=/there")
	app.ExpectValue(email, "@")
	app.ExpectValue(age, "")
}

// An empty NumberInput with BindOptional is nil in the request, and not 0: from
// the program, and as the browser sends the page's field.
func TestSubmitToNumberMissing(t *testing.T) {
	type guest struct {
		Age *float64 `json:"age"`
	}
	add := web.Mutation[guest, web.None]("test.guest")
	var got []*float64
	add.Handle(func(_ context.Context, g guest) (web.None, error) {
		got = append(got, g.Age)
		return web.None{}, nil
	})
	root := tela.C(func() tela.Node {
		age := tela.UseValue[*float64](nil)
		return Form(web.SubmitTo(web.UseMutation(add)),
			kit.NumberInput[float64]{Name: "age", AriaLabel: "Age", BindOptional: age, Min: new(0.0)}, Button(Text("Add")))
	})
	app := telatest.Mount(t, web.WithFakes(root, add.Fake(func(_ context.Context, g guest) (web.None, error) {
		got = append(got, g.Age)
		return web.None{}, nil
	})))
	age := telatest.ByRole("spinbutton", "Age")
	app.Fill(age, "0")
	app.Press("Enter")
	app.Fill(age, "")
	app.Press("Enter")

	h := web.Handler(web.Pages(tela.App{Root: root}))
	s := get(h, "/").Body.String()
	if !strings.Contains(s, `name="age" step="any" type="number"`) {
		t.Errorf("no field for a number in\n%s", brief(s))
	}
	key := formKey(t, h, "/", "test.guest", 0)
	for _, text := range []string{"0", ""} {
		sendForm(h, "/", key+"&age="+text)
	}
	if len(got) != 4 || got[0] == nil || *got[0] != 0 || got[1] != nil || got[2] == nil || *got[2] != 0 || got[3] != nil {
		t.Errorf("the handler got %v, want 0, nil, 0, nil", got)
	}
}

// A NumberInput sends its number, whatever the language writes: from the program,
// and as the browser sends the page's field.
func TestSubmitToNumberInput(t *testing.T) {
	var got joining
	root := tela.C(func() tela.Node {
		join := web.UseMutation(formJoin)
		return i18n.Provider("es", Form(web.SubmitTo(join), Input(Name("email"), DefaultValue("a@b")),
			kit.NumberInput[int]{Name: "id", AriaLabel: "ID", DefaultValue: 12500}, Button(Text("Join")), P(Textf("err=%v done=%v", join.Err, join.IsSuccess))))
	})
	app := telatest.Mount(t, web.WithFakes(root, formJoin.Fake(func(_ context.Context, in joining) (joined, error) {
		got = in
		return joined{}, nil
	})))
	id := telatest.ByRole("spinbutton", "ID")
	app.ExpectValue(id, "12.500")
	app.Fill(id, "13500")
	app.Press("Enter")
	app.ExpectText("err=<nil> done=true")
	if got.ID != 13500 {
		t.Errorf("the handler got %d, want 13500", got.ID)
	}
	app.ExpectValue(id, "12.500") // a form that worked is reset
	s := send(web.Handler(web.Pages(tela.App{Root: root})), "GET /", "").Body.String()
	if !strings.Contains(s, `name="id" step="any" type="number" value="12500"`) {
		t.Errorf("no field with the number in\n%s", brief(s))
	}
}

func TestSubmitToPanics(t *testing.T) {
	t.Parallel()
	for want, build := range map[string]func() tela.Node{
		"has only strings, numbers, pointers to numbers, bools and files": func() tela.Node { return Form(web.SubmitTo(web.UseMutation(formTags))) },
		"SubmitTo on <div>: only Form":                                    func() tela.Node { return Div(web.SubmitTo(web.UseMutation(formLeave))) },
		"a zero MutationResult":                                           func() tela.Node { return Form(web.SubmitTo(web.MutationResult[web.None, web.None]{})) },
	} {
		func() {
			defer func() {
				if v := fmt.Sprint(recover()); !strings.Contains(v, want) {
					t.Errorf("%s, want %q", v, want)
				}
			}()
			telatest.Mount(t, tela.C(build))
		}()
	}
}

// A browser without JavaScript.
func TestFormInChromium(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	s := httptest.NewServer(web.Handler(web.Site(blogSite(t)), web.Pages(formApp())))
	defer s.Close()
	p := chromium.Launch(t, chromium.Options{Flags: []string{"--host-resolver-rules=MAP tela.test 127.0.0.1"}})
	p.Call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true}, nil)
	click := func(id string) {
		t.Helper()
		var at [2]float64
		p.Eval(`(() => { const r = document.getElementById("`+id+`").getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`, &at)
		p.Click(at[0], at[1])
	}
	for _, at := range []string{
		s.URL + "/", s.URL + "/both", // the second has a program, which does not run
		strings.Replace(s.URL, "127.0.0.1", "tela.test", 1) + "/", // http in a network, for the browser
	} {
		p.Open(at)
		click("email")
		p.Commit("ana@b.c")
		p.Call("Network.clearBrowserCookies", nil, nil)
		click("join")
		p.Wait(`document.getElementById("error")?.textContent.startsWith("Sorry: This was not sent") && document.getElementById("email").value == "ana@b.c"`, 10*time.Second)
		click("join") // as it says
		p.Wait(`location.pathname == "/welcome"`, 10*time.Second)

		p.Open(at)
		click("email")
		p.Commit(`<b>"ana"&`)
		click("age")
		p.Type("33")
		click("join")
		p.Wait(`document.getElementById("error")?.textContent == 'Sorry: no address: <b>"ana"&'`, 10*time.Second)
		var fields []string
		p.Eval(`["email", "age", "note"].map(id => document.getElementById(id).value)`, &fields)
		if got := strings.Join(fields, "|"); got != `<b>"ana"&|33|a note` {
			t.Errorf("the fields have %s", got)
		}
		click("email")
		p.Commit("@b.c")
		click("join")
		p.Wait(`location.pathname == "/welcome" && document.getElementById("who")`, 10*time.Second)
		var text string
		p.Eval(`document.getElementById("who").textContent`, &text)
		want := `^Welcome <.*@b\.c.*> 33$`
		if strings.Contains(at, "tela.test") {
			want = `^Welcome <> 33$` // a session is for https
		}
		if !regexp.MustCompile(want).MatchString(text) {
			t.Errorf("the page says %q", text)
		}
		click("leave")
		p.Wait(`document.getElementById("who")?.textContent == "Welcome <> 33"`, 10*time.Second)
	}
	if e := p.Errors(); len(e) > 0 {
		t.Errorf("errors: %q", e)
	}
}
