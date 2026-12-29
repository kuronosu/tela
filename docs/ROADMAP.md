# Tela Roadmap

> **Living** document: what is left and where we are, kept short (ADR-165).
> Design lives in [`ARCHITECTURE.md`](ARCHITECTURE.md) and decisions in
> [`adr/`](adr/README.md); finished phases, old status notes and the session
> log are in [`HISTORY.md`](HISTORY.md), versions in [`CHANGELOG.md`](../CHANGELOG.md).
> Future phases have no number: a phase takes the next one when it starts, and
> every open limitation is a task of the phase that fixes it (ADR-218), or, when
> it is small and no planned phase covers it, an entry of Known limitations in
> [`LIMITATIONS.md`](LIMITATIONS.md) (ADR-267, ADR-290).

## Current status

- **Done:** phases 1–35, and what was open here and in the limitations (ADR-383 to ADR-448). The last version is `v0.15.3`, where a suspended window no longer pauses its children (ADR-457); `v0.15.2` had the overlay scrollbars over positioned rows (ADR-456), `v0.15.1` had Android and iPhone as an experiment, and `v0.15.0` phase 35 (Web) and all that followed it. Versions follow ADR-208.
- **In progress:** Android and iPhone (below), which are in every release as an experiment since `v0.15.1` (ADR-393).
- **Next step:** the phase that the owner opens next.

### Waits for the owner

- [ ] Approve the ADRs of phones that are marked "proposed" in [the index](adr/README.md): 390, 391, 394 to 399, 453 and 455
- [ ] Approve ADR-345 (Direct3D textures), once it has run on Windows
- [ ] Listen to the accessibility bridges with NVDA and VoiceOver, which only tests have read since ADR-376 (Orca reads `examples/login` well)
- [ ] Run the Direct3D textures on the Intel Arc laptop with Windows (Smart App Control blocks some test programs): they have never run. The command is in [Live checks](LIMITATIONS.md#live-checks-not-blocking), with the other checks that need a Mac, Windows on real hardware, a phone or another desktop

### How checks run on the owner's machine

- Live window checks run in a separate headless sway with a virtual pointer, not in the owner's Hyprland session, which changes antialiased edges by one or two levels.
- Wine runs in a Docker container limited to 4 CPUs and 8 GB, never on the host (it froze it once).
- `go test ./...` runs only at the close of a phase or a version; before that, only the tests a change needs (ADR-405).
- Slow in one process, so give them `-timeout` or split them by `-test.run`: the race detector on `internal/core` (over 15 minutes), `internal/gfx/raster` for arm64 under qemu (about 10), `examples/dashboard` (7 to 9 on a 4-vCPU CI runner). The dashboard's damage checks play one scale each; `TELA_CHECK_DAMAGE=1` plays all.

## Phases

In order. Each phase ends with verifiable criteria and is not done unless they pass with `CGO_ENABLED=0`. Before starting a task, read the matching row in ARCHITECTURE §20 (references). What needs hardware or a desktop the project does not have goes to [Live checks](LIMITATIONS.md#live-checks-not-blocking) and does not block the phase.

Only Mobile, which is in the releases as an experiment and which the owner has not opened as a phase: what else was open is written, and what needs a machine that the project lacks is in the live checks. The owner opens the next one.

### Mobile (experimental)

Android, then iOS ([ADR-393](adr/393-android-and-ios-experimental.md), accepted; the owner opens the phase). Needs Go 1.28 with `GOEXPERIMENT=cgobindings`.

- [x] Go on Android's linker and libc, with callbacks and `JNI_OnLoad` in Go; Tela's rasterizer, text and `telatest` there
- [x] Desktop backends out of android and ios builds
- [x] An app in the emulator (Android 16), with touch, the on-screen keyboard, dark mode, rotation, pause and resume, on the CPU rasterizer
- [x] CI (approved by the owner, 2026-12-27): both apps built on Ubuntu, and `examples/selftest` in an Android emulator without a GPU
- [x] Decide: "no C" for phones, and one branch and one version for all of Tela
- [ ] When Go 1.28 is out (planned for February 2027): `bindingsGo` in `cmd/tela`, the toolchain of the CI job `test-go-next`, the pages that name `go1.28rc1`, and a release
- [ ] Decide: the Java shim, purego upstream or vendored, the oldest systems (now API 31)
- [ ] Go or no-go: the same on an arm64 phone, with frame times and DNS; an Android phone is still missing
- [x] An app on the owner's iPhone (iOS 27.2), built on Linux: touch, scrolling at about 100 frames a second, the keyboard
- [x] Contract: insets ([ADR-396](adr/396-safe-area.md)): the window is the whole screen, backgrounds go under the system's bars, `App.EdgeToEdge` and the `safe` classes
- [ ] Contract: lifecycle with the surface lost, orientation, memory pressure; fakes in `telatest`
- [x] Android: the GPU (Vulkan, ADR-394), a keyboard that corrects and composes, the system's clipboard for text, Back; in the emulator
- [x] iOS: the GPU (Metal, ADR-395); its comparison tests pass on the iPhone (A19)
- [x] Eleven examples on the iPhone, driven by a test program outside the repository: pictures, typing through `UITextInput`, the keyboard, rotation, scrolling at 106 to 120 frames a second
- [x] `examples/selftest`, an app that tries Tela by itself on the device, in 154 checks, and in 16 more with a person: in the Android emulator (CPU and GPU) and on an iPhone 17 (GPU, 120 frames a second)
- [ ] The same on an Android phone, on each desktop and in browsers, and the 16 with a person
- [x] `examples/chat`, `settings` and `dashboard` on a narrow window
- [ ] The rest of `internal/platform/android`: the keyboard for a field focused at start; the screen is black until the first frame, some 8 s the first time that the app runs in the emulator (the compiled shaders are kept after it, ADR-418); `examples/notes` ends at its start in the x86_64 emulator, whose sandbox forbids a system call of modernc.org/libc (arm64 has no such call; untried)
- [x] `tela build` and `run -android` ([ADR-452](adr/452-tela-build-for-phones.md)) instead of `build.sh`; in the Android emulator: opening, the log, quitting, a crash and its exit status, the icon, another key
- [ ] The same on an Android phone, from Windows and macOS, and with an NDK's `ld.lld`. An icon drawn to the edges (an adaptive icon: launchers put today's on a white square). `versionCode` is always 1
- [x] `tela build` and `run -ios`: the `.ipa`, signed with a key and a profile of the user or by their command, installed by cable, and its log
- [ ] The same from Windows and macOS, on an iPad, with a profile of a paid team, and an icon drawn to the edges (it is put on white today)
- [x] `tela dev` on both, which reinstalls and gives back the state; in the Android emulator, 2.0 to 2.4 s from the save to the app with its state, also when it was off the screen or closed; on an iPhone 17, 4.1 to 4.5 s to the app installed, which the user opens, also after it was locked
- [x] `tela dev` on phones: a build error and a panic shown on the phone; in the Android emulator, not yet on an iPhone
- [ ] `tela dev` on phones: `Preview` and `Previews`, DevTools
- [ ] `tela run -ios` opens the app itself. Two other projects do it on iOS 17.4 and later without Xcode's disk image, by what they document: a tunnel over the cable (`CoreDeviceProxy`), which needs IPv6 and TCP in the program, and Apple's DTX messages. A project of its own
- [ ] Packages for the stores: AAB, with a `versionCode` that grows, App Store
- [ ] The rest of `internal/platform/uikit`: hardware keys tried on the phone (written, never run), autocorrection, dictation and the space bar's cursor tried by hand, VoiceOver, `UIScene`
- [ ] Android, drawing with the CPU: in the emulator (Android 16) each frame leaves a descriptor open, some 25 a second while something moves, of the 32768 of an app. It is Android's `Surface::lock`: an app in Java that draws with `lockCanvas` does the same. A phone is untried
- [ ] On iOS, pipelines of their own for images and wide shadows (`PipelineImage`, `PipelineShadow`), as Vulkan has: the quad's draws them, which may cost frames on large ones; unmeasured
- [ ] On phones: `pointer-coarse:` stays on with a mouse connected (`SystemSettings.Pointers` is always a finger); a notification's link (`Notification.Open`) works only while the app runs
- [x] Sound on both, playing and capturing ([ADR-397](adr/397-audio-on-phones.md)); heard on an iPhone 17 (39 checks, no underrun); in the Android emulator, without anybody hearing it
- [x] The system's decoders on both, H.264, HEVC and AAC, and VP9 and AV1 where the chip has them ([ADR-398](adr/398-system-codecs-on-phones.md)); in the Android emulator
- [x] The decoders on an iPhone 17: H.264, HEVC of 8 and 10 bits, VP9, AV1 and AAC, to the last bit; 1.5 ms for a frame of 1080p
- [x] A decoder of the iPhone stopped now and then: iOS calls out for every packet but one, and Tela waited for it; that frame is skipped now, after six later ones or 100 ms. Whether iOS or the callback of purego loses it is not known
- [x] Selecting text with a finger, the system's edit menu and its text size ([ADR-410](adr/410-touch-on-the-desktop.md)); on an iPhone 17 and in the Android emulator
- [ ] Proposed, not approved: showing what an app draws with the phone's GPU without a copy; `examples/texture` draws its scenes with the CPU on both. Android needs a public type for `Texture.Import`, such as `tela.HardwareBuffer` (an `AHardwareBuffer`, `VK_ANDROID_external_memory_android_hardware_buffer`, which the emulator has; it has no dmabufs), and the example keeps its Vulkan. iOS needs no new API: `tela.IOSurface` on the Metal device, and the example's shaders through SPIRV-Cross. Frames of video and of the camera would use the same
- [x] VoiceOver and TalkBack ([ADR-399](adr/399-screen-readers-on-phones.md)): labels, states, actions, scrolling, fields, announcements; by hand on an iPhone 17, where buttons, switches, scrolling, explore by touch and typing work; in the Android emulator, asked as a service does (50 checks)
- [ ] The screen readers: a slider and deleting text with VoiceOver, TalkBack itself (not in the emulator's image), and touches with it on; the hit test before iOS 18; the cost of a long list, whose stops are made again on each update; a `kit.Slider` in a `kit.Field` has no name
- [ ] Selecting text: the magnifier, haptics, dragging the selected text, Back taking the handles away on Android; `examples/dashboard` with large text
- [ ] The decoders: why VideoToolbox loses a picture now and then (2 of 1,266 clips of H.264 while Go freed memory; Go's signals are not shown to be the cause: 0 of 1,082 in the longer try, with them); HE-AAC, the background; the same code on a Mac, with its tests (`system_darwin_test.go`); frames without a copy (`CVMetalTextureCache`, `AImageReader`); a stream whose size changes; a file with nothing but damage in its picture shows nothing and leaves `Player.Err` nil, off Android
- [x] Emoji on an iPhone: CoreText draws them ([ADR-455](adr/455-coretext-draws-the-emoji-of-an-iphone.md)); on an iPhone 17 with iOS 27.2.1 `examples/selftest` has no failure left, and what it drew was looked at
- [ ] Sound: calls and headphones on an iPhone; in the background, and the lock screen's controls; a sound that does not stop other apps' music; the latency on Android (150 ms, the samples come from a goroutine); once in the emulator a stream took no more samples after a pause of 3.5 s, and 180 more pauses did not show it again
- [ ] The audio tests on a Mac (`TELA_LIVE=1`): `system_darwin.go` was split for iOS (`toolbox_darwin.go`) and only compiled
- [x] Opening links and files, sharing, keeping the screen on, the network's state, and on Android names of hosts and certificate roots, for every user of `net/http`; on an iPhone 17 and in the Android emulator
- [ ] Safe area: a `sticky top-0` header, a header in one pane of several and a bar with blur inside a scrolled page do not go on to the edge; a shadow that is not a bar's is cut at the safe area; the board of `examples/whiteboard` ends there (it would need `EdgeToEdge`); each frame of the keyboard lays out the whole tree, unmeasured; a browser's page does not reserve it before the program starts
- [ ] The same behind a VPN, on an Android phone, and an iPad's share sheet
- [x] Files, notifications and secrets ([ADR-390](adr/390-files-notifications-secrets-on-phones.md)): opening and saving documents, notifications with actions, the badge on iOS, the system's keystore; in the Android emulator (23 checks, and the dialogs and notifications by hand); on iOS only compiled
- [ ] The same on an iPhone: writing at the path of `SaveFile` long after the dialog and in iCloud Drive, photos that come from iCloud, a notification. The keychain works there with a free profile (22 checks). On Android a phone, documents in a cloud, and replacing one that exists. A failure to copy a saved file to its document on Android is only in the log; notifications there have a generic icon, and nothing notifies while the app is stopped
- [x] The camera and the location ([ADR-391](adr/391-camera-and-location-on-phones.md)): in the Android emulator, with the phone turned, in the background and with each answer to the questions; on iOS only compiled
- [x] On an iPhone 17, upright: the front and the back camera, 30 pictures a second, a photo, and the location, once and followed
- [ ] There: the cameras with the phone on its side, the colors, coming back from the background. On Android a phone, its rate (16 and 11 pictures a second in the emulator, the cause unknown) and a camera that another app takes; the names of the cameras are in English there
- [x] Several fingers ([ADR-392](adr/392-each-finger-clicks.md)): each clicks what it taps, and keeps its moves; in the Android emulator, with four fingers through its touch screen, and on an iPhone 17 with five
- [ ] The code that the Mac shares with the iPhone and moved (`corelocation`, `corevideo`, `notes`), with its tests on a Mac
- [ ] The other services of package `desktop` on both, `ErrUnsupported` today: choosing a folder, printing; images in the clipboard
- [ ] Links that open the app (`desktop.UseLaunch`), haptics, and the system's back gesture on iOS

**Done when:** `examples/hello` and `examples/settings` run on an Android phone and an iPhone with touch, keyboard and a screen reader, and survive pause and resume.

## Known limitations and live checks

In [`LIMITATIONS.md`](LIMITATIONS.md) (ADR-290): small gaps no phase is planned for (ADR-267), and checks that need hardware or a desktop the project lacks (ADR-218). Neither blocks a phase.

## By design or outside Tela

Not planned; the owner can reopen any of them.

- **Layout:** no margin collapsing, floats or tables (ARCHITECTURE §10).
- **Text:** a `Button` starts no text selection, though a selection that crosses it copies its text; `hyphenate-character` and `hyphenate-limit-chars` have no Tailwind utilities; hyphenation is Chromium's on Linux and Windows everywhere; text with no language hyphenates in the default one, as in Blink.
- **Accessibility:** an `aria-label` alone in a live region is not announced, or a toast would end with the name of its Close button (ADR-376); the UI Automation and NSAccessibility bridges never deactivate, because neither system tells when the last client leaves.
- **Shadows under a skew** differ between the backends by up to 15 levels: the GPU blurs in the element's space, as CSS defines; the CPU rasterizer in the device's, as Skia does for a layer that is not composited.
- **macOS** has no text size for the whole system, so the text scale is always 1 there.
- **Gamepads:** no motion sensors, touchpads, lights, wheels or flight sticks (ADR-407).
- **Contrast of `kit`:** the muted text on `muted` (4.34:1: Avatar's fallback, `examples/chat`) and the focused destructive item of a menu in light (3.99:1) stay as shadcn/ui's, by the owner's decision.
- **Looks:** `looks/aqua`'s Default and Link buttons keep macOS's accent at 2.8 to 4.6:1 (ADR-264); a date range under RTL reads start to end from the right, as in Chromium.
- **Files and associations (ADR-262):** associations have no roles on Linux and Windows, and macOS cannot clear a user's default. On Windows, and on file systems without an atomic exchange (NFS, SMB, FAT), a store write between its check and the rename can be lost.
- **Linux:** file dialogs need the XDG Desktop Portal with a backend and have no fallback. Wayland cannot place windows nor keep them on top, and a window shown again gets a new session token (ADR-186). KDE's `org_kde_kwin_blur` is LGPL, so older KWin on Wayland has no blur (ADR-261). GNOME's AppIndicator extension applies a tray menu's changes only when the menu opens. xdg-desktop-portal-hyprland assigns no keys to global shortcuts: the user binds `appID:id`.
- **X11 input methods:** no trigger keys, authentication or string conversion; an `XIM_ERROR` with an empty body during `CREATE_IC` costs the 5 s timeout; CNS 11643 and Big5 in COMPOUND_TEXT decode as U+FFFD (ADR-231).
- **Windows and macOS windows:** a FixedSize transparent window has no thick frame on Windows, and macOS's own resize loop does no edge snapping (ADR-261). Balloon notifications (Windows before 1809, Wine) keep an icon each (ADR-235).
- **The test machines:** Omarchy's window rules on Hyprland do not keep the restored size of `examples/notes`; `wtype` cannot type into Xwayland windows; the Japanese IME of the Windows VM does not compose, so `TestLiveIME` fails there.

## Website (ADR-206, ADR-229)

`https://telaui.dev` shows the docs of the latest release tag. Only tags deploy it: a release tag `v*`, or `site-YYYY-MM-DD` for a change to the site between releases.

- [ ] Before a release: the comparison table (`site/src/data/compare.json`, of 2026-12-24) checked again against `compare-sources.md`. Wails' FluidUI (a UI in Go drawn on the GPU, experimental since v3.2.0) is the one to watch
- [ ] Replace the pages of the GitHub wiki by one that points to `https://telaui.dev/docs/` (ADR-386)

## Road to v1.0

`v1.0.0` is not scheduled; these gate it.

- Until then a breaking change needs an ADR, a minor version (ADR-208) and a `tela lint -fix` rule (ADR-305), and a deprecation cycle once somebody outside uses Tela.
- The API freeze: stable `tela`, `h`, `aria`, `kit` and `telatest`; Linux (Wayland and X11), Windows and macOS supported, macOS once its live-check session passes; accessibility working on all three. The GPU backend does not gate it.
- Godoc and wiki cover every exported symbol with a runnable example; `llms.txt` matches the API.
- At least two non-trivial applications outside the repository build against each release in CI.

## Separate packages

Optional, outside the core module. Until `tela add` exists (see "Deferred") they are plain Go modules that applications import. They are not scheduled; each starts when a real application needs it.

- **Charts:** line, bar, area, pie, scatter, axes, tooltips, built on `h.Canvas`
- **DataGrid / TreeView:** sortable, resizable, editable cells, row selection, grouping, tree expansion, on top of `VirtualList`; the simple `Table` in `kit` stays in core
- **Third-party packages with an implementation per system:** a documented convention (build tags or files per OS, no cgo, a fake for headless tests) so others can publish services like `desktop`'s

## Deferred (not discarded)

Out of scope for now, but kept open: a decision to add the platform items needs an ADR amending the non-goals in ARCHITECTURE §1, and the platform layer must not preclude them.

- **3D** (exploratory, ADR first; transforms stay 2D until then): an application can already show its own 3D rendering through External textures
- **Video decoded on the GPU** (VA-API, Vulkan Video, Media Foundation and VideoToolbox without a copy to memory): the decoders of ADR-415 and ADR-416 give each picture in memory. The frames that one leaves on the GPU would come in through the imports of External textures (dmabuf, Direct3D)
- **Colour and cost of video pictures:** a scaled YUV frame costs 3 to 4 times an RGBA image on an integrated GPU (UHD 630: 4K at half size 14.5 ms against 3.9), and a frame drawn again is converted again (once per submitted frame into an RGBA texture would do). Only centred chroma siting; no transfer function, HDR, alpha plane or YUV dmabufs. VP9 in sRGB and AV1 with the identity matrix report `MatrixUnspecified` (the planes are G, B, R: it needs a value of `media.Matrix`, its own path in `gfx.YUV.ToRGBA` and in the shader, and goldens)
- **More of video and audio:** captions, playback rate (keeping the pitch), picture-in-picture, HLS and DASH; no DRM (ADR-341)
- **Functions of a server with any parameters**: functions marked `//tela:server` and a generator, a prototype on the local branch `proto-server-functions`. Today a call takes `ctx` and one value (ADR-377); the generator adds two files and a second name per function
- **More browser APIs**, when an app needs them: push notifications (a page that is closed; needs a server and the service worker of `-offline`), passkeys (WebAuthn, beside `web.Sessions`), long computations off the page's thread (Go has one there; a Go program per worker starts in about 25 ms, takes 27 MB, needs no headers, and four divide a computation by 3.9 and a CPU frame by 3.1; what Tela could give them by itself is little: with WebGPU the page's thread has no drawing left to divide, on the CPU it is 40 to 70% of a frame; Go's own threads are a prototype, `GOWASM=threads`, golang/go#83098)
- **ALSA without a sound server, and PipeWire's own protocol:** added to `internal/audio/device` when something needs them; PipeWire is reached through its PulseAudio server meanwhile
- **Embedded web content:** a webview or HTML component (contradicts "no webview", ADR-001)
- **Context-click selection in grid, tree and tag collections** (ADR-247): when Tela has such collections with selection, a right or Control click on an unselected item selects it first, as list boxes do.
- **`tela add` and a component registry.** Picked up when `kit` has real users or a third party wants to publish components. `kit` is written as separate files with tokens instead of fixed colors, but ten of them import `internal/core` or `internal/gfm` today (`grep tela/internal kit/*.go`): what they use needs a public form before they can be copied. Design questions for the ADR:
  - **Unit of distribution:** copied source (shadcn style), Go modules, or a hybrid (copied source for UI components, modules for logic-heavy packages)
  - **Registry format:** static JSON index plus files over HTTPS with content hashes, the Go module proxy, or a git repository
  - **Updates:** a lockfile with per-file hashes and a three-way `tela diff` / `tela update`, so local edits survive
  - **Dependencies:** between items, on Go modules (pure Go only) and on theme tokens
  - **Trust:** diff before writing, no install-time code execution, hash pinning, optional signatures, a registry allowlist, a license recorded per item
  - **Third-party registries**, registry authoring tools, and non-interactive / `--json` modes with `tela mcp` tools for agents

## Discarded

Not planned. The owner can reopen them.

- **Visual designer** (Scene Builder / XAML Designer style): `Preview()`, `tela snapshot` and `tela inspect` serve the same loop for code and agents
- **Component gallery** (Storybook style): partly covered by `Preview()` and the `examples/`
