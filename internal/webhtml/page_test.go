package webhtml_test

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/inter"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"

	. "github.com/kuronosu/tela/h"
)

func render(t testing.TB, opt webhtml.Options, path string, root tela.Component) *webhtml.Page {
	t.Helper()
	p, err := webhtml.New(opt).Render(core.NodeOf(root), path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// rulesOf are the rules of a page: its CSS after the base and the tokens.
func rulesOf(p *webhtml.Page) string {
	i := strings.Index(p.CSS, "\n.t0{")
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(p.CSS[i:])
}

// TestRules checks the rule of a class string: which conditions it has, and
// that the last class wins as in Tela and not as in a stylesheet.
func TestRules(t *testing.T) {
	const hover = "@media (hover:hover){&:where(:hover){"
	for _, tt := range []struct{ classes, want string }{
		{"p-4", "padding:1rem"},
		{"p-4 px-2", "padding:1rem 0.5rem"},
		{"p-4 p-2 p-4", "padding:1rem"},
		{"flex", "display:flex"},
		{"flex block", ""}, // a div is one
		{"p-2 md:p-4", "padding:0.5rem;@media (width>=48rem){padding:1rem}"},
		{"md:p-4 p-2", "padding:0.5rem"}, // the last class wins, whatever its variant
		{"md:p-4 lg:p-4", "@media (width>=48rem){padding:1rem}"},
		{"lg:p-1 md:p-4", "@media (width>=64rem){padding:1rem}@media (width>=48rem){padding:1rem}"},
		{"max-md:hidden", "@media (width<48rem){display:none}"},
		{"bg-red-500 hover:bg-red-600", "background-color:#fb2c36;" + hover + "background-color:#e7000b}}"},
		{"hover:bg-red-600 bg-red-500", "background-color:#fb2c36"},
		{"hover:p-1 focus:p-2", hover + "padding:0.25rem}}&:where(:focus){padding:0.5rem}"},
		// Both at once: focus is later in the string and in the rule.
		{"md:hover:p-1", "@media (width>=48rem) and (hover:hover){&:where(:hover){padding:0.25rem}}"},
		{"bg-white dark:bg-black", "background-color:#fff;@media (prefers-color-scheme:dark){background-color:#000}"},
		{"bg-primary/50", "background-color:color-mix(in srgb, var(--primary) 50%, transparent)"},
		{"group-hover:underline", "@media (hover:hover){&:where(.group:hover *){text-decoration-line:underline;text-decoration-color:currentcolor}}"},
		{"peer-focus:p-1", "&:where(.peer:focus~*){padding:0.25rem}"},
		{"motion-reduce:hidden", "@media (prefers-reduced-motion:reduce){display:none}"},
		{"h-9 pointer-coarse:h-11", "height:2.25rem;@media (pointer:coarse){height:2.75rem}"},
		{"md:pointer-fine:hidden", "@media (width>=48rem) and (pointer:fine){display:none}"},
		{"any-pointer-coarse:hidden", "@media (any-pointer:coarse){display:none}"},
		{"any-pointer-fine:hidden", "@media (any-pointer:fine){display:none}"},
		{"print:hidden", "@media print{display:none}"},
		{"starting:opacity-0", "@starting-style{opacity:0}"},
		{"space-y-4", ":where(&>:not(:last-child)){margin-block-end:1rem}"},
		{"md:space-x-2", "@media (width>=48rem){:where(&>:not(:last-child)){margin-inline-end:0.5rem}}"},
		{"divide-y divide-red-500", ":where(&>:not(:last-child)){border-color:#fb2c36;border-bottom-width:1px}"},
		{"selection:bg-red-500", "&::selection,& *::selection{background-color:#fb2c36}"},
		{"outline-none", "outline-style:none"}, // said, for the browser's own focus ring
		{"line-clamp-2", "overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical"},
		{"h-[calc(100%-2rem)]", "height:calc(100% + -2rem)"},
		{"w-[max(10rem,50vw)]", "width:max(10rem, 50vw)"},
		{"text-sm", "font-size:0.875rem;line-height:1.4285715"},
		{"text-[1.2em]", "font-size:1.2em"},
		{"-mt-2", "margin-top:-0.5rem"},
		{"translate-x-1/2 rotate-45", "translate:50% 0;rotate:45deg"},
		{"first:p-4 odd:m-1", "margin:0.25rem;padding:1rem"}, // it is the first
		{"last:p-4 even:m-1", ""}, // and not the last
		{"rtl:p-4 ltr:m-1", "margin:0.25rem"},
		{"animate-[evil_1s] animate-[spin_1s;}</style>]", ""},
	} {
		p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node { return Fragment(Div(Class(tt.classes)), Div(Class("p-[7px]"))) }))
		got := rulesOf(p)
		got = strings.TrimSpace(strings.TrimSuffix(got, ".t1{padding:7px}"))
		if want := ".t0{" + tt.want + "}"; got != want && !(tt.want == "" && got == ".t0{padding:7px}") {
			t.Errorf("%q:\n got %s\nwant %s", tt.classes, got, want)
		}
	}
}

// TestCheckedMixed: a mixed checkbox says so in the page, and matches
// aria-[checked=mixed]: and neither checked: nor aria-checked:.
func TestCheckedMixed(t *testing.T) {
	p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node {
		return Button(Role("checkbox"), AriaCheckedMixed(), Class("checked:p-1 aria-checked:p-1 aria-[checked=mixed]:p-4"))
	}))
	if !strings.Contains(p.Body, `aria-checked="mixed"`) || rulesOf(p) != ".t0{padding:1rem}" {
		t.Errorf("body %s\nrules %s", p.Body, rulesOf(p))
	}
	k := render(t, webhtml.Options{}, "", kit.Checkbox{AriaLabel: "All", Indeterminate: true})
	if !strings.Contains(k.Body, `aria-checked="mixed"`) || !strings.Contains(k.Body, `d="M5 12h14"`) {
		t.Errorf("kit.Checkbox: %s", k.Body)
	}
}

// TestGroupEnabled: whether a group or a peer is disabled is known when the
// page is made, so group-enabled: and peer-enabled: leave no selector.
func TestGroupEnabled(t *testing.T) {
	for _, tt := range []struct {
		name string
		node tela.Node
		want bool
	}{
		{"no group", Div(Div(Class("group-enabled:p-4 peer-enabled:p-4"))), false},
		{"group", Div(Class("group"), Div(Class("group-enabled:p-4"))), true},
		{"disabled group", Div(Class("group"), Disabled(true), Div(Class("group-enabled:p-4"))), false},
		{"disabled group in one that is not", Div(Class("group"), Div(Class("group"), Disabled(true), Div(Class("group-enabled:p-4")))), true},
		{"peer", Div(Input(Class("peer")), Div(Class("peer-enabled:p-4"))), true},
		{"disabled peer", Div(Input(Class("peer"), Disabled(true)), Div(Class("peer-enabled:p-4"))), false},
		{"a later peer", Div(Div(Class("peer-enabled:p-4")), Input(Class("peer"))), false},
	} {
		p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node { return tt.node }))
		if got := strings.Contains(rulesOf(p), "{padding:1rem}"); got != tt.want {
			t.Errorf("%s: applies %v, want %v in\n%s", tt.name, got, tt.want, rulesOf(p))
		}
	}
}

// TestContainer: container picks a width by the window's.
func TestContainer(t *testing.T) {
	p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node { return Div(Class("container")) }))
	want := ".t0{width:100%;@media (width>=40rem){max-width:640px}@media (width>=48rem){max-width:768px}@media (width>=64rem){max-width:1024px}@media (width>=80rem){max-width:1280px}@media (width>=96rem){max-width:1536px}}"
	if got := rulesOf(p); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestSchemes: the tokens of each scheme, one that the app fixes, and a part
// with its own.
func TestSchemes(t *testing.T) {
	root := tela.C(func() tela.Node {
		return Div(Class("bg-background dark:p-4"), Div(Scheme(tela.Dark), Class("bg-background dark:p-4")))
	})
	p := render(t, webhtml.Options{}, "", root)
	for _, want := range []string{
		"color-scheme:light;--background:#fff}",
		"@media (prefers-color-scheme:dark){html{color-scheme:dark;--background:#0a0a0a}}",
		"[data-scheme=dark]{color-scheme:dark;--background:#0a0a0a}",
		"{background-color:var(--background);@media (prefers-color-scheme:dark){padding:1rem}}",
		"{padding:1rem;background-color:var(--background)}",
	} {
		if !strings.Contains(p.CSS, want) {
			t.Errorf("no %s in\n%s", want, rulesOf(p))
		}
	}
	p = render(t, webhtml.Options{Config: core.Config{ColorScheme: core.ColorSchemeDark}}, "", root)
	if strings.Contains(p.CSS, "prefers-color-scheme") || !strings.Contains(p.CSS, "color-scheme:dark;--background:#0a0a0a}") {
		t.Errorf("an app that is always dark:\n%s", p.CSS)
	}
}

// TestElements checks the elements of what a screen says it is.
func TestElements(t *testing.T) {
	inner := Div(ID("x"), Text("Name"))
	for _, tt := range []struct {
		name string
		node tela.Node
		want string
	}{
		{"text", P(Text("a < b & c")), `<p>a &lt; b &amp; c</p>`},
		{"heading", H2(Text("T")), `<h2>T</h2>`},
		{"heading role", Div(Role("heading"), AriaLevel(3), Text("T")), `<h3>T</h3>`},
		{"inline", P(Strong(Text("a")), Em(Text("b")), Code(Text("c")), Span(Text("d"))), `<p><strong>a</strong><em>b</em><code>c</code><span>d</span></p>`},
		{"landmarks", Div(Div(Role("navigation"), AriaLabel("Main")), Div(Role("main")), Div(Role("banner"))),
			`<div><nav aria-label="Main"></nav><main></main><div role="banner"></div></div>`},
		{"list", Div(Role("list"), Div(Role("listitem"), Text("a"))), `<ul role="list"><li>a</li></ul>`},
		{"not a list", Div(Role("list"), Div(Text("a")), Div(Role("listitem"))), `<div role="list"><div>a</div><div role="listitem"></div></div>`},
		{"link", A(Href("https://e.x/?a=1&b=2"), Text("l")), `<a href="https://e.x/?a=1&amp;b=2">l</a>`},
		{"div in a paragraph", P(Div(Text("a"))), `<p><span class="tela-block">a</span></p>`},
		{"block in a button", Button(Div(Role("group"), Text("a"))), `<button type="button"><span class="tela-block" role="group">a</span></button>`},
		{"disabled", Button(Disabled(true), Text("a")), `<button type="button" disabled>a</button>`},
		{"field", Input(Type("email"), Value("a@b"), Placeholder("P"), AriaRequired(true)), `<input aria-required="true" type="email" value="a@b" placeholder="P">`},
		{"number", Input(Type("number"), Value("12.5")), `<input type="number" value="12.5">`},
		{"number of a language", Input(Type("number"), Value("1,250")), `<input inputmode="decimal" value="1,250">`},
		{"password", Input(Type("password"), Value("secret")), `<input type="password">`},
		{"textarea", Textarea(DefaultValue("\nx</textarea>"), Rows(3)), "<textarea rows=\"3\">\n\nx&lt;/textarea&gt;</textarea>"},
		{"label", Div(Label(For("n"), Text("N")), Input(ID("n"))), `<div><label for="n">N</label><input id="n"></div>`},
		{"language", Div(Lang("ar"), Dir("rtl"), Text("a")), `<div dir="rtl" lang="ar">a</div>`},
		{"tab", Div(TabIndex(-1)), `<div tabindex="-1"></div>`},
		{"margins", Div(Div(Class("mb-4")), Div(Class("mt-4")), Div(Class("mt-4"))), `<div><div class="t0"></div><div class="tela-gap"></div><div class="t1"></div><div class="t1"></div></div>`},
		{"id", inner, `<div id="x">Name</div>`},
	} {
		p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node { return tt.node }))
		if p.Body != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, p.Body, tt.want)
		}
		if len(p.Warnings) > 0 {
			t.Errorf("%s: %q", tt.name, p.Warnings)
		}
	}
}

// TestRefs: an element that another names has an id.
func TestRefs(t *testing.T) {
	p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node {
		ref := tela.UseElementRef()
		return Div(Div(AriaLabelledBy(ref)), P(Ref(ref), Text("Name")))
	}))
	if want := `<div><div aria-labelledby="ref-1"></div><p id="ref-1">Name</p></div>`; p.Body != want {
		t.Errorf("got  %s\nwant %s", p.Body, want)
	}
}

const evil = `"'><script>alert(1)</script></style><img src=x onerror=alert(1)>` + "\x00\xff\u2028"

// TestHostile renders what a visitor may have written wherever a string can
// go: nothing of it may become a tag, an attribute or a rule.
func TestHostile(t *testing.T) {
	icon := `<svg viewBox="0 0 9 9" onload="alert(1)" xmlns:xlink="http://www.w3.org/1999/xlink"><script>alert(1)</script><style>*{x:y}</style>` +
		`<a href="javascript:alert(1)"><path d="M0 0"/></a><foreignObject><iframe src="x"></iframe></foreignObject>` +
		`<image href="https://e.x/a.png"/><set attributeName="href" to="javascript:alert(1)"/>` +
		`<use xlink:href="https://e.x/a.svg#a"/><use href="#ok"/><path id="ok" class="t0" onclick="alert(1)" fill="url(https://e.x/p)" stroke="url(#ok)" style="fill:image-set('https://e.x/a')" d="M1 1&quot;>"/>` +
		`<text>&lt;script&gt;</text></svg>`
	theme := kit.Theme()
	theme.FontSans = `x</style>"};*{`
	r := webhtml.New(webhtml.Options{Config: core.Config{Theme: (*core.Theme)(&theme)}})
	p, err := r.Render(core.NodeOf(tela.C(func() tela.Node {
		return Div(ID(evil), Lang(evil), AriaLabel(evil), Class(evil+" grid-cols-[[a;b}</style>]_1fr] font-['</style>'] bg-[url('</style>')] content-['</style>']"),
			Text(evil), P(Text(evil)), Input(Value(evil), Placeholder(evil)), Textarea(DefaultValue(evil)),
			Img(Alt(evil), SrcPath(evil)), A(Href(evil), Text("a")), A(Href("java\nscript:alert(1)"), Text("b")),
			A(Href(" JavaScript:alert(1)"), Text("c")), A(Href("data:text/html,<script>"), Text("d")), A(Href("vbscript:x"), Text("e")),
			A(Href(`\\e.x`), Text("f")), Icon(tela.Icon{SVG: icon}), Icon(tela.Icon{SVG: evil}), kit.Markdown{Source: "<script>x</script>\n\n[a](javascript:alert(1)) `</style>`"},
		)
	})), evil)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(p.Document("<title>t</title>"))
	if n := strings.Count(doc, "</style>"); n != 1 {
		t.Errorf("%d ends of the style element", n)
	}
	tags := regexp.MustCompile(`<[a-zA-Z!/][^<>]*>`).FindAllString(p.Body, -1)
	names := regexp.MustCompile(`^</?([a-zA-Z]+)`)
	allowed := []string{"div", "p", "input", "textarea", "img", "a", "span", "svg", "path", "use", "text", "code", "br"}
	attrs := regexp.MustCompile(` ([a-zA-Z:-]+)="[^"]*"`)
	for _, tag := range tags {
		if n := names.FindStringSubmatch(tag); n == nil || !slices.Contains(allowed, n[1]) {
			t.Errorf("the tag %s", tag)
		}
		for _, a := range attrs.FindAllStringSubmatch(tag, -1) {
			if strings.HasPrefix(strings.ToLower(a[1]), "on") || a[1] == "href" && regexp.MustCompile(`(?i)script:|data:|https?:`).MatchString(a[0]) {
				t.Errorf("the attribute %s of %s", a[0], tag)
			}
		}
		if rest := strings.TrimSuffix(strings.TrimSuffix(attrs.ReplaceAllString(tag, ""), ">"), "/"); strings.ContainsAny(rest, `"'=`) {
			t.Errorf("an attribute that is not closed: %s", tag)
		}
	}
	if strings.Contains(doc, "e.x/") || strings.ContainsRune(doc, 0) || strings.Contains(doc, "\xff") {
		t.Errorf("in the page:\n%s", doc)
	}
}

// TestLinks: which links a page has, and where they go from each page.
func TestLinks(t *testing.T) {
	for _, tt := range []struct{ base, from, href, want string }{
		{"", "", "/", "./"},
		{"", "", "/about", "about/"},
		{"", "/about", "/", "./"},
		{"", "/about", "/docs/start?x=1#y", "docs/start/?x=1#y"},
		{"", "/docs/start", "/about", "about/"},
		{"", "/about", "/files/a.pdf", "files/a.pdf"},
		{"", "", "#part", "#part"},
		{"", "/about", "#part", "about/#part"},
		{"", "/about", "mailto:a@b.c", "mailto:a@b.c"},
		{"", "/about", "//e.x/a", "//e.x/a"},
		{"/app/", "/about", "/", "/app/"},
		{"/app/", "/about", "/?q=1", "/app/?q=1"},
		{"/app/", "/about?q=1", "/docs", "/app/docs"},
		{"/app/", "/about?q=1", "#part", "/app/about?q=1#part"},
		{"/app/", "/", "#part", "#part"},
		{"", "", "file:///etc/passwd", ""},
		{"", "", "blob:x", ""},
	} {
		p := render(t, webhtml.Options{Base: tt.base}, tt.from, tela.C(func() tela.Node { return A(Href(tt.href), Text("a")) }))
		want := `<a href="` + tt.want + `">a</a>`
		if tt.want == "" {
			want = "<a>a</a>"
		}
		if p.Body != want || (tt.want == "") != (len(p.Warnings) == 1) {
			t.Errorf("%+v: got %s, warnings %q", tt, p.Body, p.Warnings)
		}
	}
}

func clock() tela.Node {
	n, set := tela.UseState(0)
	tela.UseEffect(func() func() { set.Set(1); return nil }, tela.Once)
	return Text(fmt.Sprint(n))
}

func loads() tela.Node {
	v := tela.UseAsync(func(context.Context) (string, error) { return "loaded", nil }, tela.Once)
	if v.Loading {
		return Text("loading")
	}
	return Text(v.Data)
}

// TestStatic says what makes a page need the program.
func TestStatic(t *testing.T) {
	for _, tt := range []struct {
		name string
		root tela.Component
		want string // in Page.Needs, "" for a page that needs none
	}{
		{"text", tela.C(func() tela.Node { n, _ := tela.UseState(1); return P(Text(fmt.Sprint(n))) }), ""},
		{"kit", tela.C(func() tela.Node { return kit.Card{Title: "T", Children: kit.Badge{Text: "b"}} }), ""},
		{"markdown", kit.Markdown{Source: "# T\n\n[a](https://e.x)"}, ""},
		{"disabled", tela.C(func() tela.Node { return Button(Disabled(true), OnClick(func() {})) }), ""},
		{"button", tela.C(func() tela.Node { return Button(Text("Go"), OnClick(func() {})) }), `a handler of click (<button> "Go" in webhtml_test.TestStatic.`},
		{"kit button", tela.C(func() tela.Node { return kit.Button{Text: "Go", OnClick: func() {}} }), `<button> "Go" in kit.Button)`},
		{"own link", tela.C(func() tela.Node { return A(Href("/x"), OnClick(func() {}), Text("Go")) }), "a handler of click"},
		{"effect", tela.C(clock), "UseEffect in webhtml_test.clock"},
		{"form", tela.C(func() tela.Node { return Form(core.SubmitTo(&core.FormAction{}), Text("f")) }), `a form of web.SubmitTo, which only the server of the app takes without it (<form> "f"`},
		{"load", tela.C(loads), "a load of UseAsync that has not finished (in webhtml_test.loads)"},
	} {
		p := render(t, webhtml.Options{}, "", tt.root)
		if p.Static() != (tt.want == "") || tt.want != "" && !strings.Contains(strings.Join(p.Needs, "\n"), tt.want) {
			t.Errorf("%s: needs %q, want %q", tt.name, p.Needs, tt.want)
		}
	}
	p := render(t, webhtml.Options{Wait: 5 * time.Second}, "", tela.C(loads))
	if !p.Static() || p.Body != "loaded" {
		t.Errorf("a load that is waited for: %q, needs %q", p.Body, p.Needs)
	}
}

// TestRouter renders a page for each path of the table.
func TestRouter(t *testing.T) {
	page := func(name string) tela.Node {
		return tela.C(func() tela.Node { return Fragment(P(Text(name)), router.Link{To: "/about", Text: "About"}) })
	}
	root := router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: page("home")},
		router.Route{Path: "about", Element: page("about")},
		router.Route{Path: "docs", Children: []router.Route{{Path: "start", Element: page("start")}}},
		router.Route{Path: "item/:id", Element: page("item")},
		router.Route{Path: "*", Element: page("none")},
	)}
	r := webhtml.New(webhtml.Options{})
	p, err := r.Render(core.NodeOf(root), "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/", "/about", "/docs/start", "*"}; !slices.Equal(p.Paths, want) || !p.Static() {
		t.Errorf("paths %q, want %q; needs %q", p.Paths, want, p.Needs)
	}
	for path, want := range map[string]string{
		"/": `<p>home</p><a href="about/">`, "/about": `<p>about</p><a aria-current="page" href="about/">`,
		"/docs/start": `<p>start</p><a href="about/">`, "/item/7": "<p>item</p>", "/x/y": "<p>none</p>",
	} {
		p, err := r.Render(core.NodeOf(root), path)
		if err != nil {
			t.Fatal(err)
		}
		if got := regexp.MustCompile(` class="[^"]*"`).ReplaceAllString(p.Body, ""); !strings.HasPrefix(got, want) {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

// TestPhotoTurned: a browser turns a photo, and keeps the place of the turned one.
func TestPhotoTurned(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, photo(), nil); err != nil {
		t.Fatal(err)
	}
	data := []byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00" + b.String()[2:])
	p := render(t, webhtml.Options{}, "/a", tela.C(func() tela.Node {
		return Div(Img(SrcBytes(data), Alt("Photo")), Img(SrcBytes(data), Alt("Tinted"), Tint(tela.Hex("#f00"))))
	}))
	for _, alt := range []string{"Photo", "Tinted"} {
		if want := `alt="` + alt + `" width="90" height="160"`; !strings.Contains(p.Body, want) {
			t.Errorf("no %s in\n%s", want, p.Body)
		}
	}
}

// TestPictures: an image of files, of pixels, an icon that repeats, a canvas
// with a picture for each scheme, and what has none.
func TestPictures(t *testing.T) {
	draw := func(c *tela.Canvas) {
		c.FillStyle = c.Color("foreground")
		c.FillRect(0, 0, 40, 40)
	}
	p := render(t, webhtml.Options{}, "/a", tela.C(func() tela.Node {
		return Div(Img(Src(photo()), Alt("Photo")), Icon(tela.Icon{SVG: star}), Icon(tela.Icon{SVG: star}), Canvas(draw, AriaLabel("C")), Img(SrcPath("none.png"), Alt("N")))
	}))
	for _, want := range []string{
		`<img src="data:image/png;base64,`, `" alt="Photo" width="160" height="90" decoding="async">`,
		`srcset="tela.`,
		`<svg viewBox="0 0 24 24"`, `<use href="#tela-i0"></use></svg>`, `<g id="tela-i0"><path d="M12`,
		`<picture class="tela-in"><source media="(prefers-color-scheme:dark)" srcset="`, ` 2x" alt="" width="300" height="150" decoding="async" class="tela-canvas"`,
		`<span aria-label="N" class="tela-block" role="img"></span>`,
	} {
		if !strings.Contains(p.Body, want) {
			t.Errorf("no %s in\n%s", want, p.Body)
		}
	}
	if len(p.Assets) != 2 || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "the image is left out") {
		t.Errorf("%d assets, warnings %q", len(p.Assets), p.Warnings)
	}
	if !p.Static() {
		t.Errorf("needs %q", p.Needs)
	}
}

// TestVirtualList: the items that the page has are followed by the room of
// the others.
func TestVirtualList(t *testing.T) {
	p := render(t, webhtml.Options{Items: 3}, "", tela.C(func() tela.Node {
		return VirtualList(1000, nil, func(i int) tela.Node { return P(Text(fmt.Sprint("item ", i))) }, ItemHeight(20), Class("h-40"))
	}))
	if !strings.Contains(p.Body, "item 2") || strings.Contains(p.Body, "item 3") || !strings.Contains(p.Body, `<div style="height:19940px"></div>`) {
		t.Errorf("got %s", p.Body)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "997 items more") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

// TestPortal: a layer over the page is at its end, with what it inherits.
func TestPortal(t *testing.T) {
	p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node {
		return Div(Class("text-red-500"), Portal(Div(Class("absolute top-0"), Text("over"))), P(Text("page")))
	}))
	want := `<div class="t0"><p>page</p></div><div style="display:contents" class="t0"><div class="tela-over"><div class="t1">over</div></div></div>`
	if p.Body != want {
		t.Errorf("got  %s\nwant %s", p.Body, want)
	}
}

// TestFonts: a page loads the fonts that it names, in the place where Tela
// uses them.
func TestFonts(t *testing.T) {
	p := render(t, webhtml.Options{Fonts: []core.Font{core.Font(inter.Sans)}}, "/a", tela.C(func() tela.Node { return P(Text("a")) }))
	if !strings.Contains(p.CSS, `html{font-family:"Inter", ui-sans-serif, system-ui, sans-serif`) ||
		!strings.Contains(p.CSS, `@font-face{font-family:"Inter";src:url("tela.`) || !strings.Contains(p.CSS, "font-weight:100 900;font-display:swap;unicode-range:U+20-ff,") {
		t.Errorf("got %s", p.CSS)
	}
	if len(p.Assets) != 1 || p.Assets[0].Type != "font/ttf" || len(p.Assets[0].Data) > 400_000 {
		t.Errorf("%d assets", len(p.Assets))
	}
	// The other files of the font are for the pages with their characters.
	p = render(t, webhtml.Options{Fonts: []core.Font{core.Font(inter.Sans)}}, "", tela.C(func() tela.Node { return P(Text("Żółć "), Em(Text("Привет"))) }))
	if len(p.Assets) != 6 || strings.Count(p.CSS, "@font-face") != len(p.Assets) {
		t.Errorf("%d assets, %d faces", len(p.Assets), strings.Count(p.CSS, "@font-face"))
	}
	p = render(t, webhtml.Options{Fonts: []core.Font{core.Font(inter.Sans)}}, "/a", tela.C(func() tela.Node { return P(Text("a")) }))
	if want := `<base href="../"><link rel="preload" href="` + p.Assets[0].Name + `" as="font" type="font/ttf" crossorigin><style id="tela-css">@font-face`; !strings.HasPrefix(p.Head(), want) {
		t.Errorf("got  %.200s\nwant %s", p.Head(), want)
	}
}

// TestStill leaves out what moves an element in.
func TestStill(t *testing.T) {
	p := render(t, webhtml.Options{Still: true}, "", tela.C(func() tela.Node {
		return Div(Class("starting:opacity-0 transition"), Div(Class("animate-spin")), Div(Class("animate-[ping_1s_1]")))
	}))
	if strings.Contains(p.CSS, "@starting-style") || !strings.Contains(p.CSS, "animation:spin") || strings.Contains(p.CSS, "ping") {
		t.Errorf("got %s", rulesOf(p))
	}
}

func TestOutline(t *testing.T) {
	p := render(t, webhtml.Options{}, "", tela.C(func() tela.Node {
		return Div(P(Text("Short.")), H1(Text("The "), Em(Text("title"))), P(Text("A first paragraph\nthat says what this page is about, in more words than a description of a result of a search has room for, which is about a hundred and sixty characters, no more.")))
	}))
	if p.Heading != "The title" || p.Summary != "A first paragraph that says what this page is about, in more words than a description of a result of a search has room for, which is about a hundred and sixty…" {
		t.Errorf("got %q, %q", p.Heading, p.Summary)
	}
}

func TestPanic(t *testing.T) {
	_, err := webhtml.New(webhtml.Options{}).Render(core.NodeOf(tela.C(func() tela.Node { panic("boom") })), "/x")
	if err == nil || !strings.Contains(err.Error(), `rendering the page "/x"`) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("got %v", err)
	}
}

// TestConcurrent renders from many goroutines, as a server does: the pages
// are the same whatever the others compile.
func TestConcurrent(t *testing.T) {
	app := articleApp()
	opt := webhtml.Options{Config: core.Config{RootClass: app.RootClass, Theme: (*core.Theme)(app.Theme)}}
	want := string(render(t, opt, "", app.Root).Document(""))
	r := webhtml.New(opt)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 4 {
				p, err := r.Render(core.NodeOf(app.Root), "")
				if err != nil {
					t.Error(err)
				} else if got := string(p.Document("")); got != want {
					t.Error("another page")
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkRender(b *testing.B) {
	app := articleApp()
	r := webhtml.New(webhtml.Options{Config: core.Config{RootClass: app.RootClass, Theme: (*core.Theme)(app.Theme)}})
	node := core.NodeOf(app.Root)
	if _, err := r.Render(node, ""); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		p, err := r.Render(node, "")
		if err != nil {
			b.Fatal(err)
		}
		p.Document("")
	}
}

// BenchmarkFirst is the first page of a server, which compiles its classes.
func BenchmarkFirst(b *testing.B) {
	app := articleApp()
	for b.Loop() {
		r := webhtml.New(webhtml.Options{Config: core.Config{RootClass: app.RootClass, Theme: (*core.Theme)(app.Theme)}})
		if _, err := r.Render(core.NodeOf(app.Root), ""); err != nil {
			b.Fatal(err)
		}
	}
}

// TestLoads checks that the function of UseAsync runs only when the page
// waits for it, also on a page that is laid out for its canvas, and that what
// ends at once is not missed.
func TestLoads(t *testing.T) {
	var loads atomic.Int32
	root := tela.C(func() tela.Node {
		v := tela.UseAsync(func(context.Context) (string, error) { loads.Add(1); return "loaded", nil })
		return Div(Canvas(func(c *tela.Canvas) { c.FillRect(0, 0, 10, 10) }, AriaLabel("C")), Text(v.Data))
	})
	for range 50 {
		if p := render(t, webhtml.Options{}, "", root); strings.Contains(p.Body, "loaded") || p.Static() {
			t.Fatalf("a page that does not wait: needs %q\n%s", p.Needs, p.Body)
		}
	}
	if n := loads.Load(); n != 0 {
		t.Errorf("the load ran %d times without being waited for", n)
	}
	for range 50 {
		if p := render(t, webhtml.Options{Wait: 5 * time.Second}, "", root); !strings.Contains(p.Body, "loaded") || !p.Static() {
			t.Fatalf("a page that waits: needs %q\n%s", p.Needs, p.Body)
		}
	}
	// A page with a canvas is rendered for a dark window too.
	if n := loads.Load(); n != 100 {
		t.Errorf("the load ran %d times in 50 pages, want 2 in each", n)
	}
}

// A form of a page of a server is one that the browser sends.
func TestSubmitTo(t *testing.T) {
	to := &core.FormAction{Key: "f:0", Takes: func(name string) bool { return name == "a" }}
	form := func() tela.Node {
		return Form(core.SubmitTo(to), Input(Name("a"), Value("x")), Input(Name("b")), Textarea(),
			Button(Text("Send")), Button(Type("reset")), Button(Type("button")))
	}
	r := webhtml.New(webhtml.Options{Served: true})
	p, err := r.RenderFor(t.Context(), core.NodeOf(tela.C(func() tela.Node {
		return Div(tela.C(form), tela.C(form), Button(Text("Outside")), Input(Name("a")))
	})), "/", &core.SentForm{Key: "f:0", At: 1, Fields: []core.FormField{{Name: "a", Value: `"<`}, {Name: "b", Value: "c"}}})
	if err != nil || !p.Static() {
		t.Fatal(err, p.Needs)
	}
	const rest = `><input><textarea></textarea><button type="submit">Send</button><button type="reset"></button><button type="button"></button></form>`
	want := `<div><form method="post" novalidate><input type="hidden" name="_tela" value="f:0:0"><input name="a" value="x"` + rest +
		`<form method="post" novalidate><input type="hidden" name="_tela" value="f:0:1"><input name="a" value="&quot;&lt;"` + rest +
		`<button type="button">Outside</button><input></div>`
	if p.Body != want {
		t.Errorf("the body is\n%s\nand not\n%s", p.Body, want)
	}
	if w := strings.Join(p.Warnings, "\n"); len(p.Warnings) != 4 || !strings.Contains(w, `the request of the form has no field "b"`) || !strings.Contains(w, "a field without a Name is not sent") {
		t.Errorf("the warnings are %q", p.Warnings)
	}
	p, _ = r.RenderFor(t.Context(), core.NodeOf(tela.C(func() tela.Node { return Form(tela.C(form)) })), "/", nil)
	if p.Static() {
		t.Error("a form in a form needs no program")
	}
}
