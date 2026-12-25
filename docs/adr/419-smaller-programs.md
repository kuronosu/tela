# ADR-419: Smaller programs: what goes, and what stays linked

- **Date:** 2026-12-25
- **Status:** Accepted. Extends ADR-035 and ADR-244.

## Decision

- **The index of the installed fonts is Tela's own** (`internal/text/fontindex.go`). go-text's fontscan gives only the directories: its index is compressed and written on every start, so every app linked a compressor.
- **`internal/core` imports neither `encoding/json` nor `log/slog`.** Importing them is enough to link them. The inspector gives plain structs, and the tools encode them.
- **`TestCoreNotLinked`** (`examples/kit/link_linux_test.go`) keeps the three out of `examples/hello`.
- **SVG stays in every app.** Made optional it would save 0.7 MB of 16 on Linux and 0.28 MB of the 4.8 of a browser's download, but an app that shows an `.svg` file would compile and fail when it runs, and `tela lint` cannot see the paths made at run time.
- **`kit.Markdown` stays in `kit`:** 0.23 MB, 0.03 on macOS, for a break.
- **The headless backend, WebP and GIF stay:** under 0.2 MB each, for a documented switch and common formats.

## Why

A saving that asks nothing of the app is worth taking. One that turns a working app into one that fails when it runs has to be worth more than 4 to 6%.
