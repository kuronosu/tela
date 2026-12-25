# ADR-418: The GPU opens in the background and is tried again

- **Date:** 2026-12-25
- **Status:** Accepted. Amends ADR-281, ADR-284, ADR-287.

## Decision

- **Nothing waits for the device.** The driver loads beside the start of the app and the device opens beside its first frame, which the CPU rasterizer draws; the GPU takes the windows over with a full frame. The first pictures of a program may so differ from the later ones by the tolerance of ADR-282.
- **Compiled shaders are kept** in the user's cache folder, `tela/gpu`, a file for each device that every program of Tela shares (about 1 MB). Whatever is wrong with a file costs a compilation, never an error.
- **What failed is tried again.** A window goes back to the GPU after 1, 4, 16 s and so on, six times at most in a row; a lost device is replaced after 1, 4 and 16 s, as already in a browser. One Vulkan instance stays until the process ends: without it NVIDIA's driver, loaded again for each device, did not load after 26 times.
- **More pipelines of the same shader**, for the insides of images and for soft shadows, and a table for the corners of wide shadows. An image larger than the device's textures is drawn in tiles.
- A window presented without a copy gives its framebuffer back at rest.

## Why

Opening the device took 95 to 140 ms of every start, and 1.5 s of the first one of each new program: now the window of `examples/hello` is there in 38 ms, as with the CPU (RTX 3060 Ti). A full GPU memory, a driver reset or a sleep pass, and an application stays open for days. The large shadows and images were most of the slow frames of an integrated GPU.

## What it changes

ARCHITECTURE §13 as it is. `internal/core/gpuopen.go`, `gpuhost.go` (its comment has the whole of it), `internal/gfx/gpu/vulkan_cache.go`, `shadowtable.go`, `image.go`.
