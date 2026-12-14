# ADR-332: Bidi spans in text, and the SVG text gaps

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-321.

## Decision

`text.Paragraph.Bidi` holds nested spans with a `Direction` and a `UnicodeBidi` (embed, isolate, bidi-override, isolate-override, plaintext). As Blink does, their control codes (CSS Writing Modes §2.4.2: LRE/RLE, LRI/RLI/FSI, LRO/RLO, PDF/PDI) go into the input of the bidi algorithm only: the levels of the codes are dropped, so text, clusters, carets and hit-testing keep their indices. SVG text maps `unicode-bidi` and `direction` onto them per chunk, as Chromium does (resvg ignores both).

The SVG text gaps, each measured against Chromium 159: an sbix font draws Skia's strike (the smallest at least the size, else the largest), which Chromium draws; `font-size-adjust` applies in CSS only, as in Chromium, and `font-optical-sizing: none` leaves `opsz` at the axis default (`Query.NoOpticalSize`); `glyph-orientation-*` and `text-rendering` are no longer parsed, since Chromium draws text as if they were absent. App icons draw SVG text with the fonts of `internal/stdfonts`. In a `use` copy, a cycle cut is keyed by the chain of uses from the resource whose content holds the copy, as usvg's copies are.

## Why

Chromium is the oracle where resvg differs (ADR-095). Keeping indices means the editing and selection code needs no change.

## What it changes

`internal/text` (`Paragraph.Bidi`, `TextStyle.NoOpticalSize`), `internal/svg`, `cmd/tela/internal/appicon`. HTML inline `Dir` isolation (ADR-090) can now use `Bidi` but is not wired.
