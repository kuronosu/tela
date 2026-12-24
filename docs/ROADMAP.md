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

- **Done:** phases 1–35. Latest version `v0.14.17` (2026-12-24, phase 35, Web, ADR-350 to ADR-374), which has what followed the phase too: the whiteboard, WebSocket, forms without the program, offline use, sound, the browser's codecs, camera, location and two code reviews. It is merged into the local `main`; the owner pushes it and creates the tag, `git tag -a v0.14.17 -m "Phase 35: Web"`, on the last commit when CI has passed. Versions follow ADR-208: a release that breaks the public API raises the minor version, any other the patch; the owner may release a small break, such as a rename, as a patch.
- **Phase in progress:** none. Next: Game input.
- **Website:** `https://telaui.dev` is live with the landing page and the punched-card logo (ADR-206, ADR-207), and serves the docs of the latest release tag. Only tags deploy it: a release tag `v*`, or a site tag `site-YYYY-MM-DD` for a change to the site between releases, which the owner pushes (ADR-229).
- **Next step:** the owner pushes `main`, whose work since `v0.14.16` CI has not run (Wine, macOS, arm64), then tags; and reviews ADR-350 to ADR-374, the test skips and whether CI runs the browser tests (no job does). Its live checks (Firefox, Safari, a phone, a screen reader) are in `docs/LIMITATIONS.md`. Phase 34's Direct3D import has never run on Windows (the Intel Arc laptop: its command is in `docs/LIMITATIONS.md`), nor X11's pacing or the player on a real Windows, macOS and Wayland window (`docs/LIMITATIONS.md`). Phase 33's Windows and macOS drivers and the first macOS CI run of `internal/audio/device/coreaudio` wait for their live checks (`docs/LIMITATIONS.md`). Phase 32's print dialogs wait for a Linux portal with a print backend, a Mac and a Windows printer (`docs/LIMITATIONS.md`). Phase 28's DevTools window and `tela mcp --attach` wait for a live check on a real desktop (`docs/LIMITATIONS.md`). Phase 27's Windows and macOS surfaces wait for their live checks (`docs/LIMITATIONS.md`). Phase 26's Mac checks wait for a macOS CI run or a Mac (`docs/LIMITATIONS.md`). The GPU backend's Windows code ran without windows on an Intel Arc laptop (2026-11-23); its windowed live check waits. Phase 30's Windows windowed tests run on the owner's Intel Arc laptop next (Smart App Control blocks some test programs). R11–R13 of the 2026-10-31 complexity review are still not started.
- **Machine and process notes:** live window checks run in a separate headless sway with a virtual pointer, not in the owner's Hyprland session (Hyprland 0.56 changes antialiased edges by ±1–2 levels when compositing; method in the session memory); no Wine on the host (it froze it once): Wine runs in a Docker container limited to 4 CPUs and 8 GB (Ubuntu 24.04 with `wine` and `wine64`, `LANG=C.UTF-8`, the host's Go mounted read-only), as CI's job runs it; the owner runs `go test` once at the end of a batch of agent work, not during it; the race detector on `internal/core` takes about 15 minutes in one process (2026-11-09; run it with `-timeout 30m`, or shard it; longer since phase 24's `TELA_CHECK_SEMANTICS` and `TELA_CHECK_LAYOUT` are on in core's tests), the arm64 run of `internal/gfx/raster` passes the 10-minute default timeout in one process, so it runs sharded; CI runs the full `go test ./...` with `-timeout 20m` because `examples/dashboard` alone takes 7–9 minutes on a 4-vCPU runner (its damage checks play one scale each by default, `TELA_CHECK_DAMAGE=1` plays all, `TELA_PERF=1` adds the x2 sessions) (build the test binary once, split `-test.run` across processes, one per `TestDamageMatchesFullRender` scene). Under qemu, `internal/gfx/raster` takes about 9.5 minutes on a loaded machine: run the arm64 check with `-timeout 40m`. Subagents never push; the main session pushes the work branch when the owner allows it (ADR-220).

## Phases

In order. Each phase ends with verifiable criteria and is not done unless they pass with `CGO_ENABLED=0`. Before starting a task, read the matching row in ARCHITECTURE §20 (references). What needs hardware or a desktop the project does not have goes to [Live checks](#live-checks-not-blocking) and does not block the phase. Phases 1–35 are done (HISTORY.md).

### Game input

What an application that draws its own frames (External textures) needs from the window and the input devices, found on 2026-11-23 when asking whether an application could build a game engine on Tela. Today a window can go fullscreen; there is no pointer lock or relative motion and no gamepad. Opened at the owner's request (ADR-267).

- [ ] First: an ADR (a platform contract version) on pointer lock, relative motion and gamepads: who asks (an element, as a texture view does), what the OS grants, how the application learns it lost the lock
- [ ] Pointer lock and relative motion for a focused element: the pointer hidden and held in place, unscaled motion deltas; Wayland `zwp_pointer_constraints_v1` and `zwp_relative_pointer_v1`, X11 XInput2 raw motion with a grab, Win32 raw input with `ClipCursor`, Cocoa dissociating the cursor; released when the window loses focus, with a way out that the application cannot disable
- [ ] Gamepads, pure Go: evdev on Linux (and its permissions), Windows' XInput or HID, macOS' GameController through purego; buttons, axes, triggers, hot-plug and rumble, as events, a polling call or both (the ADR picks)
- [ ] Keys for a game view: a focused element that is not a text field gets physical keys, with auto-repeat told apart and no text composition; check what it gets today in each backend
- [ ] `telatest`: fake pointer lock and a fake gamepad, so a game view has headless tests
- [ ] An example: a camera over the External textures scene, moved with the locked mouse and a gamepad

**Done when:** the example turns its camera with the locked mouse and the gamepad on Linux and gives the pointer back when the window loses focus; Windows and macOS go to the live checks.

### Accessibility gaps

What phase 19's bridges (ADR-246) leave out, found while building and checking them.

- [ ] AT-SPI gaps: lines split only at hard newlines (no layout in the tree), character extents estimated, no text attributes; word segmentation is a simple rule, not UAX #29; no hypertext (a paragraph with a link exposes label objects); Selection over direct children only, no SelectAll/ClearSelection; no EditableText cut and paste; relations only controller-for/controlled-by (no labelled-by, described-by); announcements only through the Announcement signal (Orca 45+); Wayland screen extents are window coordinates; `Cache.GetItems` empty; not checked at HiDPI
- [ ] UIA gaps: never deactivates once a client asks; no MSAA answer for `OBJID_CLIENT`; approximate text units and range rectangles, `RangeFromPoint` returns the start, `FindAttribute` finds nothing; Scroll pattern percents are placeholders; no AutomationId, ClassName, Window pattern on dialogs, Grid or Table patterns, LabeledBy, DescribedBy or document TextPattern; dead node objects stay while UIA holds them (no per-node `UiaDisconnectProvider`); not checked above 100% DPI
- [ ] NSAccessibility: an AX client in the app's own process is answered off the main thread, so the bridge then sends AppKit read-only messages there (`firstResponder`, the superclass's answers, element creation) and uses the view rectangle recorded at the last sync; the CI client test runs in-process, so a test with an out-of-process client should check the main-thread path VoiceOver uses; TelaAccessElement answers the old attribute API itself because AppKit's bridge to the protocol methods ignored them on macOS 26 (declaring protocol conformance was not tried)
- [ ] NSAccessibility gaps: never deactivates once an AX client asks; hard lines only, `accessibilityFrameForRange:` is the element's frame; English role descriptions for web subroles; no Confirm/Cancel or scroll-by, no `accessibilityRangeForPosition:` or attributed strings; KeyShortcuts, Controls, ActiveDescendant, Sort and Current not exposed; `option` is AXStaticText, no AXOutlineRow in treegrids
- [ ] Both bridges and AT-SPI: setting a range value steps one increment or decrement toward it (the tree has no settable number)
- [ ] Accessibility updates: set value works only on text fields (sliders and spinbuttons step with increment and decrement); live-region announcements count texts and image names only, not an `aria-label` alone; a busy region that appears after activation announces its old content when it stops being busy; a window's tree is sent only after its first frame; an error that is both a field's description and an alert is spoken twice by Orca while the field has focus (the description change and the announcement)
- [ ] `tela dev` and accessibility: an assistive technology's action that arrives while input is frozen for a swap is dropped; every reload replaces the bridge's tree (node IDs change with the child's serial), so the reader loses its position
- [ ] Phase 23: the content language (`h.Lang`) is not exposed (AT-SPI `Locale`, UIA's culture, `AXLanguage`; a field through the platform contract and the remote protocol), and a static text selection is not either (semantics carries a selection only for fields)
- [ ] Contrast that `tela verify` finds and no class fixes well: muted text on muted (kit's Avatar fallback, 4.34:1: the light `muted-foreground` at oklch(0.545) gives 4.55:1 and changes some 300 images, so it goes with the next visual change that regenerates them); kit's destructive menu item with the focus is 3.99:1 in light on its own tint (`text-destructive` on `bg-destructive/10`, as shadcn/ui; needs a token or another highlight); `examples/hello`'s `text-stone-500` on `bg-stone-200` (3.83:1); the section titles of `examples/settings` in dark (`text-primary`, 3.19:1); `examples/notes`: stone-500 text (3.21 to 4.39:1), amber text (3.99:1), and no focus ring at `list.go:172` and `prefs.go:595`
- [ ] Semantics (ADR-277): rebuilt component gives every primitive below it a new node, so that subtree is built again (equal nodes are still shared downstream); parent copies its children slice on every change below it (a flat 10k list); geometry mark rebuilds the whole moved subtree, names included (no bounds-only refresh: scroll rebuilds container's subtree); any ID or `For` change rebuilds every field and button with ID or inside Label; element named from never-built target (unstyled, inside exiting subtree) escapes second pass; AT-SPI events of separate changed regions follow depth, not tree order; with `TELA_CHECK_SEMANTICS` tests pay a full build per `Semantics()` call; exiting Presence child can be acted on by ID until it unmounts
- [ ] Web (phase 35): the ARIA tree has no set value, scroll or selection
- [ ] Semantics gaps: radios outside a radiogroup are not grouped by name and tree items without groups are not split by `aria-level` for set positions (Chromium does both); `IncrementNode`/`DecrementNode` need a focusable widget (Chromium sends the key without focusing); a dev warning for a focusable element with no role or name (a focusable `kit.ContextMenu` area has neither unless the app gives them)

## Known limitations and live checks

In [`LIMITATIONS.md`](LIMITATIONS.md) (ADR-290): small gaps no phase is planned for (ADR-267), and checks that need hardware or a desktop the project lacks (ADR-218). Neither blocks a phase.

## By design or outside Tela

Not planned; the owner can reopen any of them.

- No margin collapsing, floats or tables (ARCHITECTURE §10); 3D transforms are out of scope (see Deferred).
- Linux file dialogs need the XDG Desktop Portal (`xdg-desktop-portal` with a backend) and have no fallback dialog (the owner's choice, 2026-10-27).
- Phase 22 decisions: Linux and Windows associations have no Editor/Viewer/Shell roles and macOS cannot clear a user's default (ADR-262); on Windows, and on file systems without an atomic exchange (NFS, SMB, FAT), a store write in the instant between its check and the rename can still be lost (ADR-262); KDE's `org_kde_kwin_blur` is LGPL, so older KWin Wayland versions get no blur (ADR-261); a FixedSize Win32 transparent window has no thick frame, and macOS's own resize loop does no edge snapping (ADR-261); `looks/aqua`'s Default and Link buttons keep macOS's accent at 2.8–4.6:1 (ADR-264); a date range under RTL reads start-to-end from the right, as in Chromium (ADR-264).
- Phase 25 decision (the owner, 2026-11-16): shadows under a skew stay different between the backends. The GPU evaluates them in the element's local space, as CSS defines (blur, then transform); the CPU rasterizer blurs the transformed shape in device space with the two marginal sigmas, as Skia does for a non-composited layer, and differs by up to 15 levels over the whole shadow. Skews with shadows are rare in a UI; the comparison test has overrides with this cause.
- Phase 23 decisions: a `Button` starts no text selection (Chromium starts one from its text; the owner's rule for controls), though its text is copied when a selection crosses it; `hyphenate-character` and `hyphenate-limit-chars` have no Tailwind utilities; Tela hyphenates as Chromium on Linux and Windows everywhere (Chromium on macOS uses CoreFoundation's points); text with no declared language hyphenates in the default language, as Blink's `LocaleOrDefault`.
- Wayland cannot place windows or keep them on top; a Wayland window shown again gets a new session restore token (ADR-186).
- GNOME's AppIndicator extension applies a tray menu's changes only when the menu opens, so the old label shows for a moment (its design; GTK apps behave the same).
- xdg-desktop-portal-hyprland assigns no keys to global shortcuts: the user binds `appID:id` in the compositor's config.
- X11 XIM: no trigger-key (dynamic) event flow, authentication or string conversion; an `XIM_ERROR` with an empty body (xcb-imdkit, IMdkit) during `CREATE_IC` costs the 5 s handshake timeout; CNS 11643 and Big5 in COMPOUND_TEXT decode as U+FFFD; balloon notifications (Windows before 1809, Wine) keep one notification-area icon each (ADR-231, ADR-235).
- Environment: Omarchy's window rules on Hyprland 0.56 did not keep the restored size of `examples/notes`; `wtype` cannot type into Xwayland windows (Hyprland); the Windows VM's Japanese IME does not compose, so `TestLiveIME` fails there.

## Website (ADR-206)

- [x] `site/`: Astro + Starlight built from `docs/wiki` by `site/scripts/sync-wiki.mjs`, links and anchors checked at build; `.github/workflows/site.yml` checks pull requests and deploys `main`'s site with the latest tag's docs; live at `https://telaui.dev` since 2026-10-31 (DNS on Cloudflare, DNS only; Pages with HTTPS)
- [x] Landing page and logo (ADR-207, 2026-10-31): the owner chose prototype D and the Jacquard punched-card mark after rendered rounds; `site/snippets` re-rendered by CI (`render-snippets.sh --check`); `telaui.dev/llms.txt` served; the design history (prototypes, the 42-site survey, logo rounds) is in the owner's `~/Documents/tela-website/`, outside the repo
- [ ] Before the next release: the comparison table (`site/src/data/compare.json`) is dated 2026-10-31; re-check its cells against `compare-sources.md` when a compared project ships a major version (Wails v3.0.0 added an MCP server five days before)
- [ ] Decide whether `site.yml`'s check also runs on work branches: it runs on `main`, pull requests and tags only, so the broken anchor of phase 28 showed after the merge and the tag (needs the owner's approval, ADR-290)
- [ ] Decide when the GitHub wiki retires (until then both are published from `docs/wiki`); wikidoc's reference pages still say "start at the wiki home", and on the site the reference pages' contents list "Overview" twice (Starlight's page top and the package overview)

## Road to v1.0

`v1.0.0` is not scheduled; these gate it.

- Phase 7's breaking changes are done and their deprecations removed. From phase 10 (`kit` on the final API) on, **breaking changes need an ADR and a deprecation cycle**.
- The API freezes when the phases up to Accessibility are done: stable `tela`, `h`, `aria`, `kit` and `telatest`; Linux (Wayland and X11), Windows and macOS supported, macOS once its live-check session passes; accessibility working on all three. The GPU backend changes no public API and does not gate it.
- Godoc and wiki cover every exported symbol with a runnable example; `llms.txt` matches the API.
- At least two non-trivial applications outside the repository build against each release in CI.

## Separate packages

Optional, outside the core module. Until `tela add` exists (see "Deferred") they are plain Go modules that applications import. They are not scheduled; each starts when a real application needs it.

- **Charts:** line, bar, area, pie, scatter, axes, tooltips, built on `Canvas` (phase 31) or plain `Div`/SVG until then
- **DataGrid / TreeView:** sortable, resizable, editable cells, row selection, grouping, tree expansion, on top of `VirtualList`; the simple `Table` in `kit` stays in core
- **Third-party packages with an implementation per system:** a documented convention (build tags or files per OS, no cgo, a fake for headless tests) so others can publish services like `desktop`'s
- **Looks (`looks/`, ADR-197, ADR-223):** done for Windows 11, GNOME, KDE and macOS (`win11`, `adwaita`, `breeze`, `aqua` in two designs, `detect`, and a gallery)

## Deferred (not discarded)

Out of scope for now, but kept open: a decision to add the platform items needs an ADR amending the non-goals in ARCHITECTURE §1, and the platform layer must not preclude them.

- **3D** (exploratory, ADR first; transforms stay 2D until then): an application can already show its own 3D rendering through External textures
- **Hardware video decoders** (VA-API, Vulkan Video, Media Foundation, VideoToolbox; found 2026-12-19): a hardware decoder would plug in behind `internal/video/media`'s `Decoder` interface (the pure-Go VP8, VP9 and AV1 decoders of phase 34 are the fallback); the frames it leaves on the GPU come in through the GPU imports of External textures (dmabuf, Direct3D)

- **Colour and cost of video pictures** (found in phase 34): a scaled YUV frame costs 3 to 4 times an RGBA image on integrated GPU (UHD 630: 4K at half size 14.5 ms against 3.9), and redrawn frame converts again (convert once per submitted frame into an RGBA texture, or share chroma fetches, about two fifths less); only centred chroma siting; no transfer function, HDR, alpha plane or YUV dmabuf; VP9 in sRGB and AV1 with identity matrix report `MatrixUnspecified` (planes are G, B, R: needs a `media.Matrix` identity value, separate path in `gfx.YUV.ToRGBA` and GPU shader, goldens, and ADR-342 addition)
- **The browser's services on desktops** (ADR-370 to ADR-375): `camera` on Linux (the portal and PipeWire), Windows (Media Foundation) and macOS (AVFoundation), each its own project; files in Windows' share sheet (`StorageFile` and a collection made in Go, about 200 lines)
- **Functions of a server that are called as functions** (the owner, 2026-12-24: an alternative, not decided): `web.Query` and `web.Mutation` return a func type, so that `FindBoard(ctx, id)` is the call (today `FindBoard.Call(ctx, id)`) and `web.UseQuery` stays for what is kept, or is in the page that a server makes. A small program shows that it works. It breaks `web`'s API, so it is cheaper before apps use it. The other way, functions marked `//tela:server` and a generator, is a prototype on the local branch `proto-server-functions`: any parameters, but two generated files and two names per function
- **More browser APIs** (the owner, 2026-12-23), when an app needs them: push notifications (a page that is closed; needs a server and the service worker of `-offline`), passkeys (WebAuthn, beside `web.Sessions`), long computations off the page's thread (Go has one there; measured 2026-12-24: a Go program per worker starts in about 25 ms, takes 27 MB, needs no headers, and four divide a computation by 3.9 and a CPU frame by 3.1; what Tela could give them by itself is little: with WebGPU the page's thread has no drawing left to divide, on the CPU it is 40 to 70% of a frame; Go's own threads are a prototype, `GOWASM=threads`, golang/go#83098)
- **ALSA without a sound server, and PipeWire's own protocol** (the owner, 2026-12-16): added to `internal/audio/device` when something needs them; PipeWire is reached through its PulseAudio server meanwhile
- **Android / iOS:** touch, virtual keyboard, app lifecycle, safe areas
- **Touch input on the desktop** (ADR-265, ADR-267): no backend reports `PointerTouch` (Wayland's `wl_touch` is not bound, Win32 and X11 deliver touches as emulated mouse input), so there is no touch text selection (long press, handles) and no long-press drag of a selection with a touch `StartDrag` (Wayland `start_drag` with the touch-down serial)
- **Embedded web content:** a webview or HTML component (contradicts "no webview", ADR-001)
- **A smaller binary** (owner, 2026-12-15; the linking studied on 2026-12-24, sizes stripped): on Linux an app with a tray icon went from 21.0 to 16.0 MB and one with `kit` from 22.1 to 16.5, now that no `conn.Export` makes the linker keep every method (`examples/kit/link_linux_test.go` checks it). What is left, by size:
  - **SVG as an option**: 0.66 MB of the 15.6 of a hello on Linux, 0.71 on Windows, 1.3 of 22.5 in a browser. `tela.Icon` (so all of `kit`), SVG images and backgrounds, a canvas's `Icon` and the glyphs of OpenType SVG fonts need it, and all reach it through `internal/core` or an `init`. It can become optional as image formats are in Go, with a registration made by `tela.Icon` and an import for SVG files; an app that shows a file without the import would see nothing, so it needs an ADR.
  - **`kit.Markdown` in a package of its own** (breaks the API): goldmark's package-level regular expressions keep `regexp` in every `kit` app, some 0.15 MB (an estimate).
  - **`encoding/json` and `log/slog` in `internal/core`**, for the inspector's JSON: importing them is enough to link some 0.1 MB in every app (an estimate).
  - Not worth it or not Tela's: the resolver of `net.Dial` (D-Bus and X11 over TCP), the font tables of go-text, the image decoders, `x/text`'s plural rules, repeated generic code.
- **Context-click selection in grid, tree and tag collections** (ADR-247): when Tela has such collections with selection, a right or Control click on an unselected item selects it first, as list boxes do (owner, 2026-11-08).
- **`tela add` and a component registry.** Picked up when `kit` has real users or a third party wants to publish components. `kit` is written meanwhile as self-contained files (no `internal/` imports, tokens instead of fixed colors), so a move to copied-source distribution stays cheap. Design questions for the ADR (options go to `API_PROPOSALS.md`):
  - **Unit of distribution:** copied source (shadcn style), Go modules, or a hybrid (copied source for UI components, modules for logic-heavy packages)
  - **Registry format:** static JSON index plus files over HTTPS with content hashes, the Go module proxy, or a git repository
  - **Updates:** a lockfile with per-file hashes and a three-way `tela diff` / `tela update`, so local edits survive
  - **Dependencies:** between items, on Go modules (pure Go only) and on theme tokens
  - **Trust:** diff before writing, no install-time code execution, hash pinning, optional signatures, a registry allowlist, a license recorded per item
  - **Third-party registries**, registry authoring tools, and non-interactive / `--json` modes with `tela mcp` tools for agents

## Discarded

Considered on 2026-10-20 and not planned. They can be reopened by the owner.

- **Visual designer** (Scene Builder / XAML Designer style): `Preview()`, `tela snapshot` and `tela inspect` serve the same loop for code and agents
- **Component gallery** (Storybook style): partly covered by `Preview()` and the `examples/`
