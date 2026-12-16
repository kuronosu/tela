# ADR-330: Repeated table headers, page numbers, printing a window

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-328, §10.

## Decision

- **Table headers.** Tailwind's `table-header-group` and `table-footer-group` make an element `display: contents` and a table's header or footer (`style.TableGroup`). On pages its rows repeat as a band of the document (as wide as the table, or an ancestor with nothing beside them) above or below every page the table's body goes on, as browsers repeat `thead` and `tfoot`; not when taller than a quarter of the page (Chromium's limit). A table's first header and footer group count, through `contents` wrappers, later ones are body rows (CSS 2.1 §17.2); nested tables repeat both, the outer header first. A page never ends in a box's bottom padding or border (Chromium): a row whose padding does not fit goes on whole under the header, no sliver of it. kit's Table uses them. A box split at a page's end fills the page below it, as Chromium stretches its fragment (CSS Fragmentation 3 §5.3): to the page's end when its content goes on, up to its content box's end when only its own height does; its decorations and effects are painted there again (slice), under the repeated footer.
- **Split boxes.** A split box's background images and gradients are positioned in its fragments stitched together, as Chromium paints slice: as tall as the fragments (the room each fills, not the margins dropped at breaks), the first one's top border and padding, the last one's bottom ones. The last page is clipped at its content area's end, not the document's: the ink below the end (a shadow) shows, as in Chromium. A box's fragment holds the headers and footers its tables repeat on the page: its background images, outline, mask and clip path count and cover them (Chromium). Its filters apply to each fragment alone, and a blur or a drop shadow shows below the page's part, in the room the break leaves (Chromium). Columns of a row break each on its own (parallel flows): ADR-334.
- **Page numbers.** `PDFOptions.Header` and `Footer`, `func(page, pages int) Node` (Puppeteer's templates): one tree per margin, rendering each page's node in turn (components keep their state), laid out in its margin; none by default.
- **A window's state.** `tela.Snapshot(ref)` returns the element as it shows: its primitives' last props and texts, field values, no components. As Chromium prints a live page: scroll offsets kept, ancestors as `display: contents` elements passing down their inherited properties (not their scheme: the paper's is `PDFOptions.ColorScheme`, light unless the app asks for another; the owner, 2026-12-15), floating elements where they show from it (fixed ones on every page), a texture's frame copied. Paginate mounts it; nothing of the window runs or changes. Rejected: a second Box tree (an Element owns its Box) and components remounted with copied hook state (effects run twice, refs move).
- **Off the UI thread.** `desktop.Print` writes the PDF on a goroutine (counted as a run in flight) and opens the dialog when it is done; its errors reach `done`.

## Why

Pages are cuts of one layout: drawing rows again keeps it. A snapshot is what browsers print: the DOM, not the scripts.

## Changes

`internal/style`, `internal/core` (print.go, printsnap.go, desktop.go), `print.go`, `desktop/print.go`, kit's Table.
