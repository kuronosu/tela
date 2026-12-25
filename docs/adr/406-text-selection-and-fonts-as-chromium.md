# ADR-406: Selection, spaces, hyphens and installed fonts closer to Chromium

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-070, ADR-269, ADR-270, ADR-271 and ADR-279.

## Decision

- **Selection (271):** `user-select` and `::selection` are read for each span, and an image in a selection is tinted. The highlight is translucent, as Chromium's. On Linux what the user selects goes to the primary selection (`platform.PrimarySelection`, remote protocol 29) and a middle click pastes it in a field; a password never goes there. A Windows double click takes the spaces after the word, and a Mac right click selects the word. The rows of a `VirtualList` that a selection covers stay mounted, 256 at most.
- **`space-x-*` in a paragraph (070)** is a margin of the elements, no longer an empty box between them.
- **Hyphenation (270):** a word that spans split is hyphenated by parts, each in its own language, never between two.
- **Installed fonts (269):** a variable font counts with all its weights. For Chinese, Japanese and Korean text with a language, a family of its region that has half of the characters goes first. Color glyphs are slanted, never emboldened.
- **CFF (279):** go-text does not get the CFF table of a font with GPOS lookups and no kerx; Tela reads the outlines from the file's bytes. A Hebrew run without the `hebr` script takes the full font.

## Why

Each was a known difference from Chromium, and one Noto Sans CJK took 20 MiB of memory, now 4.
