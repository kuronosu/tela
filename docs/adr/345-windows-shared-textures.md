# ADR-345: Textures import Direct3D shared textures on Windows

- **Date:** 2026-12-19
- **Status:** Accepted by the owner (2027-01-01). Implements ADR-315's import on Windows; amends ADR-315 ("Windows imports wait"), ADR-316.

## Decision

`Texture.Import(tela.D3DTexture{…})`, a type on every OS: the NT handle of a Direct3D 11 texture (`IDXGIResource1::CreateSharedHandle`, made with `SHARED_NTHANDLE` and `SHARED_KEYEDMUTEX` or `SHARED`) or of a Direct3D 12 committed resource (`ID3D12Device::CreateSharedHandle`), its size, its `DXGI_FORMAT`, `Opaque`, `KeyedMutex` and `Key`, and `Adapter`, the LUID of the adapter that made it. The handle stays the application's, which may close it once Import returned: the imported memory holds the resource until the buffer is closed.

- **Formats:** `B8G8R8A8_UNORM`, `R8G8B8A8_UNORM` and their `_SRGB` twins, read as premultiplied sRGB bytes whatever the twin. UNORM ones are sampled where they lie; `_SRGB` ones are imported with their own format and copied on the GPU once per frame, bit for bit, into a texture of Tela's (a mutable format is not asked of an imported image). `Device().Formats` lists them (`Fourcc` is the `DXGI_FORMAT`, `Modifier` 0).
- **Synchronisation:** the keyed mutex (`VK_KHR_win32_keyed_mutex`), acquired with `Key` and released with `Key` in every submission that reads the memory (100 ms timeout), plus the CPU `Fence`, waited off the UI thread as on Linux: with it the acquire never waits. A D3D12 resource, or a texture without a keyed mutex, relies on the Fence alone. Not timeline semaphores: a shared fence would need a handle and a value per frame in `TextureFrame`, and its GPU wait in the UI thread's submission is what a CPU `Fence` avoids; the application waits its own `ID3D11Fence`/`ID3D12Fence` with an event in `Wait`.
- **Adapter:** `Adapter` must be the `deviceLUID` of the Vulkan device that draws the windows (`Device().LUID`); another one is `ErrTextureUnsupported`, before any Vulkan call.
- **No GPU:** a build without `telagpu`, the CPU rasterizer or another OS refuse with `ErrTextureUnsupported` and say to use `SubmitImage`: nothing reads a D3D texture without D3D. A lost device draws the imports no more, and `Submit` returns `ErrTextureUnsupported`.
- ADR-315's rules (release once, latest finished frame wins, `Submit` never blocks) are unchanged.

## Why

The keyed mutex is how D3D11 shares a texture between devices, and makes the writer's work visible to the reader in the submission itself, without a handle per frame. None of it ran on Windows yet: a live test waits for the Intel Arc laptop.

## Changes

ARCHITECTURE §13 (imports on Windows). `D3DTexture` in `tela` and `internal/core/texture_d3d.go`; `gpu.D3DImporter`, `vulkan_import.go` (shared with Linux) and `vulkan_import_windows.go`; `VK_KHR_external_memory_win32` in `internal/vk`; the live test `live_d3d_windows_test.go`.
