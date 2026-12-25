# ADR-383: The GPU on Android

- **Date:** 2026-12-24
- **Status:** Proposed, with ADR-382. Amends ADR-281, ADR-289 and ADR-382.

## Decision

**The desktop's Vulkan device**, unchanged, with `libvulkan.so` and `VK_KHR_android_surface`. `tela build -android` builds with `telagpu` by default (`-tags ""` for none), and ADR-288's rule holds: hardware devices only, and the CPU rasterizer after any failure.

**Swapchain.** ADR-289's, on the Activity's `ANativeWindow`. Its images have the frame's size and no transform, and `VK_SUBOPTIMAL_KHR` counts as done: the system turns the picture of a rotated phone.

**A surface that comes and goes.** `platform.AndroidSurfacePresenter`, optional like `Win32SurfacePresenter`: the window lends its surface. When the system wants it back, Android's main thread waits until the UI thread has destroyed the swapchain and the `VkSurfaceKHR`, 2 seconds at most; references keep the window's memory valid beyond that, and a frame that fails then is dropped.

**From one to the other.** A window goes from the GPU to the CPU at any time, once the `VkSurfaceKHR` is gone. Not back: `ANativeWindow_lock` connects the surface to the CPU until the system destroys it, so the GPU's frames are read back until the next surface.

**purego** is a later version than `go.mod`'s, with a patch of 20 lines that `tela build` applies to a copy, until it is released with it.

**Switches.** A debuggable app takes `TELA_RENDERER`, `TELA_GPU_TRACE` and others from its intent.

## Why

The device needed no change: in the emulator the screens are the CPU's within one level of 255. Waiting for the UI thread is what winit, Gio and `NativeActivity` do; destroying from the main thread would need locks around every use of the queue.

## Why not

- Pre-rotation: a copy cannot rotate. It saves the system a pass on displays that do not rotate in hardware; it needs measuring on a phone.
- `AHardwareBuffer` with `ASurfaceControl`, which corresponds to the dmabufs of Linux: more code, for control of the timing that nothing asks for yet.

## Changes

`internal/platform/androidsurface.go`, `android/surface_android.go`, `android/shim/purego.patch`; `internal/vk/surface.go`; `internal/gfx/gpu/vulkan_swapchain_surface.go` (Windows' code, now shared) and `vulkan_swapchain_android.go`; `internal/core/gpuwin_android.go`.
