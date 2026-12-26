# ADR-444: the frames of a dialog on the CPU rasterizer

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-200 and ADR-275.

## Decision

- **A layer that only fades one rectangle on pixel boundaries has no surface**
  (`raster.fadeRect`): a scrim is a fill at the layer's opacity, as on the GPU
  (ADR-286). In the other layers, runs of 128 equal pixels are blended as fills.
- **A small change under a scrim that appears** (the ring of the button that
  opens the dialog) spoils its own place, not the window (`damager.widest`).
- **A cached backdrop serves its filter at any opacity:** a glass pane that
  fades blurs once.
- **On Wayland, a minute without a third buffer** puts the delay of its trim
  back to one second.
- **The frame that removes a scrim stays whole:** the page under it would hold a
  framebuffer (20 MB at 2880x1800) for as long as the dialog is open.

## Why

Raster time at scale 2 on an i5-10400 with 4 threads, on a loaded machine;
medians of interleaved runs but where said:

- kit's dialog in a 1280x800 window, whose scrim fades over some ten frames:
  176 → 85 ms in all to open, 179 → 86 to close.
- At 1440x900, a page that fades 19 → 11 ms a frame, a glass pane 21 → 12.
- The dashboard's palette opened again from a button with a focus ring: its
  first frame 47 → 3 ms (one run of each).

Changing one of 1000 leaves costs 0.5 ms, so recording stays as it is.

## What it changes

No pixel. The parts of a split rectangle that read each other through a glass
box, which drew wrong pixels since ADR-275, are drawn in an order that keeps
what they read (`TestOverlayOverSmallChange`, `TestRandomOverlays`).
