# ADR-353: Files, fonts and size of a web app

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews. Extends ADR-350; amends ADR-244 (fonts) and ADR-253 (settings) for `js`.

## Decision

- **Files.** The page gives Go a file system: a tree in memory, kept in IndexedDB behind it. `os`, settings, logs and crash reports work as they are and survive a reload. Files the user opens, drops or saves are mounted under `/files`. The script is left out when none of the program's packages use files. Secrets answer `ErrUnsupported`: a page has no safe place for them.
- **Fonts.** A browser lists no fonts, so `tela build -web` puts Tela's font files beside the program and text fetches a family when it first needs it. `fonts/*` embed nothing on `js`. Until a file arrives, another family stands in or the text keeps its room empty; the first frame waits at most 1 s. Each Latin font has a slice too (`internal/webfont`): text asks for it first, and for the whole file at its first character outside it. Glyph numbers and features stay, so layout does not change. The pages of ADR-352 name the same files, by content hash, and use the same default fonts when a program takes them over. `tela.FontURL` names other files, such as a font for Japanese. Goldens do not change: this is `js` only.
- **Size.** What a page cannot use (system fonts, the headless backend, debug overlays, OS registration) is not linked on `js`. Settings, logs and Markdown link their code when an app uses them, on every system.
- **Markdown of anyone.** A server renders what its visitors write, so `internal/gfm` has its own parsers of links, emphasis and definitions beside those of the extensions: goldmark's take a time that grows with the square of the text. Nesting, columns, empty cells and references are limited (`limits.go`, `link.go`, `table.go`); what is beyond is text.

## Why

Without fonts, existing apps drew no text. Embedding Inter costs every visit 370 KB inside the program; a file is cached apart and shared by versions. WOFF2 needs a decoder in Go to save a tenth. The browser's own text drawing would give other pixels and measures than Tela's.

## Changes

`internal/webdist` (files.js, fonts), `internal/webfont`, `internal/text` (remote files), `tela.FontURL`, `internal/gfm`.
