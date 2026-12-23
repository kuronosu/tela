# ADR-351: Package web

- **Date:** 2026-12-23
- **Status:** Proposed (layer 3 of ADR-350; the owner reviews)

## Decision

- A function is a value declared once by both sides: `web.Query` (reads: GET, repeated, ETag), `web.Mutation` (changes: POST, never repeated) or `web.Stream`. `Handle` answers it, in a file with `//go:build !js`; `Call`, `UseQuery` and `UseMutation` ask. Three constructors and not one `web.Func`, so that the compiler refuses to query a mutation.
- A call goes to the app's fake (`web.WithFakes`), else the server of `web.SetServer`, else the handler in the program, else the page's server. In process it takes the same encoding, limits, middleware and errors as over HTTP: what works in a test works deployed. The server of `web.Main` ignores `web.SetServer`, which is of the desktop app in the same `main`. What a handler asks of another server takes no cookie of its visitor and keeps none: the jar is the program's, and its visitors are many.
- Only a `*web.Error` or a `web.Code` reaches the caller. Any other error is logged with a reference and is opaque, in dev mode too: a plain `go build` is dev mode.
- `web.Handler` refuses other origins (reads included), other content types and oversized bodies, sets a CSP, and serves what `tela build -web` wrote. A `<base href>` tells the browser's program its base path. `web.Render` is where server-rendered HTML goes in.
- The JSON is `internal/wire`'s: 60 KB of the browser's program compressed, and `encoding/json` 258 KB. `log/slog` brings it too, so that program logs to the console. All of `web` adds 135 KB (3%) to the smallest app, of 4.5 MB.

## Changes

ARCHITECTURE §5: `web` between `oauth` and `i18n`; `internal/wire` a leaf. `internal/core`: `Owner.Go`, `Shared`, `OnWindowState`, and the app in the context of `UseAsync` and `UseGo`.
