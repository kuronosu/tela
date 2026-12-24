# ADR-359: A smooth zoom: `tela.ScaleFn` and `will-change-transform`

- **Date:** 2026-12-23
- **Status:** Proposed (the owner asked for a smooth zoom on 2026-12-23; reviews the shape). Refines ADR-061 and ADR-275; amends ADR-028: the framebuffer is not the only raster cache while such a box moves.

## Decision

- `tela.ScaleFn` defers the scale to the paint phase, as `TranslateFn` the translation, about the box's `origin-*`.
- `will-change-transform` (CSS's `will-change: transform`; `will-change-auto` undoes it) makes the box a stacking context and a layer. While its transform changes, frames show a picture of its content, moved and scaled. Without the class nothing changes.
- The picture is soft where it is enlarged, up to 1.2 times (1.5 zooming out; 2 with the CPU rasterizer, for which pixels are most of the work). The next one is drawn in 64 px tiles, some in each frame. New content shows in its frame.
- 150 ms after the last change it is drawn as without the class, bit for bit, and no memory, frame or timer is left.
- When a frame needs far more than it can draw, a part stays empty for up to 12 frames.

## Why

Every cache of both renderers is keyed by the exact scale, so a zoom drew everything in every frame: 30 ms in a browser for a small board. Chromium keeps a texture for the same class, but may stay blurred; Tela ends sharp.

## Changes

`internal/core/picture.go` (the rules and their numbers), `raster.Picture`, `gpu` targets that keep pictures. At most two pictures a box, each 2.25 times its part of the window, and in all those of two windows. `examples/whiteboard` uses it. In a browser a frame that a frame asks for now waits until the page showed it.
