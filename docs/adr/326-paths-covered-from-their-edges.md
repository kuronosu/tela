# ADR-326: Monotone paths are covered by the GPU shader from their edges

- **Date:** 2026-12-13
- **Status:** Accepted. Amends ADR-282 (paths through the coverage atlas) and ARCHITECTURE §13 (GPU backend).

## Decision

A filled path, or a stroked line, whose polygon flattened and snapped like the rasterizer's is monotone along x or y (one run up and one down that do not cross, tested exactly in integers) skips the coverage atlas: the quad shader sums, per pixel, the signed area right of each edge, read from a storage buffer of edges. Large shapes are cut like atlas pieces; a line's quad is a parallelogram along it. Nothing is cached, rasterized on the CPU or uploaded. Other paths keep the atlas.

Amended 2026-12-15: a monotone polygon of more than 64 edges keeps its pieces as ADR-333's shapes do. A canvas's dots and links, thousands a frame and never drawn again, have fewer; the smooth line of a chart has a thousand, and cutting it again cost 0.65 ms of every frame that drew it (now 0.02).

Amended 2026-12-15 (turned shapes): the parallelogram is for shapes whose pixels sum at most 2^19 edges in it, such as lines; a larger one is cut like any other. A panel of 2400 x 1200 px with 8 px corners, turned, was one piece of 92 million sums; it is some 300 pieces of 0.4 million (a frame: 13.9 → 3.2 ms on the UHD 630, and 0.4 → 0.7 on the RTX 3060 Ti, where cutting it costs more than its sums did).

## Why

An animated canvas makes new paths every frame: at 2400x1900, examples/canvas spent its GPU frames aging thousands of unused atlas entries, rasterizing on the CPU and uploading 419 pictures (p50: RTX 8.9 ms, UHD 12.5 ms, CPU rasterizer 3.2 ms; after: 1.2 and 2.4 ms). Such a polygon has winding 0 or ±1, so the sum is the exact area under either rule and the union coverage of ADR-325: within two levels of the rasterizer's.

## Changes

`internal/gfx/gpu`: `edges.go`, `Frame.Edges`, `FlagCoverEdges`, `quad.vert` and `quad.frag`; the shader set is unchanged.
