# ADR-401: Router history, Markdown footnotes and links, OAuth issuer and retry

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-298.

## Decision

- A `router.Router` keeps 50 entries, Chromium's `kMaxSessionHistoryEntries`: a navigation past them drops the oldest. In a browser the page's history is the browser's to bound. Alt+Left behind a modal dialog stays, as in Chromium.
- `kit.Markdown` has footnotes as GitHub draws them: raised numbers, and at the end a region "Footnotes" with a link back to each reference. The parser is goldmark's, ported to `internal/gfm` like its other extensions (ADR-353) and made proportional. Three built-in labels (ADR-251): `tela.markdown.footnotes`, `.footnote`, `.footnoteBack`.
- A link to `#anchor` of a heading (github-slugger's slugs) or of a footnote is the document's own: it moves the focus and scrolls the target to the top. `OnLink` is not called for it; other `#...` links are as before.
- `oauth` checks the redirect's `iss` (RFC 9207) against the metadata at the origin of `AuthURL` (RFC 8414 or OpenID), used only if its `issuer` is that origin and its `authorization_endpoint` is `AuthURL`. A server without it, or an issuer with a path, is not checked: `Config` has no issuer.
- `Session.Client` answers a 401 with a refresh and one retry, when the body can be read again. A token refused when new is not refreshed again.
- A rotated refresh token that cannot be stored stays in memory; `SignedIn` returns true with the storage's error, and `State.Err` has it.
- No DPoP (RFC 9449): it needs a key pair kept with the tokens, a proof per request and the server's nonces.
- Blocks out of view are still built: find, selection and the accessibility tree need them, and no `content-visibility` exists to skip only their layout and paint.

## Why

A history without a bound grows as long as the app runs. Documents from GitHub have tables of contents and footnotes, which showed as literal text or did nothing. An app had no way to scroll to a heading, so `OnLink` had nothing to do with those links. A lost rotated token signs the user out at the next start with no cause to see.
