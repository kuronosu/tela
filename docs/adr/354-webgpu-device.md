# ADR-354: The GPU renderer in a browser, through WebGPU

- **Date:** 2026-12-23
- **Status:** Proposed (extends ADR-281, ADR-282, ADR-350; the owner reviews)

## Decision

- Programs for `js` draw with `internal/gfx/gpu`, without a build tag: the same Encoder, a device over `navigator.gpu`, the shaders ported to WGSL function by function (TestShaderTwins).
- A frame is a list of commands that one call gives to a JavaScript loop (`webjs/webgpu.js`): each call from Go costs about 1 µs, and 5 when it returns an object.
- The page asks for the device beside the download, and the shaders compile while the app starts. The first frame waits 400 ms at most; a later device takes over.
- The CPU rasterizer draws without WebGPU, on software adapters, with `telaOptions.renderer = "cpu"`, after a loss (three more devices are tried) and where a drawn pixel does not come back (an empty canvas, without an error).
- No WebGL2: without storage buffers it needs another encoding and a second set of shaders, for browsers the CPU serves.
- `web.Handler`'s policy has the hash of the script; another server's adds it.

## Why

`examples/dashboard` at 2880x1800 (UHD 630), CPU → GPU: first frame 1.74 → 0.83 s, hover p95 142 → 8 ms, theme 1.2 → 0.15 s. It adds 194 KB (3.6%) to the download, mostly the Encoder.

## Changes

ARCHITECTURE §5, §13. `gpu.Frame.Flushed`, `platform.CanvasPresenter`, `chromium.Options.GPU`; `core`'s GPU files build with `telagpu || js`.
