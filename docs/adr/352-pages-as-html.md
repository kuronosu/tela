# ADR-352: Screens as HTML pages

- **Date:** 2026-12-23
- **Status:** Accepted (layer 2 of ADR-350)

## Decision

`internal/webhtml` renders a component to HTML and CSS. `core.BuildMarkup` mounts it once without a window, with hooks at their first values and no effects, and the elements become the tags their kind and role say.

- **CSS from rules, not from computed styles.** Classes are computed with symbolic lengths and tokens (`style.Symbols`: `p-4` is `1rem`, `bg-primary` a custom property), one rule per distinct class string and context, variants nested in it. Pages stay responsive, and "the last class wins" holds, since Tela resolves it before the CSS is written.
- **A page that needs no program ships none.** Handlers, effects, timers, loading and textures need one, and the page says which. Links do not.
- `tela build -web` writes one page per route without parameters: the whole site when no page needs the program, else what is shown inside `#tela` until its first frame. `-static[=false]` chooses. `telatest.SiteJSON` renders them, in a generated test as for `tela snapshot`.
- Fonts are cut to their Latin glyphs, with the whole file for the rest; a program that takes the page over uses the same files (ADR-353).

## Why

A program is 4 MB compressed; a page of text is 5 kB. It is also found, indexed and read aloud before any program runs.

## Changes

New: `internal/webhtml`, `core.BuildMarkup`, `router.StaticPaths`, `telatest.SiteJSON`. Layout, from comparing with Chromium: an image keeps its ratio when a min or max size changes it, and a grid does not stretch it.
