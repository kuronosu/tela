# ADR-401: A bounded router history, Markdown footnotes and in-document links

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-298.

## Decision

- A `router.Router` keeps 50 entries, Chromium's `kMaxSessionHistoryEntries`: a navigation past them drops the oldest. In a browser the page's history is the browser's to bound. Alt+Left behind a modal dialog stays, as in Chromium.
- `kit.Markdown` has footnotes as GitHub draws them: raised numbers, and at the end a region "Footnotes" with a link back to each reference. The parser is goldmark's, ported to `internal/gfm` like its other extensions (ADR-353) and made proportional. Three built-in labels (ADR-251): `tela.markdown.footnotes`, `.footnote`, `.footnoteBack`.
- A link to `#anchor` of a heading (github-slugger's slugs) or of a footnote is the document's own: it moves the focus and scrolls the target to the top. `OnLink` is not called for it; other `#...` links are as before.
- Blocks out of view are still built: find, selection and the accessibility tree need them, and no `content-visibility` exists to skip only their layout and paint.

## Why

A history without a bound grows as long as the app runs. Documents from GitHub have tables of contents and footnotes, which showed as literal text or did nothing. An app had no way to scroll to a heading, so `OnLink` had nothing to do with those links.
