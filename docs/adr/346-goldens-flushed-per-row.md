# ADR-346: Goldens are PNGs flushed after every row

- **Date:** 2026-12-22
- **Status:** Accepted (the owner approved it). Amends ADR-022.

## Decision

`golden.Image` (and so `App.Golden`, `GoldenScales`) and `golden.WriteBestPNG` write a PNG whose deflate stream ends a block after every row (`internal/testutil/golden/rowpng.go`): the same pixels and color types as `image/png` and the same heuristic for the five row filters, readable by any decoder, with best compression. An update (`TELA_UPDATE=1`) leaves a golden whose pixels did not change as it is, whoever encoded it.

## Why

`image/png` compresses the picture as one stream, so a single changed pixel changes every byte after it, and git, which stores a changed file as a delta, found nothing in common between two versions of a golden. The history of the repository held 365 MB of PNG, 250 MB of them goldens that already existed: ADR-337 changed 774 goldens by 17 pixels each and added 71 MB. With a flush per row the rows a change does not reach keep their bytes; measured on 190 of those goldens, a second version cost 1.6 MB in the pack instead of 16 MB, and a first version about 6% more (the 1252 goldens re-encoded below grew from 100.4 to 106.4 MB). A change that touches most pixels (a color, a theme) still costs the whole file.

## Changes

`golden.writePNG` and `WriteBestPNG` use `encodePNG`; the 1252 committed goldens that `image/png` wrote were re-encoded once, pixel for pixel (ADR-027's bit-exact comparison is unchanged); the pictures other tools write (Chromium's, the docs' and the site's images, lucide's references, written by its own module) stay as they were. Regenerating goldens in bulk once per phase, not after each fix, remains the way to keep a change small.
