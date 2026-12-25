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

- **Done:** phases 1–35. The latest version prepared is `v0.14.17` (phase 35, Web, and what followed it); the tag does not exist yet. Work after it is in `Unreleased` of the changelog. Versions follow ADR-208.
- **In progress:** on the branch `experimental-mobile`, the groundwork of Mobile (below), whose ADR-382 is proposed.
- **Next step:** what waits for the owner, below; then the next phase, Game input.

### Waits for the owner

- [ ] Create the tag, `git tag -a v0.14.17 -m "Phase 35: Web"`, on the commit that closes that version, or move `Unreleased` into it first
- [ ] Review the ADRs marked "proposed" in the [index](adr/README.md) (342, 345 and most of 351 to 376), and the shape of 341, 344 and 350
- [ ] Decide: whether CI runs the browser tests (no job does), fetches the codecs' test vectors and checks the site on work branches; the tests that are skipped
- [ ] Listen to the three accessibility bridges with Orca, NVDA and VoiceOver: only tests have read them since ADR-376
- [ ] Run the Direct3D textures on the Intel Arc laptop with Windows (Smart App Control blocks some test programs): they have never run. The command is in [Live checks](LIMITATIONS.md#live-checks-not-blocking), with the other checks that need a Mac, Windows on real hardware, a phone or another desktop

### Refactors not started

- [ ] From the complexity review of 2026-10-31: split `resolveMotion` (`internal/core/valueanim.go`) into collecting and building, put the text fields' key bindings in one table per flavor, and give the supervisor of `tela dev` explicit states

### How checks run on the owner's machine

- Live window checks run in a separate headless sway with a virtual pointer, not in the owner's Hyprland session, which changes antialiased edges by one or two levels.
- Wine runs in a Docker container limited to 4 CPUs and 8 GB, never on the host (it froze it once).
- `go test ./...` runs once, at the end of a batch of work.
- Slow in one process, so give them `-timeout` or split them by `-test.run`: the race detector on `internal/core` (over 15 minutes), `internal/gfx/raster` for arm64 under qemu (about 10), `examples/dashboard` (7 to 9 on a 4-vCPU CI runner). The dashboard's damage checks play one scale each; `TELA_CHECK_DAMAGE=1` plays all.

## Phases

In order. Each phase ends with verifiable criteria and is not done unless they pass with `CGO_ENABLED=0`. Before starting a task, read the matching row in ARCHITECTURE §20 (references). What needs hardware or a desktop the project does not have goes to [Live checks](LIMITATIONS.md#live-checks-not-blocking) and does not block the phase.

### Game input

What an application that draws its own frames (External textures) needs from the window and the input devices. A window can go fullscreen; there is no pointer lock, no relative motion and no gamepad.

- [ ] First: an ADR (a platform contract version) on pointer lock, relative motion and gamepads: who asks (an element, as a texture view does), what the OS grants, how the application learns it lost the lock
- [ ] Pointer lock and relative motion for a focused element: the pointer hidden and held in place, unscaled motion deltas; Wayland `zwp_pointer_constraints_v1` and `zwp_relative_pointer_v1`, X11 XInput2 raw motion with a grab, Win32 raw input with `ClipCursor`, Cocoa dissociating the cursor; released when the window loses focus, with a way out that the application cannot disable
- [ ] Gamepads, pure Go: evdev on Linux (and its permissions), Windows' XInput or HID, macOS' GameController through purego; buttons, axes, triggers, hot-plug and rumble, as events, a polling call or both (the ADR picks)
- [ ] Keys for a game view: a focused element that is not a text field gets physical keys, with auto-repeat told apart and no text composition; check what it gets today in each backend
- [ ] `telatest`: fake pointer lock and a fake gamepad, so a game view has headless tests
- [ ] An example: a camera over the External textures scene, moved with the locked mouse and a gamepad

**Done when:** the example turns its camera with the locked mouse and the gamepad on Linux and gives the pointer back when the window loses focus; Windows and macOS go to the live checks.

### Mobile (experimental)

Android, then iOS ([ADR-382](adr/382-android-and-ios-experimental.md), proposed; the owner opens the phase). Needs Go 1.28 with `GOEXPERIMENT=cgobindings`.

- [x] Go on Android's linker and libc, with callbacks and `JNI_OnLoad` in Go; Tela's rasterizer, text and `telatest` there
- [x] Desktop backends out of android and ios builds
- [x] An app in the emulator (Android 16), with touch, the on-screen keyboard, dark mode, rotation, pause and resume, on the CPU rasterizer
- [ ] Decide: "no C" for mobile, the Java shim, purego upstream or vendored, the oldest systems (now API 31)
- [ ] Go or no-go: the same on an arm64 phone, with frame times and DNS; an Android phone is still missing
- [x] An app on the owner's iPhone (iOS 27.2), built on Linux: touch, scrolling at about 100 frames a second, the keyboard
- [x] Contract: insets ([ADR-385](adr/385-safe-area.md)): the window is the whole screen, backgrounds go under the system's bars, `App.EdgeToEdge` and the `safe` classes
- [ ] Contract: lifecycle with the surface lost, orientation, memory pressure; fakes in `telatest`
- [ ] Touch text selection: long press, handles, edit menu (`selPress` in `internal/core/textsel.go` ignores touch). Browsers on phones gain it
- [x] Android: the GPU (Vulkan, ADR-383), a keyboard that corrects and composes, the system's clipboard for text, Back; in the emulator
- [x] iOS: the GPU (Metal, ADR-384); its comparison tests pass on the iPhone (A19)
- [x] Eleven examples on the iPhone, driven by a test program outside the repository: pictures, typing through `UITextInput`, the keyboard, rotation, scrolling at 106 to 120 frames a second
- [x] `examples/chat`, `settings` and `dashboard` on a narrow window
- [ ] The rest of `internal/platform/android`: the keyboard for a field focused at start, a pipeline cache (the screen is black until the first frame); `examples/notes` ends at its start in the x86_64 emulator, whose sandbox forbids a system call of modernc.org/libc (arm64 has no such call; untried)
- [x] `tela build` and `run -android` ([ADR-420](adr/420-tela-build-for-phones.md)) instead of `build.sh`; in the Android emulator: opening, the log, quitting, a crash and its exit status, the icon, another key
- [ ] The same on an Android phone, from Windows and macOS, and with an NDK's `ld.lld`. An icon drawn to the edges (an adaptive icon: launchers put today's on a white square). `versionCode` is always 1
- [x] `tela build` and `run -ios`: the `.ipa`, signed with a key and a profile of the user or by their command, installed by cable, and its log
- [ ] The same from Windows and macOS, on an iPad, with a profile of a paid team, and an icon drawn to the edges (it is put on white today)
- [x] `tela dev` on both, which reinstalls and gives back the state; in the Android emulator, 2.0 to 2.4 s from the save to the app with its state, also when it was off the screen or closed
- [ ] `tela dev` on phones: a build error and a crash shown on the phone, `Preview` and `Previews`, DevTools, a locked iPhone
- [ ] `tela run -ios` opens the app itself. Two other projects do it on iOS 17.4 and later without Xcode's disk image, by what they document: a tunnel over the cable (`CoreDeviceProxy`), which needs IPv6 and TCP in the program, and Apple's DTX messages. A project of its own
- [ ] Packages for the stores: AAB, with a `versionCode` that grows, App Store
- [ ] The rest of `internal/platform/uikit`: hardware keys tried on the phone (written, never run), autocorrection, dictation and the space bar's cursor tried by hand, VoiceOver, `UIScene`; the family name of iOS's interface font (`.SF UI`, from memory) checked on a device
- [x] Sound on both, playing and capturing ([ADR-386](adr/386-audio-on-phones.md)); heard on an iPhone 17 (39 checks, no underrun); in the Android emulator, without anybody hearing it
- [x] The system's decoders on both, H.264, HEVC and AAC, and VP9 and AV1 where the chip has them ([ADR-387](adr/387-system-codecs-on-phones.md)); in the Android emulator
- [x] The decoders on an iPhone 17: H.264, HEVC of 8 and 10 bits, VP9, AV1 and AAC, to the last bit; 1.5 ms for a frame of 1080p
- [x] A decoder of the iPhone stopped now and then: iOS calls out for every packet but one, and Tela waited for it; that frame is skipped now, after six later ones or 100 ms. Whether iOS or the callback of purego loses it is not known
- [x] Selecting text with a finger, the system's edit menu and its text size ([ADR-388](adr/388-touch-text-selection.md)); on an iPhone 17 and in the Android emulator
- [ ] Proposed, not approved: showing what an app draws with the phone's GPU without a copy; `examples/texture` draws its scenes with the CPU on both. Android needs a public type for `Texture.Import`, such as `tela.HardwareBuffer` (an `AHardwareBuffer`, `VK_ANDROID_external_memory_android_hardware_buffer`, which the emulator has; it has no dmabufs), and the example keeps its Vulkan. iOS needs no new API: `tela.IOSurface` on the Metal device, and the example's shaders through SPIRV-Cross. Frames of video and of the camera would use the same
- [x] VoiceOver and TalkBack ([ADR-389](adr/389-screen-readers-on-phones.md)): labels, states, actions, scrolling, fields, announcements; by hand on an iPhone 17, where buttons, switches, scrolling, explore by touch and typing work; in the Android emulator, asked as a service does (50 checks)
- [ ] The screen readers: a slider and deleting text with VoiceOver, TalkBack itself (not in the emulator's image), and touches with it on; the hit test before iOS 18; the cost of a long list, whose stops are made again on each update; a `kit.Slider` in a `kit.Field` has no name
- [ ] Selecting text: the magnifier, haptics, dragging the selected text, Back taking the handles away on Android; `examples/dashboard` with large text
- [ ] The decoders: HE-AAC, the background; the same code on a Mac, with its tests (`system_darwin_test.go`); frames without a copy (`CVMetalTextureCache`, `AImageReader`); a stream whose size changes; an Android file whose profile no decoder has plays without a picture or an error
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

### Accessibility gaps

What the bridges of ADR-246 and ADR-376 leave out.

- [ ] AT-SPI:
  - No Hypertext: a paragraph with a link exposes label objects. GTK keeps the link's text in the paragraph and Chromium puts U+FFFC there; either changes what Orca reads, so it needs Orca to check
  - No `SelectAll`; `SelectChild` clicks the item, which opens it in a list with `OnAction` and nothing selected
  - No cut and paste in EditableText (the contract has no action for the clipboard)
  - A change of `valuetext`, `posinset` and the like sends no attributes-changed, and libatspi caches them
  - Wayland's screen extents are window coordinates; announcements need Orca 45
- [ ] UI Automation:
  - Scroll percents are placeholders (the contract has no offset nor content size), and there is no AutomationId (no ID of the tree lasts from one run to the next)
  - A cell's column is its place in its row and spans are 1 (the contract has no `aria-colindex` nor spans), wrong in a table with merged or virtual columns
  - Only `Role("document")` has the Text pattern, not the window, so a selection over several texts is seen text by text
  - No MSAA answer for `OBJID_CLIENT`; objects of dead nodes stay while UIA holds them (no `UiaDisconnectProvider` per node)
- [ ] NSAccessibility:
  - The client test of CI runs in the app's process, which is answered off the main thread; a client out of the process should check the main thread, the way VoiceOver comes
  - `TelaAccessElement` answers the old attribute API itself, because AppKit ignored the protocol methods on macOS 26 (declaring the protocol was not tried)
  - Role descriptions are in English where AppKit has none; `AXFontName` holds the family; no `AXServesAsTitleForUIElements`, scroll by an amount or notification of the sort direction
- [ ] Browsers: the ARIA tree sets a slider, but not the text of a field; it does not scroll, nor give the text selected in the page
- [ ] Updates: a busy region that appears after the activation announces its old content when it stops being busy; a window's tree is sent only after its first frame; Orca speaks twice an error that is both a field's description and an alert, while the field has the focus
- [ ] `tela dev`: an action of a screen reader that arrives while input is frozen for a swap is dropped, and every reload replaces the bridge's tree, so the reader loses its place
- [ ] Contrast and focus that `tela verify` finds:
  - Muted text on `muted` (kit's Avatar fallback, `examples/chat`; 4.34:1): the light `muted-foreground` at oklch(0.545) gives 4.55:1, but changes some 300 images, so it goes with the next visual change that regenerates them
  - kit's focused destructive menu item in light, 3.99:1 on its own tint, as shadcn/ui: needs a token or another highlight
  - `examples/hello`: `text-stone-500` on `bg-stone-200` (3.83:1); `examples/settings`: section titles in dark (`text-primary`, 3.19:1); `examples/notes`: stone and amber text (3.2 to 4.4:1), and no focus ring on the note rows and on the choices of Preferences
- [ ] Cost of the semantics tree (ADR-277): a component built again gives new nodes to everything below it; a parent copies its list of children at every change below it (a flat list of 10,000); a scroll builds the whole moved subtree again, names included; a change of an ID or a `For` builds every field and button with an ID or in a Label
- [ ] Semantics: an element named by one that was never built (unstyled, or in a subtree that is leaving) has no name; a `Presence` child that is leaving can still be acted on by ID; `IncrementNode` and `DecrementNode` need a focusable widget (Chromium sends the key without focusing)

## Known limitations and live checks

In [`LIMITATIONS.md`](LIMITATIONS.md) (ADR-290): small gaps no phase is planned for (ADR-267), and checks that need hardware or a desktop the project lacks (ADR-218). Neither blocks a phase.

## By design or outside Tela

Not planned; the owner can reopen any of them.

- **Layout:** no margin collapsing, floats or tables (ARCHITECTURE §10).
- **Text:** a `Button` starts no text selection, though a selection that crosses it copies its text; `hyphenate-character` and `hyphenate-limit-chars` have no Tailwind utilities; hyphenation is Chromium's on Linux and Windows everywhere; text with no language hyphenates in the default one, as in Blink.
- **Accessibility:** an `aria-label` alone in a live region is not announced, or a toast would end with the name of its Close button (ADR-376); the UI Automation and NSAccessibility bridges never deactivate, because neither system tells when the last client leaves.
- **Shadows under a skew** differ between the backends by up to 15 levels: the GPU blurs in the element's space, as CSS defines; the CPU rasterizer in the device's, as Skia does for a layer that is not composited.
- **Looks:** `looks/aqua`'s Default and Link buttons keep macOS's accent at 2.8 to 4.6:1 (ADR-264); a date range under RTL reads start to end from the right, as in Chromium.
- **Files and associations (ADR-262):** associations have no roles on Linux and Windows, and macOS cannot clear a user's default. On Windows, and on file systems without an atomic exchange (NFS, SMB, FAT), a store write between its check and the rename can be lost.
- **Linux:** file dialogs need the XDG Desktop Portal with a backend and have no fallback. Wayland cannot place windows nor keep them on top, and a window shown again gets a new session token (ADR-186). KDE's `org_kde_kwin_blur` is LGPL, so older KWin on Wayland has no blur (ADR-261). GNOME's AppIndicator extension applies a tray menu's changes only when the menu opens. xdg-desktop-portal-hyprland assigns no keys to global shortcuts: the user binds `appID:id`.
- **X11 input methods:** no trigger keys, authentication or string conversion; an `XIM_ERROR` with an empty body during `CREATE_IC` costs the 5 s timeout; CNS 11643 and Big5 in COMPOUND_TEXT decode as U+FFFD (ADR-231).
- **Windows and macOS windows:** a FixedSize transparent window has no thick frame on Windows, and macOS's own resize loop does no edge snapping (ADR-261). Balloon notifications (Windows before 1809, Wine) keep an icon each (ADR-235).
- **The test machines:** Omarchy's window rules on Hyprland do not keep the restored size of `examples/notes`; `wtype` cannot type into Xwayland windows; the Japanese IME of the Windows VM does not compose, so `TestLiveIME` fails there.

## Website (ADR-206, ADR-229)

`https://telaui.dev` shows the docs of the latest release tag. Only tags deploy it: a release tag `v*`, or `site-YYYY-MM-DD` for a change to the site between releases.

- [ ] Before a release: the comparison table (`site/src/data/compare.json`, of 2026-12-24) checked again against `compare-sources.md`. Wails' FluidUI (a UI in Go drawn on the GPU, experimental since v3.2.0) is the one to watch
- [ ] Decide when the GitHub wiki retires (until then both are published from `docs/wiki`). The reference pages still say "start at the wiki home", and on the site their contents list "Overview" twice (Starlight's page top and the package overview)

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
- **Hardware video decoders** (VA-API, Vulkan Video, Media Foundation, VideoToolbox): a hardware decoder would plug in behind `internal/video/media`'s `Decoder` interface (the pure-Go VP8, VP9 and AV1 decoders are the fallback); the frames it leaves on the GPU come in through the GPU imports of External textures (dmabuf, Direct3D)
- **Colour and cost of video pictures:** a scaled YUV frame costs 3 to 4 times an RGBA image on an integrated GPU (UHD 630: 4K at half size 14.5 ms against 3.9), and a frame drawn again is converted again (once per submitted frame into an RGBA texture would do). Only centred chroma siting; no transfer function, HDR, alpha plane or YUV dmabufs. VP9 in sRGB and AV1 with the identity matrix report `MatrixUnspecified` (the planes are G, B, R: it needs a value of `media.Matrix`, its own path in `gfx.YUV.ToRGBA` and in the shader, and goldens)
- **A camera on desktops, and files in Windows' share sheet** (ADR-372, ADR-375): `camera` on Linux (the portal and PipeWire), Windows (Media Foundation) and macOS (AVFoundation), each its own project; the share sheet needs `StorageFile` and a collection made in Go, about 200 lines
- **Functions of a server with any parameters**: functions marked `//tela:server` and a generator, a prototype on the local branch `proto-server-functions`. Today a call takes `ctx` and one value (ADR-377); the generator adds two files and a second name per function
- **More browser APIs**, when an app needs them: push notifications (a page that is closed; needs a server and the service worker of `-offline`), passkeys (WebAuthn, beside `web.Sessions`), long computations off the page's thread (Go has one there; a Go program per worker starts in about 25 ms, takes 27 MB, needs no headers, and four divide a computation by 3.9 and a CPU frame by 3.1; what Tela could give them by itself is little: with WebGPU the page's thread has no drawing left to divide, on the CPU it is 40 to 70% of a frame; Go's own threads are a prototype, `GOWASM=threads`, golang/go#83098)
- **ALSA without a sound server, and PipeWire's own protocol:** added to `internal/audio/device` when something needs them; PipeWire is reached through its PulseAudio server meanwhile
- **Touch input on the desktop** (ADR-265, ADR-267): no desktop backend reports `PointerTouch` (Wayland's `wl_touch` is not bound, Win32 and X11 deliver touches as emulated mouse input), so there is no touch text selection (long press, handles) and no long-press drag of a selection with a touch `StartDrag` (Wayland `start_drag` with the touch-down serial)
- **Embedded web content:** a webview or HTML component (contradicts "no webview", ADR-001)
- **A smaller binary** (sizes stripped; an app with `kit` is 16.5 MB on Linux). `examples/kit/link_linux_test.go` checks that nothing makes the linker keep every method. What is left, by size:
  - **SVG as an option**: 0.66 MB of the 15.6 of a hello on Linux, 0.71 on Windows, 1.3 of 22.5 in a browser. `tela.Icon` (so all of `kit`), SVG images and backgrounds, a canvas's `Icon` and the glyphs of OpenType SVG fonts need it, and all reach it through `internal/core` or an `init`. It can become optional as image formats are in Go, with a registration made by `tela.Icon` and an import for SVG files; an app that shows a file without the import would see nothing, so it needs an ADR.
  - **`kit.Markdown` in a package of its own** (breaks the API): goldmark's package-level regular expressions keep `regexp` in every `kit` app, some 0.15 MB (an estimate).
  - **`encoding/json` and `log/slog` in `internal/core`**, for the inspector's JSON: importing them is enough to link some 0.1 MB in every app (an estimate).
  - Not worth it or not Tela's: the resolver of `net.Dial` (D-Bus and X11 over TCP), the font tables of go-text, the image decoders, `x/text`'s plural rules, repeated generic code.
- **Context-click selection in grid, tree and tag collections** (ADR-247): when Tela has such collections with selection, a right or Control click on an unselected item selects it first, as list boxes do.
- **`tela add` and a component registry.** Picked up when `kit` has real users or a third party wants to publish components. `kit` is written meanwhile as self-contained files (no `internal/` imports, tokens instead of fixed colors), so a move to copied-source distribution stays cheap. Design questions for the ADR:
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
