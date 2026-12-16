# ADR-328: Pages and PDF export

- **Date:** 2026-12-13
- **Status:** Accepted. Amends §5, §10, §17.

## Decision

`tela.Paginate(root, PDFOptions)` lays a tree out once, in a tree of its own, at the paper's width less the margins over the scale (Puppeteer's `Format`, `Width`, `Height`, `Landscape`, `Margin`, `Scale`), `print:` on, light unless set; `ExportPDF` writes it with `internal/gfx/pdf`. `break-before-*`, `break-after-*`, `break-inside-*` are Tailwind's (column values ignored; `left`, `right`, `all` are `page`).

- **Breaks** fall between line boxes or boxes, never through a line, an image or a scroll container that overflows vertically (one that overflows only sideways breaks like any box, as in Chromium): forced first, else the last nothing avoids; orphans and widows 2; a box taller than a page is cut.
- **Pages** are the composed frame with the root's content moved and clipped (backgrounds sliced); fixed boxes repeat; sticky boxes stay in flow, those of a scroll container where they stick in it.
- `desktop.Print` gives the PDF and a band renderer to `Desktop.Print` (ADR-327); `telatest` has pages and print dialogs; `tela snapshot --pdf`.

## Why

One layout engine: pages are cuts of the laid-out document. Web developers know Puppeteer's names.

## Changes

`internal/core/print.go`, `print.go`, `desktop/print.go`, `telatest/print.go`, `internal/gfx/pdf/pdftest`. Not done: repeated table headers, `@page` margin boxes.
