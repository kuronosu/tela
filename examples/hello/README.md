# hello

The smallest screen that looks like something: a headline, a tagline and a rule,
styled only with Tailwind classes, with no state.

![hello](../../docs/images/hello.png)

```sh
CGO_ENABLED=0 go run ./examples/hello                      # a window, 800x450
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/hello  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --size 800x450 --scale 2 -o hello.png ./examples/hello
CGO_ENABLED=0 go test ./examples/hello                     # TELA_UPDATE=1 rewrites the goldens
```
