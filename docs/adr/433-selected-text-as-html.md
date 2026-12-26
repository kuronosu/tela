# ADR-433: Selected text as HTML, and its drag cancelled

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-271.

## Decision

- **A copy and a drag of static text carry `text/html`** after the plain text,
  which does not change. Fields still paste the text. The primary selection has
  the text alone.
- **Tags come from kinds and roles:** headings, paragraphs, lists, tables, quotes,
  code and links that another program can open. Layout containers leave none. What
  holds the whole selection is written only where Chromium does.
- **Weight, italics, underline, strike and colors** are written, but the theme's
  and the app's text color. A light color goes with its background or not at all.
- **Left out, unlike in Chromium:** sizes, families and pictures. They are those
  of a UI, not of the document that takes the text.
- **`h.OnSelectionDragStart`** bubbles from the pressed text, may change
  `e.DataTransfer`, and cancels with `e.PreventDefault()`. It is not `OnDragStart`:
  that one makes its element draggable, so no selection starts in it.

## Not done

The rows of a long `VirtualList` are not mounted for a copy: 10,000 take 1 s and
500 MB, their effects run, and a drag and a browser's copy cannot wait for a frame.

## Why

Pasted text lost its structure, and the web's `dragstart` can be cancelled.
