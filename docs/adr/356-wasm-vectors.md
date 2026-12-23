# ADR-356: Vector instructions in the browser's rasterizer

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews. Extends ADR-350; ADR-041 (the CPU rasterizer) stays the reference.

## Decision

- The rasterizer's inner loops are kernels (`internal/gfx/raster/kernels.go`), written in portable Go, which defines the pixels.
- In WebAssembly a second version uses 128-bit vectors through `simd/archsimd`, Go 1.27's experiment: three files `*_simd.go` under `goexperiment.simd && wasm && !go1.28`. Any other build, a later Go included, takes the portable version, so an API change cannot break one.
- `tela build`, `run` and `dev` set `GOEXPERIMENT=simd` for a page's program with Go 1.27, not for its server. `GOEXPERIMENT=nosimd` turns it off. A plain `go build` for `js/wasm` works without it.
- Both versions give the same bits: tests compare them in node over random and edge inputs. Goldens do not change.

## Why

Go on WebAssembly has no assembly and one thread. In node, a whole repaint of the dashboard takes 290 ms at 1080p before, 121 with the portable kernels and clips that cost only their edges, and 74 with vectors; at x2, 1026, 366 and 203. So vectors are worth 1.6 to 1.8 times on frames that are mostly drawing (1.1 on a scroll), for 49 KB more of program, 8 to 16 compressed.

WebAssembly's vectors need Chrome 91, Firefox 89 or Safari 16.4; an older browser cannot load the program, and there is no second copy for it.

## Changes

`internal/gfx/raster`, `cmd/tela` (`simdEnv`). On a new Go version: check the files against its `archsimd`, then move the `go1.28` tags and `simdEnv`.
