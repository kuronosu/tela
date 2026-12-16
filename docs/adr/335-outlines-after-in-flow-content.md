# ADR-335: Outlines are painted after their outline root's in-flow content

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-045 (the painting order of `internal/core/paint.go`).

## Decision

A box painted in flow no longer paints its outline right after its own content. Its outline root (the nearest ancestor that is the root, positioned or a stacking context, or that paints atomically: a flex or grid item, an atomic inline) paints the outlines of the boxes it paints in flow after its content and in-flow children, in tree order with a box's descendants before it, then its own outline, then its participants of z-index 0 and above, then its scrollbars. Each outline keeps the overflow clips of its ancestors and the scroll space of its box (chunks of its own, as hoisted boxes). The outlines of a paragraph's inline elements go with it unless it clips. Which boxes are outline items is decided when the boxes are placed, and the lists read it like the participants.

## Why

Chromium 159 (Blink's descendant and self outline phases) draws an outline over the blocks that follow its box, under a positioned box that follows it, and a stacking context's own outline under its positioned children; flex and grid items paint as inline blocks; scroll containers and overflow-hidden ancestors only clip. Tela painted every outline with its box, so a later sibling covered it, on screen and on pages (`TestChromiumOutlines`, `TestPrintParallelFlows`).

## Changes

`internal/core` (paint.go, inline.go, record.go, layer.go): `Box.oitem`, `ioutl`, `outl`; outline chunks (`layer.outl`).
