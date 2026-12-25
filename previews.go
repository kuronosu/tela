package tela

import (
	"sort"

	"github.com/kuronosu/tela/internal/core"
)

// Preview is one screen of a package for `tela snapshot`, `tela inspect` and
// [Previews]: the component to show, and optionally a wrapper that
// supplies what the screen reads from context.
//
// Root is a [Component]: a node such as Settings(), a function that returns tela.C(settings), or a struct
// component value. The local state of a preview is seeded through the fields
// of a struct component, with no global:
//
//	type Main struct{ InitialTab string }
//
//	func (m Main) Build() tela.Node {
//	    tab, setTab := tela.UseState(m.InitialTab)
//	    ...
//	}
//
//	var Previews = tela.Previews{
//	    "open": {Root: Main{InitialTab: "open"}},
//	}
//
// State that comes from a context is seeded with Wrap, which receives the
// root as a node and returns it inside the providers the screen needs:
//
//	var Previews = tela.Previews{
//	    "mocked": {
//	        Root: Main{},
//	        Wrap: func(n tela.Node) tela.Node { return AppState.Provider(mockState, n) },
//	    },
//	}
//
// A preview can show the screen in a theme and a color scheme of its own,
// which win over the package's App:
//
//	var Previews = tela.Previews{
//	    "Light": {Root: Main{}},
//	    "Dark":  {Root: Main{}, ColorScheme: tela.Dark},
//	    "Brand": {Root: Main{}, Theme: &brandTheme},
//	}
//
// A Preview is itself a Component that builds Wrap(Root): the CLI mounts
// exactly that, and a test mounts a preview the way the CLI does with
// telatest.Mount(t, Previews["mocked"]), which applies its Theme and
// ColorScheme too, as does an App whose Root is a Preview, for tela.Run
// and tela.Main. Only a Preview that is the root counts: the
// theme and the color scheme belong to the window, so one that a component
// returns, deeper in the tree, applies its Wrap and not its Theme or
// ColorScheme, and dev mode warns.
type Preview struct {
	// Root is the screen. It must not be nil.
	Root Component
	// Wrap, when not nil, receives the node of Root and returns what is
	// mounted instead, normally Root inside the Provider of every context
	// it reads. It runs each time the preview builds and may not use
	// hooks: put state in a component.
	Wrap func(Node) Node
	// Theme, when not nil, replaces the theme of the package's App (or
	// the default theme) for this preview: its color tokens, radius and
	// fonts, as App.Theme sets them.
	Theme *Theme
	// ColorScheme, when Light or Dark, is the color scheme of this
	// preview: it wins over the App's and over the system's preference
	// (tela snapshot --dark), as App.ColorScheme does; System (the zero
	// value) leaves them.
	ColorScheme ColorScheme
}

// Build returns the node the preview mounts: Root, or Wrap(Root) when Wrap
// is set. It panics when Root is nil. In dev mode it warns when it is not the
// root and has a Theme or a ColorScheme, which only the root's count.
func (p Preview) Build() Node {
	if p.Root == nil {
		panic("tela: Preview needs a Root; for example tela.Preview{Root: tela.C(Settings)} or tela.Preview{Root: Settings{}} for a struct component")
	}
	if (p.Theme != nil || p.ColorScheme != System) && DevMode() && !core.BuildingRoot() {
		core.DevWarning()("preview-below-root", func() string {
			return "tela: a Preview below the root has a Theme or a ColorScheme, which are the window's and are ignored here: mount the Preview as the root (tela.App.Root, telatest.Mount), or use h.Scheme for the color scheme of a part of the screen"
		})
	}
	n := core.NodeOf(p.Root)
	if p.Wrap != nil {
		return p.Wrap(n)
	}
	return n
}

// Previews are the named screens of a package, for `tela snapshot` and
// `tela inspect`. Define one as a package-level
// variable called Previews:
//
//	var Previews = tela.Previews{
//	    "Login":    {Root: LoginScreen()},
//	    "Settings": {Root: Settings{InitialTab: "account"}},
//	}
//
// Each Root is a component, so it may use hooks. The CLI renders the
// preview selected with --preview NAME; without the flag it renders the
// first name in byte order (see [Previews.Names]), so a name such as "1
// Login" can pick the default. A package with a single screen can define
// `func Preview() tela.Node` instead, which is built as a component of its
// own (it may use hooks). See [Preview] to start a screen in a given state.
type Previews map[string]Preview

// Names returns the preview names in the order the CLI uses: sorted by
// bytes. The first is the default preview.
func (p Previews) Names() []string {
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
