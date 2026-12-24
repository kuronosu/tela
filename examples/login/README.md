# login

A sign-in screen on package `kit` in its default style: one card with the form on
the left and a brand panel on the right, which hides below `md:` (768 px). The
link under the form turns the same card into a create-account form, with plain
state and no router. It is the example to imitate for forms.

| Sign in | Create account |
|---|---|
| ![sign in](testdata/login_sign_in_x1.png) | ![create account](testdata/login_create_account_filled_x1.png) |

The server is pretend: it accepts any well-formed e-mail with the password
`weave-2026`, and creates any valid account.

## Run it

```sh
CGO_ENABLED=0 go run ./examples/login                      # a window, 1000x760
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/login  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --scale 2 --preview "3 Wrong password" -o login.png ./examples/login
CGO_ENABLED=0 go run ./cmd/tela inspect ./examples/login   # the aria snapshot
```

Previews: `1 Sign in`, `2 Invalid`, `3 Wrong password`, `4 Signing in`,
`5 Signed in`, `6 Create account`, `7 Create account filled`,
`8 Create account invalid`, `9 Account created`. Add `--size 600x800` for the
narrow layout. To drive it as an agent, `tela mcp ./examples/login`, then `fill`
the fields (`submit: true` presses Enter) and `wait` for the answer.

## What it teaches

| Files | What is in them |
|---|---|
| `model.go` | The values, the rules and the fake server |
| `state.go` | `card`: which form, where its request is, and `Send`, `Restart`, `SwitchTo` |
| `page.go`, `forms.go` | The screen and its two forms |
| `fields.go`, `results.go`, `panel.go`, `parts.go` | Controls, confirmation, brand panel and small pieces |
| `main.go` | `App` and the previews |

- **A form that checks itself.** `kit.UseForm` has the values and the rules
  (`CheckSignIn`, `CheckCreate`): Enter and the submit button land in its
  `OnSubmit`, which calls the page only when nothing is wrong.
- **When errors show.** When a field that was changed is left, and all of them
  when the form is sent, which focuses the first. The button is never disabled
  for a form that is not right: pressing it says what is missing. A `kit.Field`
  with `Error` marks the control `aria-invalid` and gives the message the `alert`
  role.
- **A field and its name.** `kit.Field{Label, Description, Error, Children}` ties
  them to the control: clicking the label focuses it.
- **A request with no goroutine.** `tela.UseTimeout` runs while the status is
  loading, on the frame clock, so a test moves it with `App.Advance` and an idle
  screen draws nothing. For a real network call use `tela.UseGo`.
- **A loading button.** The same `kit.Button` with a spinner and `Disabled`.
- **Show and hide the password.** An icon button in `kit.Input`'s `EndContent`,
  with `AriaPressed` and a name that does not change. Changing `Type` keeps the
  text and the caret.
- **Bound fields.** Each control has a `Bind` to its field of the form
  (`Form.Field`), so typing builds that field and not the page. The bio is a
  `Value` of its own that only its counter reads, in an `h.TextFn`, so a
  keystroke builds no component.
- **A textarea that grows** (`field-sizing-content`, `min-h-16 max-h-40`) and
  `MaxLength`, which counts as HTML does (an emoji is 2).
- **Narrow windows.** `md:grid-cols-2`, `hidden md:flex` for the panel, and
  `min-w-0` on the form column so a long line cannot widen it.
- **Color schemes.** Theme tokens only, so there are no `dark:` pairs.

`icons/` is a Lucide subset made with `tela icons gen`.

## Test it

```sh
CGO_ENABLED=0 go test ./examples/login
TELA_UPDATE=1 CGO_ENABLED=0 go test ./examples/login   # rewrite the goldens in testdata/
```

The tests run the whole flow on the app's clock (`NoSettle`, `Advance`) and are
a model for testing a form. `telatest` and `tela snapshot` draw with the embedded
fonts, which have no CJK glyphs; a window uses the system's.
