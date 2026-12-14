# ADR-334: The items of a row break each on its own on a page

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-328 and ADR-330.

## Decision

A page that ends inside a row of a flex box laid out in rows or of a grid (in-flow items side by side) breaks each item on its own, as Chromium breaks them (parallel flows, CSS Fragmentation 3): each item is a flow with its own gaps, break values, orphans and widows, rows inside it recurse, and the page's part of the row ends at the page's end. A monolithic item that does not fit, or an item with no place to break, moves the page's end before the row when a gap fits. The next page shows each item's rest from where it broke, and what follows the row below the tallest rest. A page is drawn as slices: the document's part, then one strip per item (from halfway between items), each clipped and shifted on its own, with the fills below each part (the row's container and its ancestors, an item stretched to its row) and the repeated header and footer bands of the flow they belong to: a table in an item repeats them in its column, and an outer table's footer goes to the page's end.

## Why

Chromium's PDFs of rows with a column of text beside split blocks, of nested rows and of nested tables (TestPrintParallelFlows, TestPrintNestedTables) differed from Tela's one cut per page: columns broke before their room ran out, and a short item beside a long one moved to the next page.

## Changes

`internal/core/print.go`: flows, rows and positions per page (`pageFlow`, `pageRow`, `flowCut`), slices per item. `PrintPage.Top` of a page after a broken row is the row's end less the tallest rest, which can be before the end of the page before.
