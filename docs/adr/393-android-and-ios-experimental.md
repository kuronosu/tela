# ADR-393: Android and iOS, experimental

- **Date:** 2026-12-24
- **Status:** Accepted by the owner on 2026-12-27, as an experiment in every release, instead of a branch and versions of its own. Amends ADR-001 and §1, §2, §5, §15 and "Never use cgo" of `AGENTS.md`.

## Decision

`GOOS=android` and `GOOS=ios` (arm64) become experimental platforms: the same trees, layout, text and pixels, with a backend each. Android first, since it can be built and tested from Linux.

1. **No C, instead of no cgo, for these two only.** They need a program loaded by a host (`c-shared`) or linked by the system's rules, which Go does only with `runtime/cgo`. Go 1.28 has one in Go and assembly: `CGO_ENABLED=bindings` with `GOEXPERIMENT=cgobindings`. No C source and no C compiler, only a linker (`ld.lld`, `ld64.lld`). Desktops and browsers stay at `CGO_ENABLED=0`.
2. **Android** (`internal/platform/android`): `libapp.so` exports the native methods of a small Java shim, written in Go with `//export`. The shim holds what only Java can: the Activity, `InputConnection`, later `AccessibilityNodeProvider` and permissions. It leads and Go never calls Java: Go sets a flag and signals an eventfd, and the shim asks. So the system's C functions, bound by name, are enough, and purego is not needed. Pixels through `ANativeWindow`, then the Vulkan device.
3. **iOS** (`internal/platform/uikit`): UIKit through purego's Objective-C, for now with an app delegate, later on `UIScene`. Pixels as the layer's image, then an IOSurface and a Metal device, which macOS gains too. The program links on Linux without Apple's SDK: `tela build` writes the linker's stub libraries from the `//go:cgo_import_dynamic` lines of Go and purego.
4. **An app does not change.** A library's `main` is not called by the runtime, so the backend calls it, by linkname, on a goroutine with a thread of its own: the UI thread. Android's main thread only queues work for it.
5. **Contract**, one version before the backends, with fakes in `telatest`: insets (safe area and keyboard), lifecycle with the surface lost, back, orientation, memory pressure.
6. **Text under a finger** is that of ADR-410, with the edit menu of the system (`platform.EditMenuer`, iOS 16 and Android). iOS asks the user about each paste, except those of its own menu, whose words are in the phone's language by `CFBundleAllowMixedLocalizations`.
7. The desktop backends are kept out where a backend is chosen, not in each file: GOOS=android satisfies `linux`, and ios `darwin`.

## What was tried (Go 1.28rc1, `CC=/nonexistent`)

| Check | Result |
|---|---|
| A Go library loaded by Android's linker and libc (Termux's image; amd64, and arm64 under qemu): runtime, `JNI_OnLoad` in Go, calls into C, callbacks, one from a foreign thread | pass |
| `gfx/raster`, `text`, `layout`, `platform/headless` and `telatest` with `-short`, goldens included, there (amd64) | pass |
| Tela's packages for ios/arm64 | compile |
| `examples/hello` and an app with a list and a field in the emulator (Android 16, x86_64): taps, a fling, the on-screen keyboard with composition, dark mode, rotation, Home and Back and return with the state kept | pass |
| An APK for arm64 | builds |
| An app with a list and a field on an iPhone 17 (iOS 27.2), built, signed and installed from Linux: touch, scrolling and the keyboard | pass |
| Frames there while a list scrolls (CPU rasterizer, 1206x2334 px) | 95 to 113 a second; 2 to 7 ms for a pass, plus 2 ms for UIKit to take it |
| An Android phone | **not tried** |

purego, up to its main branch of 2026-12-18, does not compile in this mode for either system. iOS and Vulkan call through pointers and need it. On iOS only a file that asks for cgo is in the way, and `tela build` builds with a copy that does not have it. On Android it lacks an import of `dlopen` and `dlsym` from `libdl.so`: some 20 lines, tried in a copy. A `replace` does not reach Tela's users, so it has to go upstream, or be vendored.

## Risks

- `cgobindings` is an experiment that Go 1.28 ships and may change, and its proposal (golang/go#81450) is on hold. Phones are released on it all the same, on `go1.28rc1` until Go 1.28 is out (planned for February 2027): only `tela build`, `run` and `dev` with `-android` or `-ios` use it, and everything else stays on the `go` line of `go.mod`, Go 1.27.
- The App Store needs Apple's SDK, so a Mac or a macOS runner, whatever links on Linux.

## Why not

- `CGO_ENABLED=1` with the NDK and Xcode: works today, and makes every user install a C toolchain.
- Go as a child process on Android: no JNI, but the system kills such processes and the GPU's surface has to cross.
- A WebView over the web build: contradicts "no webview". A browser on the phone already runs it.

## Changes

Now: `internal/platform/android`, behind Go 1.28's build tag `cgobindings`; build tags of `internal/platform/auto`, `assoc`, `internal/audio/device/auto` and `internal/core`'s IOSurfaces, with a test that walks the imports; Android's font families; the Mac's keys on iOS. And the documents above, with the page Phones of the wiki.
