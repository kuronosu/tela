<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/src/assets/brand/tela-lockup-dark.svg">
    <img src="site/src/assets/brand/tela-lockup-light.svg" alt="Tela" width="200">
  </picture>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/kuronosu/tela"><img src="https://pkg.go.dev/badge/github.com/kuronosu/tela.svg" alt="Go Reference"></a>
</p>

<p align="center">
  A UI framework in <strong>pure Go</strong>, for the desktop and the browser,
  and as an experiment for phones.<br>
  No cgo, no webview, no native toolkits. Tailwind classes, React-style hooks.
</p>

<p align="center">
  <img src="docs/images/hello.png" alt="Tela rendering a headline: Hello, Tela. Interfaces, woven with Go." width="720">
</p>

Tela draws every pixel itself, like Flutter or a browser, with its own
rasterizer, text layout and CSS layout engine. You write components (structs
with a `Build` method, or functions) with hooks, and style them with the
Tailwind v4 vocabulary. The same tree renders to a window on Linux, Windows or
macOS, to a web page, to the screen of a phone (an experiment), and, with no
window at all, to a PNG you can look at and a text tree you can read, so both
people and coding agents can build an interface and check it.

> **Status: pre-1.0.** Tela is young and its public API may still break between
> minor versions; the [changelog](CHANGELOG.md) lists each break, and
> `tela lint -fix` rewrites what it can. See [Project status](#project-status).

**[Documentation](https://telaui.dev/docs/)** ·
**[Examples in the browser](https://telaui.dev/examples/)** ·
**[API reference](https://pkg.go.dev/github.com/kuronosu/tela)** ·
**[Changelog](CHANGELOG.md)**

## Why Tela

- **Pure Go, always `CGO_ENABLED=0`.** Linux talks the Wayland and X11
  protocols over sockets, Windows calls the system's DLLs and macOS calls
  AppKit through the Objective-C runtime. `go build` makes one executable, for
  any system from any other.
- **Names you already know.** Hooks and events are React's (`UseState`,
  `UseEffect`, `Key`, `OnClick`) and classes are Tailwind v4's, verbatim.
- **Real CSS semantics.** Block, flex and grid layout are checked against
  Taffy's fixtures, and boxes, gradients, shadows, blur, text and SVG against
  Chromium's pixels.
- **Deterministic.** The same tree gives the same pixels on every system and
  architecture, so a test can compare images.
- **Quiet.** Frames are drawn on demand: 0% CPU when nothing changes. A value
  that moves every frame repaints its element without rebuilding a component.
- **Errors that teach.** `unknown class "rounded-xxl"; did you mean
  "rounded-2xl"?`, in the console, in the editor and in CI.
- **A short loop.** `tela dev` puts each save in the open window in under a
  second and keeps your state, text, scroll and focus.

## A first look

```go
package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// Counter shows a count and a button that adds one.
type Counter struct{}

func (Counter) Build() tela.Node {
	count, setCount := tela.UseState(0)

	return Div(Class("flex items-center justify-center h-full bg-stone-200"),
		Div(Class("flex flex-col items-center gap-6 w-80 p-10 rounded-2xl",
			"bg-stone-50 border border-stone-300 shadow-xl text-stone-800"),
			Span(Class("text-sm font-medium tracking-widest text-stone-500"), Text("COUNT")),
			H1(Class("text-8xl font-bold tracking-tight tabular-nums"), Textf("%d", count)),
			Button(Class("w-full py-3 rounded-xl bg-stone-800 text-stone-100 font-medium",
				"hover:bg-stone-700 active:scale-95 transition",
				"focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-stone-800"),
				OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }),
				Text("Increment"),
			),
		),
	)
}

var App = tela.App{Title: "Demo", Width: 800, Height: 600, Root: Counter{}}

func main() { tela.Main(App) }
```

<p align="center">
  <img src="docs/images/counter.png" alt="The Counter example rendered by Tela" width="400">
</p>

This is [`examples/counter`](examples/counter).

## Quick start

You need Go 1.27 or newer and, on Linux, a Wayland or X11 session. Apps for
[phones](docs/wiki/Phones.md), an experiment, are built with Go 1.28, which `tela`
downloads for them.

```bash
export CGO_ENABLED=0
go install github.com/kuronosu/tela/cmd/tela@latest

tela new my-app && cd my-app   # a counter, a test and go.mod, ready to run
tela dev .                     # edit and save: the window reloads, state kept
tela snapshot -o app.png .     # the screen as an image, without a window
tela inspect .                 # the screen as text
```

`inspect` prints what a screen reader, a test or an agent sees:

```yaml
- text: COUNT
- heading "0" [level=1] [src=counter.go:18]
- button "Increment" [src=counter.go:19]
```

To try the examples, clone the repository and run
`CGO_ENABLED=0 go run ./examples/dashboard`.
[Getting Started](docs/wiki/Getting-Started.md) goes on from here, and
[`tela build`, `run` and `package`](docs/wiki/CLI.md) make what you ship: an
AppImage, a deb or a flatpak, a zip or an MSIX, a macOS application, a web app or,
as an experiment, an APK or an IPA.

## What is in it

| | |
|---|---|
| [Styling](docs/wiki/Styling.md) and [theming](docs/wiki/Theming.md) | Tailwind v4 classes and variants, shadcn/ui's theme tokens, light and dark |
| [Hooks](docs/wiki/Hooks.md) and [animation](docs/wiki/Animation.md) | React's hooks, values that move without a rebuild, springs, enter and exit, layout animations |
| [`kit`](docs/wiki/Kit.md) | Ready-made components in the look of shadcn/ui, from buttons to date pickers, that you restyle with data |
| [`aria`](docs/wiki/Aria.md) | The behavior of components with no look, in React Aria's model: overlays, menus, lists, tabs, positioning |
| [Text input](docs/wiki/Forms-and-Text-Input.md) and [i18n](docs/wiki/Internationalization.md) | Fields with undo and IME, message catalogs, plurals, dates and numbers, right-to-left layout |
| [Accessibility](docs/wiki/Accessibility.md) | Screen readers on every system and in browsers, and checks for contrast, targets and focus |
| [Windows and desktop](docs/wiki/Windows-and-Desktop.md) | Several windows, custom title bars, dialogs, tray, notifications, menus, shortcuts, deep links, secrets, [updates](docs/wiki/Updates.md) |
| [Web apps](docs/wiki/Web-Apps.md) | The same app in a browser, pages rendered on the server, and typed calls between the two |
| [Canvas](docs/wiki/Canvas.md), [icons](docs/wiki/Icons.md), PDF | The browser's 2D drawing API, SVG, printing |
| [Audio](docs/wiki/Audio.md), [video](docs/wiki/Video.md), [camera](docs/wiki/Camera.md) | Players, recording and photos, with HTML's names |
| [Testing](docs/wiki/Testing.md) | Mount, click, expect and compare images, without a window |

## Examples

Each app in [`examples/`](examples) has a README and tests, and most
[run in your browser](https://telaui.dev/examples/).

<p align="center">
  <img src="docs/images/dashboard.png" alt="dashboard example, light" width="49%">
  <img src="docs/images/dashboard-dark.png" alt="dashboard example, dark" width="49%">
</p>

| Example | What it shows |
|---|---|
| [dashboard](examples/dashboard) | Glass panes, tables, a board with drag and drop, a command palette |
| [settings](examples/settings) | A whole form as one value: validation, confirmations, theme and accent. An LLM wrote it from [`llms.txt`](docs/llms.txt) |
| [login](examples/login) | Fields with errors, a password meter, a fake request |
| [chat](examples/chat) | One reducer for the state, a virtualized message list, a growing composer |
| [notes](examples/notes) | A desktop app: files, tray, preferences, SQLite, sign-in and sync |
| [player](examples/player) | A music and video player whose seek bar moves without building anything |
| [canvas](examples/canvas) | A chart, a particle field and a sketch pad |
| [whiteboard](examples/whiteboard) | A board that several people draw on at once, with its server |
| [texture](examples/texture) | A scene the app draws on the GPU, inside a rounded card |
| [kit](examples/kit) | The gallery of components, in light and dark, two styles and three languages |
| [hello](examples/hello) | The smallest screen that looks like something |
| [selftest](examples/selftest) | Tries every part of Tela by itself, on the phone or computer where it runs |

<p align="center">
  <img src="docs/images/kit.png" alt="kit gallery, light, the Introduction" width="49%">
  <img src="docs/images/kit-dark.png" alt="kit gallery, dark, in the Rounded style" width="49%">
</p>

The module [`looks`](looks) gives `kit` the look of Windows 11, GNOME, KDE and
macOS, or of the desktop the app runs on:

<p align="center">
  <img src="docs/images/looks-win11.png" alt="looks gallery, Windows 11" width="32%">
  <img src="docs/images/looks-adwaita.png" alt="looks gallery, GNOME" width="32%">
  <img src="docs/images/looks-breeze.png" alt="looks gallery, KDE" width="32%">
</p>

## Testing without a window

`telatest` finds elements as an assistive technology does:

```go
func TestIncrement(t *testing.T) {
	app := telatest.Mount(t, Counter{}, telatest.Size(800, 600))

	app.Click(telatest.ByRole("button", "Increment"))

	app.ExpectAria(`
		- text: COUNT
		- heading "1" [level=1]
		- button "Increment"
	`)
	app.Golden("counter_clicked.png")
}
```

See [Testing](docs/wiki/Testing.md).

## Tooling for agents

- [`docs/llms.txt`](docs/llms.txt) is a short guide to build with Tela, and the
  recipes in [`docs/llms/`](docs/llms) cover one area each. A test compiles
  every code block against the current API.
- `tela mcp .` lets an agent see, click and type in the app over the Model
  Context Protocol, without a window, while it edits the code.
- `tela lint ./...` finds unknown classes, wrong roles and misused hooks in the
  source, and `tela verify .` cut-off text, low contrast and small targets on
  the screen, in several widths, languages and schemes.

## Project status

Tela runs on Linux (Wayland and X11), Windows, macOS 13 or later and in
browsers, and as an experiment on Android and iPhone.
[Platform Support](docs/wiki/Platform-Support.md) is the table of
features and what each system has of them. In short:

- **macOS** is tested on real Macs in CI, but nobody has used it by hand on one
  yet. Reports are welcome.
- **Tela draws with the GPU** on Linux and Windows (Vulkan) and in browsers with
  WebGPU, and with the CPU on macOS and where there is no GPU. The CPU is fast
  enough for most screens; large glass effects at 2x are not at 60 frames a
  second.
- **A browser** has no tray, global shortcuts, native menus or place for
  secrets.
- **The camera** was never tried on a Mac.
- **Android and iPhone are experimental.** The same app runs there, but Tela has
  only been tried on one iPhone and in the Android emulator, and the Go 1.28 that
  it needs is not released yet. See [Phones](docs/wiki/Phones.md).

The rest is in [known limitations](docs/LIMITATIONS.md), and what comes next in
the [roadmap](docs/ROADMAP.md).

## Contributing

Read [`AGENTS.md`](AGENTS.md) first; it is for people too. In short: never cgo,
only the approved dependencies, everything in English, and visual changes come
with a headless golden that you have looked at.

```bash
CGO_ENABLED=0 go run ./internal/gate   # every check but the full suite
CGO_ENABLED=0 go test ./...            # the full suite
```

[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) is the design and
[`docs/adr/`](docs/adr/README.md) the log of its decisions.

## License

Tela is released under the [BSD 3-Clause License](LICENSE). Third-party code
and the fonts Tela can embed keep their own licenses; see
[`THIRD_PARTY.md`](THIRD_PARTY.md).
