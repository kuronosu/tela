# ADR-333: Paths that are not monotone are covered from the boundary of their union

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-326 and ARCHITECTURE §13 (GPU backend).

## Decision

A path whose flattened polygon is not one monotone polygon (stars, rings, stroked polylines and dashes, glyph outlines) is covered by the quad shader from the boundary of its union: an exact integer sweep on the rasterizer's grid cuts the edges where they meet, a ray from each chain gives the winding beside it, and the chains with the rule's inside on one side only are kept, turned one way; seams (opposite edges along one line) are dropped. Its winding is 0 or 1, so the shader's sum is the union coverage of ADR-325. The boundary, cut into pieces of at most 64 px along the edges, is kept with the shape's atlas entry for the frames after. The atlas still takes edges along one line the same way, more than 16 crossings per edge or 4096 edges in the boundary, an analysis costlier than rasterizing the picture, more than 128 contours (a long dashed line, which would sum many edges at every pixel), and paths under a color matrix that colors transparent pixels (edges along one line and the contour limit: amended below).

Amended the same day: a piece reads the winding of its left side (the edges left of it summed) and is drawn only in the rows and columns its edges reach, and the pieces of a row that read nothing else, the same, are one; a panel's border, 1 px thick, is drawn in its rows, not in 16 px cells, its long sides by one instance each. And the crossings per edge go from 4 to 16: wide strokes on tight curves and square-capped dashes overlapping along a curve, 5 to 10 per edge, cost a third of their first picture in the atlas (TestEdgeCoverage's dashes 87 -> 91 of 100).

Amended again (dense dashes): edges along one line the same way (a contour drawn twice, square caps of dashes that overlap along a side) are cut at both ends of the part they share, like seams; the ray of the part finds the others along it, the winding right of it is the left one plus all their directions, and it is kept once, by the edge numbered first. The 128-contour limit goes: in place of it, a shape of 128 edges or more whose contours come one after the other along its box (the dashes of a straight line) goes to the atlas, before any analysis, when its box holds fewer than 4 pixels per edge (1 px wide vertical dashes of a period of 8 px or less) or it is 4 rows tall at most (a horizontal dashed line). Rays at one height share one sorted row of crossings, and bands of heights are powers of two.

Amended 2026-12-15 (what a pixel sums): a piece's draw costs its pixels times its edges, 0.27 ns each on the UHD 630. A piece is cut in two, again and again, while that saves more sums than an instance is worth (4096), and a shape has up to 8192 pieces: past 512 it was drawn in tiles of 1024 px, each pixel summing every edge of the tile (the area under 300 points over 2700 x 1200 px: 49 ms a frame on the UHD 630, whose driver resets the device after 640; a line of 1,000 points sums ten times that). The sides of a border are one instance each way. A contour casts one ray, the windings carried across its crossings, and a closed path no wider than its stroke is its outer contour, without an analysis.

Amended 2026-12-15 (what is kept): the edges kept take at most 16 MiB, in the process's memory. When one more does not fit, the shapes that neither this frame nor the one before it drew go, once a frame, and a shape there is still no room for is cut again by the frames that draw it. A line of 1,000 points across 2880 x 1800 px takes 0.9 MiB, and a canvas that draws a new one every frame kept the 60 of the last second (53 MiB; ten lines, 530); the dashboard's session, under the limit, keeps 9.2 MiB at most.

A shape that stays is not moved to the atlas after some frames. It would draw 2 to 3 times faster on the UHD 630, but a level apart from the frames before it: a region drawn again must have the full frame's pixels (TestRegion), so what draws a shape depends on the shape alone.

## Why

examples/canvas at 2400x1900 rasterized and uploaded 9.5 pictures a frame: p95 18.1 → 5.3 ms (RTX 3060 Ti) and 22.6 → 11.8 ms (UHD 630), frames over 16.7 ms 52 → 0 and 85 → 2, within two levels of the rasterizer. The dashboard's atlas peak goes from 20 to 4 MiB. The amendment: the dashboard's settle frames on the UHD 630 draw in 1.30 ms (1.47 before it, 1.27 from the atlas).

The second amendment: on the frame that first draws them, the test dashes of 154 to 214 contours the limit sent to the atlas cost 5.5 to 8 times less from their edges, and dashed lines turned 3 degrees or more from an axis up to 14 times less; dashed lines along an axis cost the rasterizer as much or down to half, and their pictures, kept, a third of their edges on the UHD 630. TestEdgeCoverage's dashes 91 -> 94 of 100 from edges, turned glyphs 75 -> 77 of 77.

## Changes

`internal/gfx/gpu`: `overlap.go`, `edges.go`, `cover.go`; the shader set is unchanged.
