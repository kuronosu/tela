# ADR-325: The coverage of overlapping contours is that of their union

- **Date:** 2026-12-13
- **Status:** Accepted. Amends the fill rule's coverage in ARCHITECTURE §13 (CPU rasterizer).

## Decision

A pixel where contours of one path overlap takes the area of the part inside the fill rule, the union, and no longer the fill rule applied to the integral of the winding number (which counted a pixel half covered twice as full, and cancelled windings 1 and -1). The integral stays where it is exact, bit for bit: a row whose monotone chains neither overlap in x nor reach windings other than 0 and one value of magnitude 1 is accumulated as before. The other rows are swept in strips that keep the x order of their lines, with a running winding, as Skia's analytic rasterizer does; the lines' parts on the union's boundary are accumulated into a second row, which gives the pixels whose windings make the integral wrong. All in integers: deterministic across architectures (ADR-027) and independent of bands and regions.

## Why

Strokes, glyphs of variable fonts and canvas paths overlap themselves; the integral made their inner joins and crossings up to 255 levels wrong, where Chromium (Skia) is right. vello_cpu has the same limit as the integral.

## Changes

`internal/gfx/raster` (`union.go`, `fill.go`); goldens and digests where contours overlap; the GPU backend's coverage masks follow. Strokes of text and paths cost more to fill (rows with overlaps are swept).

**Amended 2026-12-15 (ADR-337):** the union is defined pixel by pixel, not by a sweep of the row; what is above on strips of a row holds for the strips of a pixel. A row is still divided into groups of pieces that share no pixel column and close (winding 0 on both sides), and the groups whose chains lie side by side keep the integral.
