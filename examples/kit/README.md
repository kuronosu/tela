# kit

The gallery of package [`kit`](../../kit): one page for each component with its
variants, sizes and states, plus an Introduction and an Internationalization
page. Everything on screen is a kit component laid out with `h` elements and
theme-token classes.

| Default style, light | "Rounded" style, dark |
|---|---|
| ![the Introduction](../../docs/images/kit.png) | ![the Button page in the Rounded style, dark](../../docs/images/kit-dark.png) |

## Run it

```sh
CGO_ENABLED=0 go run ./examples/kit                      # a window
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/kit  # the browser
```

It is also online at <https://telaui.dev/examples/kit/>. Each page has a preview
of its own name, and there are `Gallery`, `Gallery Rounded`, `Gallery Arabic`,
`Internationalization es` and `Internationalization ar`:

```sh
CGO_ENABLED=0 go run ./cmd/tela snapshot --preview Button -o button.png ./examples/kit
CGO_ENABLED=0 go run ./cmd/tela snapshot --preview "Gallery Rounded" --dark --scale 2 -o kit.png ./examples/kit
CGO_ENABLED=0 go run ./cmd/tela inspect --preview Select ./examples/kit   # the aria snapshot
CGO_ENABLED=0 go run ./cmd/tela dev --preview Calendar ./examples/kit     # work on one page
```

A preview is as tall as the window; add `--size 1280x1500` to see a long page
whole.

## What it teaches

| Topic | How the gallery does it | Where |
|---|---|---|
| Each component | A realistic composition for each variant and state, built from the captioned stages of `demo.go` | a file for each component or group: `button.go`, `fields.go`, `menus.go`, `dates.go`... |
| Restyling every component | `kit.StyleProvider` with `kit.DefaultStyle()` plus edits of class strings: the "Rounded" style, without copying any source | `styles.go` |
| Navigation | A vertical `kit.Tabs` as the sidebar (one tab stop, arrows select) and package `router`: each page has a path, back works, and in a browser each has its address and title. Below 768 px the pages move to a menu | `gallery.go` (the window), `pages.go` (the list of pages and their paths) |
| Dark mode | `tela.SetColorScheme`; with theme tokens no `dark:` class is needed | `gallery.go` |
| Translation and right to left | `i18n.Provider` with embedded ICU catalogs (`locales/`), the root's direction from the locale, and the texts that kit says by itself translated by the same catalogs (`tela.*` messages) | `i18n.go`, `intl.go` |

The calendars and date pickers pin "today" (`today` in `dates.go`) so that
screenshots do not change from day to day. An app leaves `Today` unset.

`icons/` is a Lucide subset made with `tela icons gen` (`icons/gen.go`), with
its license.

## Test it

```sh
CGO_ENABLED=0 go test ./examples/kit
TELA_UPDATE=1 CGO_ENABLED=0 go test -run TestGolden ./examples/kit   # then look at the PNGs
```

The tests render every preview in both schemes with dev mode on, fail when a
component of package `kit` has no page (`kit_test.go`) or a text lacks a translation
(`catalog_test.go`, `translated_test.go`), drive the gallery with the keyboard
alone (`keyboard_test.go`), and check that pages left alone ask for no frames
(`idle_test.go`).
