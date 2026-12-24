# counter

The first app to read: a card with a large number and a button, styled with
Tailwind classes. A click adds one (`tela.UseState` and a `tela.Setter`), and
`hover:`, `active:` and `transition` restyle the button under the pointer. It is
all in `main.go`.

![counter](../../docs/images/counter.png)

```sh
CGO_ENABLED=0 go run ./examples/counter                      # a window, 800x600
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/counter  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --size 800x600 -o counter.png ./examples/counter
CGO_ENABLED=0 go run ./cmd/tela inspect --size 800x600 ./examples/counter   # aria snapshot; --layout for boxes
CGO_ENABLED=0 go test ./examples/counter                     # TELA_UPDATE=1 rewrites the goldens
```

`Preview()` returns `Counter()`, which is `tela.C(counter)`, so `UseState` works when
it is rendered alone.

## Compared with Chromium

The tests also compare this screen with the same markup in HTML and Tailwind CSS
as Chromium draws it: boxes and text baselines within 0.02 CSS px, and pixels
within the bounds in `compare_test.go`. The reference is in `testdata/chromium/`
and Chromium is not needed to run the tests. To make it again (with `chromium`
and the Tailwind CLI):

```sh
TELA_CHROMIUM=1 TELA_TAILWIND=/path/to/tailwindcss \
  CGO_ENABLED=0 go test -run TestRegenerateChromium ./examples/counter
```
