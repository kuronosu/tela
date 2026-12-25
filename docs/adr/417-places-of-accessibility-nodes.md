# ADR-417: The place of an accessibility node is measured from its scroll container

- **Date:** 2026-12-25
- **Status:** Accepted. Amends ADR-246 and ADR-277.

## Decision

- **`AccessNode.Bounds`, and the boxes of `Layout`, are measured from the content of the scroll container that moves the node**, `Scroller` (0: the window). The container has where its content starts, `Origin`. A wheel notch sends the container alone. The scroller comes from the containing-block chain, so a fixed or absolute node that escapes a container names an outer one.
- **`AccessTree.Bounds` and `Layout` give the place in the window**, when a client asks. Every bridge reads them, but the web's, which places each element in its parent's and answers no client.
- **A client hears of a scroll by the container's offset**, and of the nodes that show in the window or did (`AccessTree.Moved`): UIA's BoundingRectangle and IsOffscreen for the ones that a client has, AT-SPI's `showing`, and `bounds-changed` for who asked for it. The rest moved out of sight. Chromium raises only the scroll percent, and has the same tree (`AXRelativeBounds`, `AXScrollChange`).
- Tests and tools still get window coordinates from `Tree.Semantics`.

## Why

A notch over 8,600 nodes took 12 ms in core and 10 to 27 ms in a bridge, 3 MB to a `tela dev` host. It takes 5 µs and at most 0.9 ms, 390 bytes.

## What it changes

Platform contract v31, remote protocol 33. `internal/core/accessplace.go` has the rules for transforms. What a scroll does not explain, such as a row inserted above the others, still sends what it moves.
