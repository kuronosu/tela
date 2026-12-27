# Tela

Tela is a UI framework written in **pure Go**, for the desktop and the browser:
no cgo, no webview, no native toolkits. You write components (structs with a
`Build` method, or functions) with React-style hooks and style them with
Tailwind v4 classes, and Tela draws every pixel itself on Linux, Windows, macOS
and the web, and as an experiment on [phones](Phones). The same tree also renders without a window, to a PNG and to a text
tree, so both people and coding agents can build and check interfaces.

![Hello, Tela: the headline example rendered by Tela](https://raw.githubusercontent.com/kuronosu/tela/main/docs/images/hello.png)

```go
func Counter() tela.Node {
	count, setCount := tela.UseState(0)

	return Div(Class("flex items-center justify-center h-full bg-stone-200"),
		Div(Class("flex flex-col items-center gap-6 w-80 p-10 rounded-2xl",
			"bg-stone-50 border border-stone-300 shadow-xl text-stone-800"),
			Span(Class("text-sm font-medium tracking-widest text-stone-500"), Text("COUNT")),
			H1(Class("text-8xl font-bold tracking-tight tabular-nums"), Textf("%d", count)),
			Button(Class("w-full py-3 rounded-xl bg-stone-800 text-stone-100 font-medium",
				"hover:bg-stone-700 active:scale-95 transition"),
				OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }),
				Text("Increment"),
			),
		),
	)
}
```

> **Status: pre-1.0.** The public API may still break between minor versions;
> the [changelog](https://github.com/kuronosu/tela/blob/main/CHANGELOG.md) lists
> each break. [Platform Support](Platform-Support) has what works on each system.

## Guides

**Start**

| Page | What you learn |
|---|---|
| [Getting Started](Getting-Started) | Install, write a counter, run it, render it without a window |
| [Elements and Props](Elements-and-Props) | The elements and props of package `h`, and how they compose |
| [Hooks](Hooks) | State, effects, timers and goroutines, memoization, context, refs, values that move without a rebuild |
| [Events](Events) | Pointer, keyboard, focus, drag, long press, wheel |

**Look**

| Page | What you learn |
|---|---|
| [Styling](Styling) | Tailwind classes, typed style props, variants, dark mode |
| [Theming](Theming) | Semantic colors that follow the color scheme, radius, fonts, class aliases |
| [Fonts](Fonts) | System fonts, bringing your own, and what they cost in a binary |
| [Animation](Animation) | Transitions, springs and tweens, enter and exit, layout animations |
| [Icons](Icons) | `h.Icon`, the Lucide set, a set from your own SVG files |
| [Canvas](Canvas) | A browser's 2D drawing context as a Go function |

**Components**

| Page | What you learn |
|---|---|
| [Kit](Kit) | Ready-made components in the look of shadcn/ui, and how to restyle them |
| [Aria](Aria) | The behavior of components with no look: press, overlays, menus, lists, positioning |
| [Forms and Text Input](Forms-and-Text-Input) | `Input`, `Textarea`, `Form`, `Label`, IME |
| [Scrolling and VirtualList](Scrolling-and-VirtualList) | Scroll containers and their API, long lists |
| [Accessibility](Accessibility) | Roles, ARIA props, screen readers, aria snapshots |
| [Internationalization](Internationalization) | Message catalogs, plurals, numbers and dates, right to left, switching the language |

**Apps**

| Page | What you learn |
|---|---|
| [App Structure](App-Structure) | Where the state goes, and how to split an app that grows |
| [Routing](Routing) | Screens with addresses, back and forward |
| [Platform Support](Platform-Support) | What works on Linux, Windows, macOS and in a browser |
| [Phones (experimental)](Phones) | The same app on Android and on an iPhone: what it needs, how to run it, what works |
| [Windows and Desktop](Windows-and-Desktop) | Several windows, title bars, dialogs, notifications, the tray, settings, app folders |
| [Desktop Integration](Desktop-Integration) | Drag and drop, the clipboard, shortcuts, one running instance, links and file types, secrets, native menus |
| [Web Apps](Web-Apps) | The same app in a browser, with its server and pages made on it |
| [SQLite](SQLite) | A database in an app, without cgo |
| [Audio](Audio) | Playing, synthesizing and recording sound, media keys |
| [Video](Video) | Playing video, codecs, streams |
| [Camera](Camera) | The camera and photos, on the desktop and in a browser |
| [Updates](Updates) | Packages that update themselves from a signed manifest |

**Tools**

| Page | What you learn |
|---|---|
| [Testing](Testing) | `telatest`: mount, click, expect and compare images, without a window |
| [CLI](CLI) | The `tela` command: `new`, `dev`, `snapshot`, `inspect`, `lint`, `verify`, `mcp`, `build`, `package` |

## API reference

Every symbol is documented on pkg.go.dev. These docs also carry the same doc
comments as generated pages, which in addition list the fields and
methods of the event, state and element-handle types (pkg.go.dev shows only
the aliases for those).

| Package | On pkg.go.dev | Here |
|---|---|---|
| `tela` | [docs](https://pkg.go.dev/github.com/kuronosu/tela) | [API-Reference-tela](API-Reference-tela) |
| `h` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/h) | [API-Reference-h](API-Reference-h) |
| `aria` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/aria) | [API-Reference-aria](API-Reference-aria) |
| `kit` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/kit) | [API-Reference-kit](API-Reference-kit) |
| `desktop` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/desktop) | [API-Reference-desktop](API-Reference-desktop) |
| `audio` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/audio) | [API-Reference-audio](API-Reference-audio) |
| `video` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/video) | [API-Reference-video](API-Reference-video) |
| `camera` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/camera) | [API-Reference-camera](API-Reference-camera) |
| `form` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/form) | [API-Reference-form](API-Reference-form) |
| `telatest` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/telatest) | [API-Reference-telatest](API-Reference-telatest) |
| `i18n` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/i18n) |  |
| `router` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/router) |  |
| `web` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/web) |  |
| `update` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/update) |  |
| `oauth` | [docs](https://pkg.go.dev/github.com/kuronosu/tela/oauth) |  |

## More

- [`docs/llms.txt`](https://github.com/kuronosu/tela/blob/main/docs/llms.txt) is
  the short guide for coding agents, with
  [recipes](https://github.com/kuronosu/tela/tree/main/docs/llms) of one area
  each; every code block is checked against the API.
- [`examples/`](https://github.com/kuronosu/tela/tree/main/examples) has whole
  apps to imitate.
- [`docs/ARCHITECTURE.md`](https://github.com/kuronosu/tela/blob/main/docs/ARCHITECTURE.md)
  is the design of Tela itself.
