package main

import (
	"cmp"
	_ "embed"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// page is one component's page of the gallery.
type page struct {
	// Name is the key of the page: the tab's value and the name of its
	// preview ("DatePicker").
	Name string
	// Label is the sidebar's text ("Date Picker").
	Label string
	// Code is the kit API the page is about, shown under the title.
	Code string
	// Summary is one sentence about the component.
	Summary string
	// Body is the demos.
	Body tela.Component
	// Bare is a page that draws its own heading instead of the title, the
	// summary and the code badge above its body: the Introduction.
	Bare bool
}

//go:embed mark.svg
var markSVG []byte

// mark is Tela's, in the drawing for 32 px.
var mark = tela.MustSVG(markSVG)

// home is the page the gallery opens on.
const home = "Introduction"

// find returns the page called name, or the home page.
func find(name string) page {
	all := sidebar()
	for _, p := range all {
		if p.Name == name {
			return p
		}
	}
	if name != home {
		return find(home)
	}
	return all[0]
}

// path is the page's route, and in a browser its address below the gallery's:
// "/date-picker". The home page is at "/".
func (p page) path() string {
	if p.Name == home {
		return "/"
	}
	return "/" + strings.ToLower(strings.ReplaceAll(p.Label, " ", "-"))
}

// at returns the page of a path, or the home page. Like the router, it looks
// at neither the case nor a slash at the end.
func at(path string) page {
	path = "/" + strings.Trim(path, "/")
	for _, p := range sidebar() {
		if strings.EqualFold(p.path(), path) {
			return p
		}
	}
	return find(home)
}

// screens are the routes of the pages inside frame, which stays as it is from
// one page to the next and has the page in its router.Outlet. Any other path
// goes to the home page.
func screens(frame tela.Component) tela.Node {
	routes := []router.Route{{Path: "*", Element: router.Navigate{To: "/"}}}
	for _, p := range sidebar() {
		if p.Name == home {
			routes = append(routes, router.Route{Index: true, Element: PageView{Name: p.Name}})
			continue
		}
		routes = append(routes, router.Route{Path: p.path(), Element: PageView{Name: p.Name}})
	}
	return router.Routes(router.Route{Path: "/", Element: frame, Children: routes})
}

// Shell is the box that holds a screen of the gallery and sets its
// direction from the language of the window: right to left in Arabic, so
// the header, the sidebar and the page mirror.
type Shell struct {
	Class    string
	Children tela.Node
}

func (s Shell) Build() tela.Node {
	return Div(Dir(i18n.UseFormatter().Dir().String()), Class(s.Class), s.Children)
}

// Gallery is the whole window: a header with the Style picker, the dark
// switch and the Language menu, a sidebar with a tab for each page and the
// selected one. Each page has a path (page.path), so the back and forward keys
// and buttons go through the pages seen, and in a browser each has its address.
// Page, Style and Locale seed its state (a preview starts on
// the page it names, in the style and language it names); they are the names
// the sidebar, the picker and the menu use ("rounded", "es").
//
// The language is the gallery's own: it is held in a state and given to
// i18n.Provider, not to i18n.SetLocale, so it never depends on the system's
// language and a test cannot disturb another. The window is laid out in the
// direction of that language.
//
// The sidebar is a vertical kit.Tabs: one tab stop, the arrow keys move
// through the components and select them, Home and End jump, and Tab goes on
// to the page. The style is provided to everything below the header by
// kit.StyleProvider, the scheme is the app's (tela.SetColorScheme), and the
// Toaster around the page is the one the Toast page's buttons show toasts in.
//
// On a narrow window (a phone, when the gallery runs in a browser) the sidebar
// gives its room to the page, and the header has a menu of the pages instead.
type Gallery struct {
	Page   string
	Style  string
	Locale string
}

func (g Gallery) Build() tela.Node {
	return router.Router{Initial: find(g.Page).path(), Children: screens(window{Style: g.Style, Locale: g.Locale})}
}

// window is the Gallery around the page of the current path.
type window struct {
	Style  string
	Locale string
}

func (g window) Build() tela.Node {
	page, nav := at(router.UseLocation().Path), router.UseNavigate()
	open := func(name string) { nav.To(find(name).path()) }
	styleName, setStyle := tela.UseState(cmp.Or(g.Style, "default"))
	lang, setLang := tela.UseState(cmp.Or(g.Locale, "en"))
	dark := tela.UseColorScheme() == tela.Dark

	// The window is above the Provider of its language, so it asks for it
	// by name.
	tr := trFor(i18n.For(lang))
	all := sidebar()
	tabs := make([]kit.Tab[string], len(all))
	for i, p := range all {
		tabs[i] = kit.Tab[string]{Value: p.Name, Label: p.title(tr), Content: router.Outlet()}
	}

	title := "Tela kit"
	if page.Name != home {
		title = page.title(tr) + " · " + title
	}
	return i18n.Provider(lang, web.Head{Title: title, Description: page.summary(tr)}, kit.StyleProvider{
		Style: styles[styleName],
		Children: kit.Toaster{CloseButton: true, Children: Shell{Class: "flex h-screen flex-col overflow-hidden bg-background text-foreground", Children: Fragment(
			Header{Page: page.Name, SetPage: open, Style: styleName, SetStyle: setStyle.Set, Dark: dark, Lang: lang, SetLang: setLang.Set},
			kit.Tabs[string]{
				Tabs:          tabs,
				Value:         &page.Name,
				OnValueChange: open,
				Orientation:   kit.Vertical,
				AriaLabel:     tr("header.pages", "Pages"),
				Class:         "min-h-0 flex-1 gap-0",
				ListClass: "max-md:hidden h-full w-56 shrink-0 items-stretch justify-start gap-0.5 overflow-y-auto rounded-none border-e border-border " +
					"bg-transparent p-3",
				TriggerClass: "h-8 flex-none px-3",
				ContentClass: "min-w-0 overflow-y-auto",
			},
		)}},
	})
}

// Header is the top bar: the name, the Style picker, the dark switch and the
// Language menu, and on a narrow window the menu of the pages, in two rows.
// Its words are in the language of the window; the menu names each language
// in itself.
type Header struct {
	Page     string
	SetPage  func(string)
	Style    string
	SetStyle func(string)
	Dark     bool
	Lang     string
	SetLang  func(string)
}

func (h Header) Build() tela.Node {
	tr := useTr()
	return Div(Role("banner"), Class("flex h-14 shrink-0 items-center gap-3 border-b border-border px-4 max-md:h-auto max-md:flex-wrap max-md:justify-between max-md:py-2"),
		Div(Class("flex items-center gap-2.5 pr-2 max-md:pr-0"),
			ic(mark, "size-8"),
			Span(Class("text-sm font-semibold tracking-tight max-md:hidden"), Text("Tela kit")),
			kit.Badge{Variant: kit.Secondary, Class: "max-md:hidden", Children: Text(tr("header.count", "{n} components", "n", len(pages)))},
		),
		Div(Class("min-w-40 flex-1 md:hidden"), pageSelect(tr, h.Page, h.SetPage)),
		Div(Class("flex-1 max-md:hidden")),
		Div(Class("flex items-center gap-2 max-md:order-last"),
			Span(Class("text-sm text-muted-foreground max-md:hidden"), Text(tr("header.style", "Style"))),
			kit.ToggleGroup[string]{
				AriaLabel: tr("header.style", "Style"), Variant: kit.Outline, Size: kit.Sm, DisallowEmptySelection: true,
				Value: &h.Style, OnValueChange: h.SetStyle,
				Items: []kit.ToggleGroupItem[string]{
					{Value: "default", Label: tr("header.default", "Default")},
					{Value: "rounded", Label: tr("header.rounded", "Rounded")},
				},
			},
		),
		kit.Separator{Orientation: kit.Vertical, Class: "mx-1 h-5 max-md:hidden"},
		Div(Class("flex items-center gap-2"),
			ic(icons.Sun, "size-4 text-muted-foreground"),
			kit.Switch{
				ID: "gallery-dark", AriaLabel: tr("header.darkMode", "Dark mode"), Checked: &h.Dark,
				OnCheckedChange: func(on bool) {
					if on {
						tela.SetColorScheme(tela.Dark)
					} else {
						tela.SetColorScheme(tela.Light)
					}
				},
			},
			ic(icons.Moon, "size-4 text-muted-foreground"),
		),
		kit.Separator{Orientation: kit.Vertical, Class: "mx-1 h-5 max-md:hidden"},
		Div(Class("flex items-center gap-2 max-md:order-last"),
			ic(icons.Languages, "size-4 text-muted-foreground max-md:hidden"),
			languageSelect(h.Lang, h.SetLang),
		),
	)
}

// pageSelect is the sidebar of a narrow window: a menu of the pages.
func pageSelect(tr trFunc, current string, set func(string)) tela.Component {
	all := sidebar()
	items := make([]kit.SelectItem[string], len(all))
	for i, p := range all {
		items[i] = kit.SelectItem[string]{Value: p.Name, Label: p.title(tr)}
	}
	return kit.Select[string]{
		Items: items, Value: &current, OnValueChange: set,
		AriaLabel: tr("header.pages", "Pages"), Class: "w-full", Props: TestID("page"),
	}
}

// languageSelect is the Language menu: each option is named in its own
// language, and the trigger is named by the current one followed by the
// catalog's word for "Language".
func languageSelect(current string, set func(string)) tela.Component {
	items := make([]kit.SelectItem[string], len(languages))
	for i, tag := range languages {
		items[i] = kit.SelectItem[string]{Value: tag, Label: i18n.For(tag).T("language")}
	}
	return kit.Select[string]{
		Items: items, Value: &current, OnValueChange: set,
		AriaLabel: i18n.For(current).T("languageLabel"), Class: "w-36", Props: TestID("language"),
	}
}

// PageView is the page of a component: its name, what it is, and the demos,
// in the language of the window. Its code badge is Go, so it reads left to
// right in every language.
type PageView struct{ Name string }

func (v PageView) Build() tela.Node {
	tr := useTr()
	p := find(v.Name)
	if p.Bare {
		return Div(Key(p.Name), Class("mx-auto flex w-full max-w-6xl flex-col px-8 py-8 max-md:px-4 max-md:py-6"), p.Body)
	}
	return Div(Key(p.Name), Class("mx-auto flex w-full max-w-6xl flex-col gap-8 px-8 py-8 max-md:px-4 max-md:py-6"),
		Div(Class("flex flex-col gap-2"),
			H1(Class("text-3xl font-bold tracking-tight"), Text(p.title(tr))),
			P(Class("max-w-2xl text-base text-muted-foreground"), Text(p.summary(tr))),
			Div(Class("flex"), kit.Badge{Variant: kit.Outline, Class: "font-mono", Children: Span(Dir("ltr"), Text(p.Code))}),
		),
		p.Body,
	)
}

// Stage is a page on the window's background and under the Toaster,
// without the sidebar: what a preview shows. Locale fixes its language
// (English when empty) and so its direction. A page that sends the user to
// another one (the Introduction's list) changes the Stage to it.
type Stage struct {
	Page   string
	Style  string
	Locale string
}

func (c Stage) Build() tela.Node {
	return router.Router{Initial: find(c.Page).path(), Children: i18n.Provider(cmp.Or(c.Locale, "en"), kit.StyleProvider{
		Style: styles[cmp.Or(c.Style, "default")],
		Children: kit.Toaster{CloseButton: true, Children: screens(
			Shell{Class: "h-screen overflow-y-auto bg-background text-foreground", Children: router.Outlet()})},
	})}
}
