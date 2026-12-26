# ADR-447: What was left of the GPU renderer

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-283 and ADR-354.

## Decision

- **Explicit synchronization on Wayland** (`wp_linux_drm_syncobj_v1`) where the compositor has it and the render node has timelines. A buffer is busy until its release point signals, not until `wl_buffer.release`. The acquire point is signaled already: the renderer still waits for its copy before it presents.
- **WebGPU** copies a frame's new atlas pictures in the regions they make together, as Vulkan does.

Left as they are:

- **Resizes:** a target and a buffer a frame cost 1.3 to 1.8 ms. Larger ones need a contract where a buffer is not the window's size, in every backend.
- **Textures' limits:** 32768 pixels on the RTX 3060 Ti, 16384 on the UHD 630, 8192 in a browser. Layers, masks and backdrops are clipped to the window, so only an image pattern gets there.
- **NV12 dmabufs:** they need public API, a fourcc with a matrix and a range, before planes in two dmabufs matter.
- **The dashboard's slow frames:** on the UHD 630 they are the GPU's time (13 to 18 of 18 to 28 ms). In the theme switch it is the JPEG of the other wallpaper, decoded.

## Why

The kernel's fences do not cover every driver (NVIDIA's), so a released buffer could still be read. 500 new glyphs in a page took 15 to 18 ms to submit on the UHD 630 and take 5 to 9.

## What it changes

Nothing breaks. Windows on X11 have no explicit synchronization.
