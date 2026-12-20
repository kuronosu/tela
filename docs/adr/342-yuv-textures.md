# ADR-342: Textures take YUV planes

- **Date:** 2026-12-19
- **Status:** Proposed (the owner reviews). Amends ADR-315 ("NV12 goes to Audio and video"); implements ADR-341's pixels.

## Decision

`(*Texture).SubmitYUV(f tela.YUVFrame, release func()) error` shows a frame of Y'CbCr planes, with ADR-315's rules: never blocks, latest finished frame wins, `release` once, `Stats`, `NextFrame`, device pixels. `YUVFrame`: `Width`, `Height`; `Chroma` (`Chroma420`, the zero value, `422`, `440`, `444`, `ChromaMono`); `BitDepth` 8 to 12 (0 is 8; above 8, two bytes little-endian); `Planes [3][]byte`, `Stride [3]int` (0: packed); `Matrix` (`BT601`, `BT709`, `BT2020`; the zero `MatrixAuto` guesses BT.709 from 1280 wide or 577 tall, as mpv does); `FullRange`. With a `release` the planes are read in place until it; without one, copied before returning. Frames are opaque.

**One integer conversion** (`gfx.YUV`): centred bilinear chroma, H.273's matrix with coefficients at 2⁻²⁰ of a level, clamped to 8 bits, shown as sRGB (no transfer or gamut mapping). The CPU rasterizer converts a frame when it first draws it, in row bands. The GPU uploads the planes into one R8 or R8G8 texture per stream, and `quad.frag` converts each tap with the same integers: bit-exact at 1:1. Planes larger than the device's textures fall back to the CPU. `telatest`: `App.SubmitTextureYUV`.

Not covered: other chroma sitings, transfer functions and HDR, alpha, YUV dmabufs.

## Why

Decoders give planes; floats would differ between machines (ADR-027).

## Changes

`tela`, `internal/core/texture_yuv.go`, `internal/gfx/yuv.go`, `internal/gfx/gpu` (uploads, `quad.frag`), `telatest`.

## Costs (4:2:0, 8 bits; i5-10400)

CPU (10 bits: +35%): 1080p 12.5 ms on 1 thread, 3.3 ms on 4; 4K 50 and 13 ms. GPU frame drawn again, versus RGBA: RTX 3060 Ti 1080p 0.23 ms (0.20), 4K 0.63 (0.58), 4K shown at half size 0.39 (0.36). UHD 630: 5.5 ms (3.6), 21.5 (13.7), 14.5 (3.9). A new frame's upload adds 0.6 and 2.5 ms (RTX), 1.0 and 4.5 (UHD). Scaled frames on the UHD are the cost to cut next (`gpu/yuv.go`).
