# ADR-337: The union of overlapping contours is defined pixel by pixel

- **Date:** 2026-12-15
- **Status:** Accepted. Replaces how ADR-325 computes the union (its decision stands).

## Decision

The coverage of a pixel where contours overlap depends on two things only: the parts of the path's lines inside the pixel, cut at its sides on the rasterizer's grid, and the winding along its left side, height by height. Strips of the pixel where those parts keep their order are walked with a running winding; the windings seen decide between the integral and the area of the union. Nothing else of the row counts, neither the heights of other lines nor their groups.

The work of a pixel is bounded by its own lines: 64 strips at most past 32 lines, and past 256 lines the integral is kept.

## Why

ADR-325 defined a row by one sweep of all its pieces. Every crossing cut the strips of the whole row, so a chart line of 2000 points took up to 700 times what `main` takes, and an SVG of 6 KB ten seconds. And the ends of lines outside the region decided heights inside it: a partial redraw could differ from the full frame. Sweeping each group apart would not fix that, since one long flat line joins what is inside the region to what is outside.

Pixel by pixel, both go away by construction, with about half the code: charts of up to 5000 points cost 0.7 to 5 times what `main` takes, the SVG 0.14 s, and the coverage is within 4 levels of the exact union, 9 with a hundred lines in a pixel (it was 96 off where lines cross next to a corner).

## Changes

`internal/gfx/raster`: `union.go`, and the goldens and digests with overlaps (one level on 29 pixels of its own goldens). `TestUnionExact` compares with an independent union in floating point, `TestUnionRegion` regions with the full image, `TestUnionWork` counts the work.
