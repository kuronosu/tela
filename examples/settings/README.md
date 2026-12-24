# settings: Darkroom Preferences

The Preferences window of **Darkroom**, a made-up photo editor: a sidebar of five
sections (General, Develop, Export, Safelight, Account) and a footer that says
whether there is anything to save. It is built on package `kit` and shows one
large form done well. It was written from [`docs/llms.txt`](../../docs/llms.txt).
On a window narrower than 768 px, a phone, the sidebar is the first screen and
each section is a screen of its own, with a back button.

![Darkroom, unsaved, dark](../../docs/images/settings.png)

## Run it

```sh
CGO_ENABLED=0 go run ./examples/settings                      # a window, 1100x760
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/settings  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --preview Unsaved --dark --scale 2 -o darkroom.png ./examples/settings
CGO_ENABLED=0 go run ./cmd/tela inspect ./examples/settings   # the aria snapshot
```

Previews: `General`, `Develop`, `Export`, `Safelight`, `Account`, `Unsaved`,
`Invalid`. Add `--size 1100x1700` to see a whole section.

## What it teaches

| Topic | How | Where |
|---|---|---|
| The form is one comparable value | `prefs != saved` is the unsaved state: the footer, a dot on each changed section, and Discard and Save disabled until there is something to do | `prefs.go`, `main.go` |
| Validation that blocks Save | `kit.Field{Error}` under the e-mail and the custom export size, and a footer line that says why | `form.go`, `prefs.go` |
| Theme and accent at run time | `tela.SetColorScheme` and `tela.SetTheme` with a `kit.Theme()` whose `primary` and `ring` are the chosen accent | `main.go` |
| Tokens only | No `dark:` class: the neutrals are light and dark pairs of tokens. The few fixed colors are content (swatches, miniatures) | `main.go` |
| Picture cards as radios | `kit.RadioGroup` with `Render`: a button that takes `RadioState.Props` and `Indicator`, styled with `aria-checked:`, with arrows, roles and names | `form.go` |
| Fields that depend on others | Quality only for JPEG and HEIC, the custom size only for "Custom", the watermark preview only when it is on | `form.go` |
| One screen or two | `max-md:` classes and one state for the screen a phone shows; a `kit.StyleProvider` whose recipe makes the controls 44 px there | `main.go` |
| Confirmations and toasts | `kit.AlertDialog` for Discard and sign out; Ctrl+S (Cmd+S) saves from any control | `main.go` |
| A folder chooser with a fallback | `desktop.PickFolder`, and a toast where there is none | `form.go` |

`lucide/` is a subset of Lucide made with `tela icons gen`. It also holds the
icons that the code in `docs/llms.txt` uses.

## Test it

```sh
CGO_ENABLED=0 go test ./examples/settings
TELA_UPDATE=1 CGO_ENABLED=0 go test ./examples/settings   # rewrite the goldens in testdata/
```

The tests drive the window through every rule above, with the keyboard too, and
check that an idle window asks for no frames.
