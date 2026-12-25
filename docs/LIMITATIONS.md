# Tela Limitations

> Small gaps no phase is planned for, and checks that need hardware the project
> lacks. Read the section of the area you work in, not the whole file (ADR-290).
> Open phases and status are in [`ROADMAP.md`](ROADMAP.md).

## Known limitations (not blocking)

A phase that works in the area, or an application that needs one, moves it into its tasks (ADR-267).

### Platform and desktop

- **Notifications (ADR-297):** on Windows, a click on a toast of an earlier run does nothing visible if the app is running again: `desktop` drops the event (`NotificationEvent.Earlier`) and the window is not raised. It needs public API.
- **Launch (ADR-262):** an app started hidden gets no `AtStart` for an open that D-Bus activated.
- **File watcher:** the poller misses a write that keeps the size and the modification time. Stores and the native watchers see it.
- **Windows (ADR-261):** on Wayland and X11 the compositor runs the resize, so `platform.ResizeFloor` is not applied and a card in a wide margin can shrink past its handles (`set_min_size` or `WM_NORMAL_HINTS` at the press would fix it). Only portal content punches holes in hit regions: an `absolute z-10` sibling over a resize band still resizes.
- **Browser services (ADR-370 to ADR-375):** desktops have no camera, Linux no `Share`, and Windows shares no files. macOS answers a share service that reports nothing only at the next `Share`. On Windows a badge ignores DPI changes, and a window in the tray does not hold a logout.
- **AT-SPI (ADR-387):** no Hypertext, whose U+FFFC Orca's default script drops with the link's words.
- **Linux startup:** only `tela.Run` reads the portal's settings ahead; other callers of `NewHost` wait for them. A backend that fails after that leaves its D-Bus connection open until exit.
- **UI Automation (ADR-387):** two scrolls that a client asks for before the app answers the first count from the same offset. The window's text is made again after each update that a client asks it for (17 ms for 10,000 texts, off the UI thread).
- **Packaging and updates (ADR-295, ADR-296):**
  - Delta updates are not written: a manifest's `patches` is read and ignored.
  - The flatpak bundle has never been built (no `flatpak-builder` here), and no other squashfs reader has checked the AppImage's image.
  - A long-lived child of an AppImage app holds the lock of its version, which delays the cleanup of that version.
  - A Windows zip swap that is killed midway has no recovery. Downloads that were not applied stay cached.
  - `tela update manifest` drops the fields it does not know when it rewrites a manifest.

### Text and fonts

- **Lines and carets (ADR-269 to ADR-273, ADR-332):** a line-through is neither snapped nor as thick as Chromium's. A caret can stop inside a grapheme that a span splits when the span changes the shaping. `space-x-*` after an inline with `Dir` goes in text order.
- **Hyphenation (ADR-270):** a point inside a ligature is not used. A word across spans takes the dictionary of the span where the line overflows (Chromium hyphenates its parts apart). A selection does not cover the hyphen, and a caret at the end of such a line sits before it. There is no German dictionary (120 KB, license not checked).
- **Fonts (ADR-269):** the system font index counts a variable font at its default weight. A child window's root ignores the language of an `i18n.Provider` above its `Window`. An installed CJK family with full coverage wins over one of the language's region, so some Japanese is drawn in a Chinese font. Synthesis uses the @font-face rule for system fonts too, and color fonts are never slanted.
- **Font memory (ADR-279):** go-text gets the full glyf and gvar of a variable font without HVAR or GPOS lookups, and of any font with kerx. A CFF CJK collection takes about 198 MiB of heap in go-text's parser. COLR glyphs that use the foreground color get the alpha of a translucent text color twice (to check against Chromium).
- **Text fields:** `AutoFocus` puts the caret at the start of the value (to check against Chromium).
- **Selection (ADR-271):**
  - `select-none` and `selection:` on a span inside a selectable paragraph are ignored.
  - Images in a selection get no tint, and the copy is plain text only.
  - There is no Linux PRIMARY selection, no trailing space on a Windows double click and no word selection on a Mac right click.
  - A selection is cleared when the `VirtualList` row of one of its ends unmounts, and an app cannot cancel its drag.
  - In a `relative` span with insets the selection is painted under the span's background, and hit testing ignores the vertical offset. The highlight of a line break uses the paragraph's own text even when a positioned span ends the line.
- **i18n (ADR-266):** plural rules are CLDR 32's, from x/text, so Icelandic and Macedonian pick other compact and currency-name forms than ICU for some numbers. Compact percentages use the percent pattern (ICU: the percent unit's). Currency names and compact patterns cover the 113 generated locales, and a currency that no region uses today shows its code. Skeletons have no rounding increments, cash digits, integer width, units, per mille, nor options after `scientific/`. ICU 78.3 and cldr-json 48 differ in a few places (fr-CH grouping, currency formats of the new European English locales, currency names in `my`).

### Layout, drawing and input

- **Layout against Chromium (ADR-268):**
  - A scrolling item (a textarea, an `overflow-auto` box) in a grid counts by its min-content, so one long word widens a `1fr` column.
  - A grid with a ratio that measures its content sizes a `minmax(min-content, …)` row unconstrained. An auto column of an `aspect-*` item with `min-h-0` takes the width that the content's height gives. `aspect-*` with `w-full` takes its height from the width before `max-w-*`.
  - A line that holds only out-of-flow anchors after a forced break makes a line box of its own.
  - Positioned spans are painted after their paragraph, not among the stacking context's other boxes. `top-[N%]` on a span counts as 0.
  - Not as in Chromium: an SVG with only a `viewBox` in a padded flex row or a fit-content parent, and `justify-self` on absolute boxes.
- **Fixed boxes:** one inside an absolute box that is not a child of its containing block gets no layout in the first frame, only in the next that lays out.
- **Outlines:** a negative `outline-offset` past half the box draws outside it.
- **Floating elements:** a menu limited to the room there is can end half a device pixel past the window at x1.5.
- **Menus (ADR-260):** drawn menus do not read Windows' "always underline access keys" setting (the native menu bar does), menus opened by a long press show the underlines, and a submenu wider than the window overflows on one side.
- **kit (ADR-263):** `Input` and `Alert` rebuild once after mount to apply their measured padding. A `Preview` below the root ignores its Theme and ColorScheme without a warning. Regenerating the Chromium pages of Tela-only pieces needs the Tailwind CLI.
- **Drag and drop (ADR-272):** after an autoscroll moves content under a resting drag, the drop target and the caret update only at the next drag event. An Input scrolls only sideways, and a step that goes from an inner container to an outer one ignores the transforms between them. `starting:` does not apply when an ancestor's `display: none` ends.
- **SVG (ADR-095, ADR-329):** ignored are entities inside an entity's value, CSS geometry properties (`r`, `width`), `calc()`, `em` and 3D turns in `transform`, `mask-image: url()`, `no-repeat` in `mask` and the root's `background`. Text past 2^19 characters is not drawn, and previous-sibling selectors over thousands of siblings end in `ErrTooComplex`.
- **Printing against Chromium (ADR-330, ADR-334):**
  - A `box-shadow` near the end of a page shows again at the top of the next. Filters do not spill onto the page before.
  - Beside a repeated header in a row's item, the container's background is missing. Items of a row show a seam at 125, 150 and 300 dpi.
  - Absolute children of a split box use its laid-out height, and their text can be cut at a break.
  - A forced break in an item of a row that fits leaves the container short; two in one item, its background too, and a clipped row can lose a line. Text that overflows a row's item sideways is torn after a break.
- **Router, Markdown, OAuth (ADR-298):** a `Router`'s history has no limit, and Alt+Left navigates behind a modal dialog, as in Chromium. `kit.Markdown` has no footnotes, heading anchors or skipping of blocks out of view. `oauth` has no RFC 9207 `iss` check, DPoP or retry on 401, and a rotated refresh token that it cannot store is lost without a word. `examples/notes` reads the keyring at every start, so a locked Secret Service may prompt a user who never signed in.
- **Examples:** `notes` and `dashboard` write many text sizes in px, which large text does not grow.

### Performance

- **Damage and backdrops (ADR-200, ADR-275):** these frames are still drawn whole: the first theme switch over a backdrop after a rest, one that removes a dialog's scrim, and those whose first difference moves in every frame. Backdrop filters are not cached inside layers (opacity, blend, filter or mask groups), over content that changes in every frame, or while they change size or place. Planning is O(commands × rectangles × snapshots) and was not measured on huge lists. The snapshot of an element that grows over 16 px a frame is taken again every other frame.
- **Occlusion (ADR-275):** only opaque colors, linear gradients and opaque images of at least 64x64 device pixels, not turned or scaled nor inside layers, hide what is below them.
- **Layout (ADR-280):** a cell that changes the width of an `auto` or `fr` column lays out every cell of the columns that moved: about 27 ms in a `kit.Table` of 2000 rows without `RowHeight` (1 to 2 ms if the column keeps its width). A grid with items aligned by their baselines, or with an item of an aspect ratio (an image too) and no width, sizes its tracks from every item at each change. A third of the time to mount a calendar page is shaping short paragraphs (a cache of shaped runs would cut it). A box whose colors alone changed is placed again, and the tree is placed twice when a sticky or floating box appears, leaves or has a reorder above it. `MarkContent` does not check paragraphs with atomic inlines or anchored boxes, nor ancestors with over 32 children.
- **Recording (ADR-274):** every paint appends all the lists to the frame, a box with many leaf children is recorded whole when one changes, and rotations and skews can grow the damage a little.
- **Memory:** at x2, the rasterizer's scratch buffers and the backdrop cache are most of what is allocated, and the frame's list is made again for each frame. Decoded images that nothing shows are decoded again when shown (25 ms of the dashboard's theme switch; the owner puts memory first). On Wayland, the doubled delay of the buffer trim never shrinks back.
- **Static selection:** a frame that builds or lays out walks the whole selected range.

### GPU

- **Backends:** there is no Metal device (macOS uses the CPU rasterizer under `telagpu`) and no D3D11, by the owner's choice.
- **Speed (ADR-281 to ADR-289):** on the UHD 630 at x2 the dashboard's glass, dialogs, palette and typing take frames over 16.7 ms (fill rate); on the RTX 3060 Ti, the theme switch and the palette's first results (new atlas pictures). Subpixel scrolling rasterizes coverage again, paths are hashed at every draw, an instance takes 384 bytes, and each new atlas picture is its own copy region (slow on ANV). Outer shadows would need a cache of coverage drawn by the device.
- **Robustness:** a window that fell back to the CPU stays there after a transient error. `gpu.Open` delays the first frame, and `tela dev` pays it at every reload. Pictures larger than the device's largest texture are left out.
- **Presenting:** no explicit sync (`wp_linux_drm_syncobj_v1`), no version 6 feedback, no implicit modifiers (readback). An interactive resize makes a buffer per frame, a buffer copy is a submission of its own that is waited for, and the framebuffer stays allocated without use. `FramePixels` and drag images read the whole target. Core cannot answer a backend that asks for a full frame when nothing changed.
- **CI** runs the GPU packages without a device.
- **Textures (ADR-315):** memory that the GPU does not take is copied through its mapping, which is slow from NVIDIA video memory. Planes in several dmabufs are refused.
- **Intel Arc (Meteor Lake, Linux, Mesa 26.2.5; the cause was not looked for):** dmabuf imports read wrong pixels, so the gate fails there: `TestImportStrides`, `TestVulkanDrawsTheScene`, `TestPainterOnTheWindow` and core's `TestTextureGPU*` with `telagpu`. `TestPlain` sometimes fails under contention. Reading a frame back is slow (8.4 ms for `examples/canvas`), perhaps for lack of a cached and coherent memory type; a window that presents no dmabufs, or `TELA_DEBUG`, does it in every frame.

### Audio and video

- **Audio (ADR-338 to ADR-340):**
  - AAC plays only in a browser. There is no WMA, and encoders write no tags.
  - Chained Ogg gives the tags of its first link, and plays in part when the first and last links share a serial. A damaged MP3 with LAME's tag tells a longer `Duration`.
  - A paused network radio goes on with old data. System controls count time while a player is `Waiting`. MPRIS has no shuffle or repeat.
  - `UseDevices` stays empty if no sound server ran when it mounted. An idle PulseAudio null sink plays the first sound up to 2 s late, and its clock can jump at the start (2 to 4 video frames dropped).
- **Video files (ADR-341):**
  - MP4 reads the first sample entry and the first real edit only, and `sidx` gives the duration but no seeks. A source that cannot seek plays no MP4 with `moov` after `mdat`.
  - Matroska does not resync after a damaged cluster element.
  - `Duration` is 0 for a fragmented MP4 without `sidx` and a Matroska file without `DURATION` tags.
  - A file that does not say where its sound ends is read to the end when the sound is the shorter (a cursor per MP4 track would fix it), and a seekable file is read twice.
  - Offsets in an MP4 may overlap samples, so the packets can add up to more than the file (each one is bounded). Matroska's Opus with a zlib CodecPrivate reads PreSkip before inflating it.
- **Video player (ADR-344):** `audio.UseMediaSession` takes an `*audio.Player`, so a video has no media keys nor "now playing". The timer that decodes ahead has no deterministic test.

### Web

- Ctrl+Enter on a link opens no new tab. A list's first frame is slow (0.15 s for 300 rows). Pages do not have the `tela.FontURL` fonts of files with `//go:build js`.
- Two tabs that rewrite one big file may keep the earlier one, and a hidden tab that is killed can lose the last change of a file over 100 KB.
- A screen reader cannot select text of the page outside fields: the platform contract has no action for it.
- Sound uses the default output, and recording loses samples in frames over 85 ms. 1080p video needs WebGPU and https.
- In a server's pages `i18n.T` and Tela's own labels keep the server's language; `i18n.UseLocale` gives the visitor's. Forms without the program have no checkbox, select or files. Offline, an app with a server opens only the program's page.

### Tools and tests

- **Profiler on Windows:** Go's clock moves in ticks of 0.5 to 15.6 ms, so fast phases show 0. QueryPerformanceCounter as `Config.DebugClock` would fix it.
- **`tela dev` on Windows:** AF_UNIX sometimes misses that the other side ended, so a receive starts again every 250 ms.
- **`tela mcp` (ADR-308):** with `--attach`, `test` records only the app's first window, stops at an action that fails part-way until the next build, and cannot replay a resize, dark mode or the state from before. The frame times of `film` are wall-clock. A line merged from several texts acts on the first. It waits out its timeout in an app that loops on `NextFrame`.
- **Guide for agents (ADR-313):** `docs/llms` has no recipe for `router`, `oauth` and `update`, nor for `UseDebounced` and `UseCloseRequest`.
- **`telatest`:** while a sound plays, only real time limits a wait.
- **Codec tests:** the test vectors (65 files) are read from `~/.cache/tela/{vp8,vp9,av1}-vectors` and skipped without them, and a job of CI fetches them (ADR-386). Run the container fuzzers with `-fuzzminimizetime 2s`: they stall on large inputs.

## Live checks (not blocking)

They need hardware or a desktop the project lacks and never block a phase. Each list runs in one session when the owner can arrange it; results go to HISTORY.md.

### macOS: one session on a real Mac (rented or borrowed)

This session gates v1.0's "macOS supported".

- [ ] Every example at Retina scale: trackpad scrolling, momentum and gestures, Cmd shortcuts, word movement; IOSurface presents at Retina scale, in a live resize and in a transparent window (ADR-278)
- [ ] Language: on a Mac set to Spanish, an app with `es` and `en` catalogs, opened from the Finder, is in Spanish
- [ ] Keyboard: the swap of kVK_ISO_Section and the grave key on ISO keyboards, `charactersIgnoringModifiers` with Cmd+Shift, dead keys without an IME, the `flagsChanged:` pattern of Caps Lock, the keycode of the Globe key on new keyboards
- [ ] Japanese through the macOS IME, and dead keys with real key presses (synthetic events do not finish a composition)
- [ ] VoiceOver on `login`: reads, navigates and operates it, lines, labels and incremental updates, whether it speaks announcements and layout changes (they are posted on the NSWindow) and offers AXScrollToVisible; the headers and spans of a table and selecting in a list (ADR-246, ADR-277, ADR-376, ADR-387)
- [ ] System fonts: `system-ui` is SF, `ui-serif` New York and `ui-monospace` SF Mono; the glyphs of Apple Color Emoji sit where CoreText puts them
- [ ] `looks/gallery` in its Aqua designs, and `detect.Look()` choosing by the macOS version
- [ ] `examples/notes` as an app (`tela run ./examples/notes`): the tray, two windows, saved position, a file dropped from the Finder, a global shortcut in the background and with a non-US layout, a `tela-notes:` link from Safari into the running app, a note locked in the Keychain, the Trash, the file dialog's "Format:" popup
- [ ] Its notifications: the authorization prompt, actions, a click
- [ ] Its windows: the traffic lights over its bar and their hover glyphs after they move, vibrancy backdrops, a second start from the Terminal taking the focus (macOS 14's activation)
- [ ] Quitting: Cmd+Q, the Dock's Quit and a logout, with and without `OnQuit`'s dialog, and with unsaved notes (`UseQuitRequest`)
- [ ] Menus: Control-click opens a kit context menu; the app bar's key equivalents with real keys (whether cocoa's own matching is still needed); native message boxes and the app, Edit and Window menus in Spanish
- [ ] Drags: from Photos or Mail (file promises) and with another app's private types reach an `OnDrop` target; the image of a drag of text
- [ ] Transparent windows: the desktop shows around the card, clicks on the margin and the shadow reach the window below and those on the card do not, a click right after the pointer moves onto a faint pixel is not lost, no system shadow or rim, vibrancy only behind the card
- [ ] Resize handles (`h.WindowResize`): transparent and frameless windows resize with the right cursors (diagonal ones are private on macOS 13 and 14), the press on a rounded corner's outer pixel, the size floor with a wide margin; a caption click closes an overlay and a drag does not
- [ ] Launches and associations: a file or link that starts the app reaches `UseLaunch` once as `LaunchOpened` with `AtStart`, a second process's as `LaunchForwarded`; `.note` registered as Viewer, then None (the Finder keeps the name and icon and drops the app from Open With); a role written by hand in Info.plist is reported
- [ ] Saved positions off every screen open inside the visible frame (titled and frameless, a second screen left of or above the first)
- [ ] Files: the kqueue watcher (`internal/watch`, stores, `tela dev`), a store edited in place past `ulimit -n`, `RENAME_SWAP` on APFS
- [ ] Login and Dock: `SetStartAtLogin` in System Settings, `Launch.AtLogin` at login, the Dock menu's tasks, Open Recent
- [ ] Packages (commands in `docs/wiki/CLI.md`): `tela package -format app,dmg -arch universal` opens in Archive Utility, runs, installs and updates; signed with a Developer ID and notarized, `codesign --verify --deep --strict`, `spctl -a -vv -t execute` and `xcrun stapler validate` pass; run-time registration leaves the signed bundle valid
- [ ] Printing (ADR-327): the sheet and the app-modal panel, the paper and orientation it returns
- [ ] `tela dev`: a vibrancy backdrop shows through (ADR-310)
- [ ] Textures: `examples/texture`, frames of Metal textures and CVPixelBuffer pools, `Refresh` on ProMotion and at 59.94 Hz
- [ ] Sound: `examples/player` on speakers and over Bluetooth, at 44.1 and 48 kHz (clicks, latency), a device unplugged, sleep, the microphone's prompt from the bundle and from the Terminal, Now Playing and the media keys
- [ ] Video: the player and `kit.Video` in fullscreen
- [ ] Browser services (ADR-375): the badge, a logout with unsaved changes, the share sheet, the location prompt

### Windows on real hardware

The project's VM has no GPU, runs at scale 1 and draws square corners. Checks marked (VM) need only a person at it.

- [ ] Scales above 100%: per-monitor DPI, the rectangles that UI Automation gets, two monitors of different DPI
- [ ] Narrator on `login`, and NVDA and Narrator on incremental updates, lines and tables (ADR-277, ADR-376)
- [ ] Windows 11: rounded corners and Mica; a frameless window with a client-area backdrop may hide the snap layouts flyout
- [ ] `TitleBarOverlay`: the snap layouts flyout, hover and presses on DWM's buttons, monitors of different DPI, the taskbar at the top, a monitor above a maximized window (its 8 px hidden band), the glyphs after a theme switch; on Windows 10 22H2 the window is frameless
- [ ] Transparent windows, at 100% and 150% and on Windows 10: clicks through the margin and the shadow, hover at the card's edge, `WindowDrag`, a DPI change, minimize from the taskbar, a press on a shadow pixel after the content changed under a resting cursor
- [ ] Resize handles, also at 150%: every side and corner, of a 100x30 window too; `WS_THICKFRAME` adds no border, shadow or rounded corners; a frameless window shrinks below 136x39 but no further than two corners; a caption click closes an overlay, a drag and Aero Snap do not
- [ ] Menus with real keys: Japanese and Russian bars (Alt and a letter, IME on and off, the dark bar), `MenuItem.AccessKey`, a lone Alt on drawn bars
- [ ] Message boxes: translated and long button labels keep their padding
- [ ] Saved positions on a monitor that is gone open on the primary one (mixed DPI, the taskbar at the top or left, maximized), inside the visible frame
- [ ] `examples/notes`: no menu bar in its windows; a file type registered with None keeps its description and icon and leaves "Open with"; a store reloads when another program edits its file
- [ ] The alpha of tray and notification icons, by eye
- [ ] (VM) A toast's button after the app exited: `TELA_LIVE=1 TELA_LIVE_CLICK=1 go test -run 'TestLiveToastClick|TestLiveToastActivator$' ./internal/platform/win32/`; and with the notes installed from its `.appinstaller` ("Notify when a file is saved", save, quit, click: notes starts from `WindowsApps`)
- [ ] (VM) Start at login: the Run value and `Launch.AtLogin` after a logon; jump list tasks with icons reach `UseLaunch`; the Recent category and `ClearRecentDocuments`
- [ ] An arm64 MSIX on arm64 Windows
- [ ] Printing (ADR-327): copies and page ranges, and no printer installed
- [ ] `tela dev`: Mica and Acrylic reach the client area; a file dropped from the Explorer gets the effect that `OnDrop` set; a real press of a global shortcut
- [ ] GPU: `TELA_LIVE=1 go test -tags telagpu -run TestLiveGPU ./internal/core/` (the first frame after `ShowWindow`, images that keep their contents, `PrintWindow`, minimize and restore, a live resize, no flash of the old copy), a driver without an RGBA or BGRA unorm format, and the dashboard's frame times. On an Intel Arc only the tests without a window have run (`TestCompare/conic_x1` differs in one seam pixel)
- [ ] Direct3D textures (ADR-345), which have never run: `go test -c -tags telagpu ./internal/gfx/gpu`, then `TELA_LIVE=1 gpu.test.exe -test.run TestLiveD3D11 -test.v`. The D3D12 path and the window have no test
- [ ] `FrameEvent.Refresh` with two monitors, a change of frequency only and RDP; `examples/texture` without a GPU
- [ ] Sound: a device unplugged or changed while it plays, `IAudioClient3`'s short periods, Bluetooth, a denied microphone, Windows 10, the media flyout and keys
- [ ] Video: the player and `kit.Video` in fullscreen
- [ ] Browser services (ADR-375): the badge, a logout with unsaved changes, the share sheet, the location prompt

### Browsers

- [ ] `examples/whiteboard` in Firefox, in Safari and on phones: touch, IME, clipboard, a screen reader, notifications, printing, fullscreen
- [ ] WebGPU on AMD, on Windows and on macOS; a server behind a real proxy

### Linux desktops

On Hyprland, a headless sway, GNOME or KDE.

- [ ] Orca on `login`: lines, labels, errors and announcements (ADR-376)
- [ ] Browser services on GNOME and KDE (ADR-375): the badge, a logout with unsaved changes, the location prompt
- [ ] DevTools: `tela dev --devtools ./examples/hello` on Wayland and X11 (its window beside the app, picking and highlighting, the profiler, resizes down to 760x440), and `tela mcp --attach` on the same session
- [ ] Printing: `TestLivePrint` (`internal/platform/internal/freedesktop`) with a print portal (GTK, GNOME or KDE), to a file
- [ ] Drag and drop, and clipboard data (images, files, rich text), with real apps on Wayland and X11: only a drop from Nautilus into a Wayland window has been tried; text dropped into a field; text drags within a window, between windows and apps (move, and Ctrl to copy)
- [ ] The drag autoscroll of a scroll container and the drag image; static text selection with real presses (double and triple click, Ctrl+C into another app)
- [ ] Sound: the media controls and keys of GNOME and KDE with `examples/player`, `playerctl`, PulseAudio on real hardware
- [ ] Video: X11's pacing on a 144 Hz monitor (ADR-343), `kit.Video` in fullscreen on Wayland and X11
- [ ] `examples/notes`: sign in through a real browser with its demo server and a real one, the Secret Service's unlock prompts, desktop entry actions in the launchers (the entry is `NoDisplay`)
- [ ] The Trash (portal and home trash); the Background portal in a Flatpak; "Open with" lists an app registered with `NoDisplay=true`; an open that D-Bus activates (`gapplication launch`) arrives with `AtStart`
- [ ] The alpha of tray and notification icons, by eye
- [ ] X11: scale 2 (`Xft.dpi`), window positions and interactive moves on mutter, KWin and xfwm4 (`_NET_REQUEST_FRAME_EXTENTS` before the map, a title bar below the panel, mutter's `_GTK_WORKAREAS_D<n>`), several monitors and one that is gone (`RRGetMonitors`, Xorg 1.18+), a compositing manager that starts without MANAGER (an old picom), a touchpad fling with xf86-input-libinput
- [ ] Wayland where the compositor has them (sway does not): maximize, the window menu, icons, `xdg-dialog`, session restore, the suspended state on GNOME or KWin
- [ ] The fallback title bar on GNOME on Wayland: its look, `button-layout` from GNOME Tweaks, the resize band above it, double and right click; a file dialog modal to its window, a link opened with the focus
- [ ] Transparent windows on Hyprland: clicks on the margin and the shadow reach the window below, resizing by hand (Wayland and Xwayland) without flicker; the blur behind a card on KDE Plasma 6.5+ (`ext-background-effect-v1`, and `_KDE_NET_WM_BLUR_BEHIND_REGION` on KWin X11)
- [ ] A lone Alt after the compositor's Alt+drag does not open the menu bar
- [ ] GPU: `TestLiveDmabuf` on a visible workspace (nobody has looked at its pixels), a frame of the UHD 630 composited by the RTX 3060 Ti, dmabuf presents on native Xorg with a Mesa driver (`TestLiveDmabufServer` tells what a server offers), the dashboard with `telagpu` on Wayland at scale 2 and through a resize
- [ ] Textures: `examples/texture` at scale 2 and 60 fps on a visible Wayland workspace, imports on AMD and on Intel `xe`, a real device loss, a window moved between outputs of different rates
- [ ] `tela dev` reloads while the window is minimized, on a compositor that sends the suspended state and on one that does not (ADR-310)
