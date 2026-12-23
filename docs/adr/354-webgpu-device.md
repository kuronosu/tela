# ADR-354: The GPU renderer in a browser, through WebGPU

- **Date:** 2026-12-23
- **Status:** Proposed (extends ADR-281, ADR-282 and ADR-350; the owner reviews)

## Decision

- Programs for `js` draw with `internal/gfx/gpu`, without a build tag: the same Encoder, a device over `navigator.gpu`, and the shaders ported to WGSL function by function (TestShaderTwins).
- A frame is a list of commands in the program's memory that one call gives to a JavaScript interpreter (`webjs/webgpu.js`): a call per draw would cost more than encoding it.
- The page asks for the device beside the download, and the shaders compile while the app starts. The first frame waits 400 ms at most; a later device takes over then.
- The CPU rasterizer draws without WebGPU, with a software adapter, with `telaOptions.renderer = "cpu"`, after a lost device (another is asked for, three times) and where a pixel drawn at the start does not come back (some browsers show an empty canvas, without an error).
- No WebGL2: without storage buffers the instances, edges and taps need another encoding, and a second set of shaders to keep equal to the rasterizer, for browsers that the CPU already serves.
- The script goes in a `<script>` element; `web.Handler`'s policy has its hash. Another server with a policy adds it, or the CPU draws.

## Why

SIZES

## Changes

ARCHITECTURE §13. `gpu.Frame.Flushed`, `platform.CanvasPresenter`, `chromium.Options.GPU`; `core`'s GPU files build with `telagpu || js`.
