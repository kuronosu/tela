# ADR-456: Overlay scrollbars are painted over the positioned boxes they scroll

- **Date:** 2026-12-27
- **Status:** Accepted. Amends ADR-045 (the painting order of `internal/core/paint.go`).

## Decision

The overlay scrollbars of a scroll container that is not a stacking context are painted by the stacking context around it, right after the highest of its participants (the highest z-index, the last in tree order among equals) that is inside the container, has a z-index of 0 or more and is contained by it: an absolute or fixed box whose containing block is outside does not count. With no such participant they stay after the container's in-flow content. Of nested containers with the same participant, the inner bars go first. A press follows the same order. Classic scrollbars do not move: the overflow clip leaves out their gutters.

## Why

Blink does the same (`PaintLayerStackingNode::CollectLayers`). In Tela a list whose rows were `relative` covered its own scrollbar and took its press; `isolate` on the list was the way around.

## Changes

`internal/core`: `barorder.go`, `scroller.barsOut`, `pieceBars`; `hit.go` collects every participant inside a container when the point is on such a bar of it. Hit-testing itself was read in Blink only in summary.
