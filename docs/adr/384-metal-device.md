# ADR-384: A Metal device, for iOS first

- **Date:** 2026-12-24
- **Status:** Proposed. It needs a run on a phone: nothing on the machine that wrote it runs Metal. Would extend 281, 282 and 288, and 382's third point.

## Decision

`internal/gfx/gpu` gets a third device, over Metal, for `telagpu` builds of iOS. `internal/metal` holds its bindings (a leaf, like `internal/vk`; purego, no cgo), apart from UIKit so that macOS can take them.

1. **The shaders are the Vulkan ones.** SPIRV-Cross translates the checked-in SPIR-V (`shaders/metal.sh`); the MSL is checked in, and the system compiles it when the device opens, with fast math off. A test ties each file to its SPIR-V.
2. **It does not wait for the GPU**, like WebGPU's (ADR-354): one pending command buffer, three submissions on their way, shared memory reused when they end. A failed submission loses the device, which is opened again a second later, three times at most.
3. **Frames reach the window on a `CAMetalLayer`** over the view's layer, through `platform.LayerPresenter` (iOS only, optional). A `Present` takes the layer away. In the background nothing is given to the GPU.
4. **`tela build -ios` builds with `telagpu`**, so a phone draws with its GPU by default (ADR-288). `TELA_RENDERER=cpu` goes in `tela.env`, a file of the app that stands in for the environment, which `tela run -ios` writes.

## Why not

- **MSL by hand:** a third source to keep equal to the others, with no compiler here to say so.
- **MoltenVK:** a C++ library to ship.
- **An IOSurface as the layer's contents** (ADR-382's plan): the same device, plus the pacing and the reuse of buffers that `CAMetalLayer` does.

## What it changes

Nothing for desktops and browsers. Once accepted: ARCHITECTURE §5 (the leaf `internal/metal`) and §15 (presenting on iOS).
