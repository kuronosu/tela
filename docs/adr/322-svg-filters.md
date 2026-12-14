# ADR-322: SVG filters as filter graphs of layers

- **Date:** 2026-12-13
- **Status:** Accepted (the owner's scope). Amends §13.

## Decision

`gfx.FilterGraph` is a `PushLayer` filter: a filter region and primitives (every one resvg supports) whose inputs are the source, its alpha or earlier results, in local space. A layer holds graphs or other filters, not both. `internal/svg` converts `filter` (elements, lists, CSS functions) as usvg does; feImage draws document elements, and other images are transparent for now.

The rasterizer evaluates a graph in filter space: device pixels along the local axes (a rotation or skew is applied to the result, as resvg does), cut to the clips within the destination, at a lower resolution where the cost would pass its limits. The arithmetic is filtra's (resvg). The GPU renders such a layer with the rasterizer and draws the result; the PDF writer rasterizes it like any filter.

## Why

SVG icons and illustrations use filters. One CPU evaluator keeps results deterministic and equal on every backend; graphs are rare enough that the GPU does not need its own.

## Changes

`gfx` (filtergraph.go, `Builder.Replay`), `raster` (graph*.go), `gpu` (layer.go), `svg` (filter.go).
