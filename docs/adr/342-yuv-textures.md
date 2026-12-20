# ADR-342: Textures take YUV planes

- **Date:** 2026-12-19
- **Status:** Proposed (the owner reviews). Amends ADR-315 ("NV12 goes to Audio and video"); implements ADR-341's pixels.

## Decision

`(*Texture).SubmitYUV(f tela.YUVFrame, release func()) error` shows a frame of Y'CbCr planes, with ADR-315's rules: never blocks, the latest finished frame wins, `release` once, `Stats`, `NextFrame`, sizes in device pixels. `YUVFrame` is `Width`, `Height`; `Chroma` (`Chroma420`, the zero value, `422`, `440`, `444`, `ChromaMono`); `BitDepth` 8 to 12 (0 is 8; above 8 a sample is two bytes, little-endian, low bits); `Planes [3][]byte` and `Stride [3]int` (0: packed rows); `Matrix` (`BT601`, `BT709`, `BT2020`; the zero `MatrixAuto` is BT.709 from 1280 wide or 577 tall, else BT.601, as mpv guesses); `FullRange`. The planes stay the application's, unread after `release` and never copied with one (without, copied before it returns). Frames are opaque.

**The conversion is integers, specified once** (`gfx.YUV`): chroma upsampled bilinearly, sited at the centre of the luma samples it covers (weights ¼ and ¾ per halved axis, edges clamped); H.273's equations with Kr and Kb as exact decimals, coefficients rounded at 2⁻²⁰ of a level; the sum rounded and clamped to 8 bits. The R'G'B' values are shown as sRGB: no transfer or primaries conversion (BT.2020 is not gamut mapped).

- **CPU:** the rasterizer converts a frame when it first draws it, in row bands on every core, into a buffer of the texture's spares.
- **GPU:** the planes are uploaded, stacked in one texture per stream (R8, or R8G8 for 16-bit samples: formats every Vulkan device samples), and the quad shader converts each tap with the same integers, so a frame drawn pixel for pixel is the CPU's bit for bit. Planes taller than the device's textures go the CPU's way.
- **telatest:** `App.SubmitTextureYUV(l, f)`.

Not covered: other chroma sitings (MPEG-2's left siting is a quarter of a chroma sample away), transfer functions, HDR, alpha planes, imported YUV dmabufs.

## Why

The decoders give planes; a conversion pass of its own would cost every frame on the GPU, and float arithmetic would differ between machines (ADR-027).

## Changes

`tela`, `internal/core/texture_yuv.go`, `internal/gfx/yuv.go`, `internal/gfx/gpu` (image uploads, `quad.frag`), `telatest`. Costs: TBD.
