# ADR-435: gradients and images in the CSS of an SVG

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-095 and ADR-329.

## Decision

- **`internal/gfx/cssimage`, a package below `svg` and `style`, has the
  gradients of CSS** (the type, its parser and its paint) and the tiles of a
  layer. It imports only `gfx`. The classes of an element and an SVG file share
  them; each brings how it reads a color and a length.
- **The background of the root is painted where the document is drawn,** in that
  box and in its pixels, under all of the root and also where the `viewBox` does
  not reach: Chromium does so with an `<img>`; resvg paints the `viewBox`. So
  `Doc.Record` leaves it to `DrawRecorded`, which now takes the options.
- **`mask-composite` applies to the whole mask,** as the specification says and
  as the classes do. Chromium applies an operator only inside the clip of its
  layer.
- **The limit of 2^19 characters of text stays:** an SVG may come from anywhere,
  and that is already the text of a book. A declaration has at most 64 layers and
  32 KB of text besides its URLs.

## Why

`svg` cannot import `style` (ARCHITECTURE section 5), and a second parser of
gradients would drift from the first.

## What it changes

The bars that `preserveAspectRatio` leaves now have the color of the background.
