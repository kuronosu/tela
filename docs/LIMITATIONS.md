# Tela Limitations

> Small gaps no phase is planned for, and checks that need hardware the project
> lacks. Read the section of the area you work in, not the whole file (ADR-290).
> Open phases and status are in [`ROADMAP.md`](ROADMAP.md).

## Known limitations (not blocking)

A phase that works in the area, or an application that needs one, moves it into its tasks (ADR-267).

### Platform and desktop

- **Notifications (ADR-400):** on Linux and in the browser a click after the process ended, or the page closed, is lost, and `Notification.Open` with it. On Linux it takes the notification portal and D-Bus activation (`DBusActivatable` and a D-Bus service file in every package), and then the desktop does not tell that a notification closed. In the browser it takes a service worker. On Windows a click while the app starts, before `Run`, only raises the window.
- **File watcher on Windows:** on a file system that keeps no change time (FAT), the poller, which only stands in for the native watcher, and `tela mcp` miss a write that keeps the size and puts back the modification time.
- **Browser services (ADR-370 to ADR-375):** desktops have no camera, Linux no `Share`, and Windows shares no files. macOS answers a share service that reports nothing only at the next `Share`.
- **Pointer lock (ADR-404):** on Wayland without `wp_cursor_shape_manager_v1` the cursor stays visible. On X11 without XInput2 the motion is accelerated, in whole pixels, and one longer than half the window is cut. When the system refuses a request that Tela had given up after a second, a newer request of that second is refused with it. `tela mcp` does not record the motion of a locked mouse.
- **Gamepads (ADR-407):** on Linux one that does not follow the kernel's gamepad specification (some generic ones, a left Joy-Con alone) is missing or has its buttons elsewhere. On Windows only those of XInput, four at most: a PlayStation or a Switch pad needs something like Steam Input. On macOS only those with an `extendedGamepad`; a button held at an app's first `Pad` counts as a press, and the child of `tela dev` may see no pad. In a browser only those it knows (the "standard" mapping), and no rumble in Firefox.
- **AT-SPI (ADR-387):** no Hypertext, whose U+FFFC Orca's default script drops with the link's words.
- **UI Automation (ADR-387):** two scrolls that a client asks for before the app answers the first count from the same offset. The window's text is made again after each update that a client asks it for (17 ms for 10,000 texts, off the UI thread).
- **Packaging and updates (ADR-295, ADR-296):**
  - Delta updates are not written: a manifest's `patches` is read and ignored.
  - The flatpak bundle has never been built (no `flatpak-builder` here), and no other squashfs reader has checked the AppImage's image.
  - A Windows zip swap that is killed between the renames of the program itself leaves a folder with no program to start; the old one is in `.update\old`.

### Text and fonts

- **Hyphenation (ADR-270):** a word does not break inside a ligature (`of-fice` in Source Serif 4, where ffi is one glyph), but at its other points; Chromium shapes both halves again. There is no German dictionary: Chromium's patterns (hyph-utf8's de-1996, MIT license) are about 70 KB compressed.
- **Fonts (ADR-269):** in text without a language, an installed CJK family that has every character wins over one that lacks some, so Japanese with a Chinese name in it may be all in a Chinese font. An installed family is emboldened by the @font-face rule (from 600, if it has nothing from 600); Chromium on Linux emboldens a named one more than 200 above its weight (a Regular from 700, a Thin already at 400).
- **Font memory (ADR-279):** go-text gets the full glyf and gvar of a variable font without HVAR or GPOS lookups, the outlines of any font with kerx, and always CFF2: it reads glyph extents and advances from its own copy of the tables. It would need functions of the caller for them, as HarfBuzz's font functions are.
- **Selection (ADR-271):**
  - The copy is plain text only, and an app cannot cancel the drag of a selection.
  - A selection that covers more than 256 rows of a `VirtualList` is cleared when the row of one of its ends unmounts. One with both ends outside the list copies only the rows that are mounted.
- **i18n (ADR-266):** plural rules are CLDR 32's, from x/text, so Icelandic and Macedonian pick other compact and currency-name forms than ICU for some numbers. Compact percentages use the locale's percent pattern (ICU the percent unit's, with a space that can break the line in a dozen languages, "pct." in Danish and "50 %" in Latin American Spanish). Currency names and compact patterns cover the 113 generated locales, and a currency that ended before 2020 shows its code. Skeletons have no rounding increments, cash digits, integer width, units, per mille, nor options after `scientific/`. ICU 78.3 and cldr-json 48 differ in a few places (fr-CH grouping, currency formats of the new European English locales, currency names in `my`).

### Layout, drawing and input

- **Positioned spans (ADR-268):** on pages they are painted after their paragraph, not among the stacking context's other boxes, and the `opacity` and the filters of a span are not painted.
- **Layout against Chromium:** a `min-h-*` over `h-fit` gives its height to a child in percent. A `w-min flex-wrap` row is too wide with an item whose basis is larger than its content. `width: stretch` does nothing on a canvas or a field in a flex container, a canvas with `min-w-0` widens a `w-min` grid, and fields with margins that are children of a block can differ in size.
- **kit (ADR-263):** an `Input` whose `EndContent` is wider than an icon button, and an `Alert` whose `Action` is over 60 px, rebuild once after mount to make room for it: the padding is of another element than the one measured, and Tela has no padding that follows a `Value`. Regenerating the Chromium pages of Tela-only pieces needs the Tailwind CLI.
- **SVG (ADR-095, ADR-329):** in CSS, ignored are `min()`, `max()` and `clamp()`, the `translate`, `scale` and `rotate` properties, gradients and images in the root's `background`, and a `mask` with more than one layer or with a gradient (Chromium draws them). Text past 2^19 characters is not drawn.
- **Printing against Chromium (ADR-330, ADR-334):**
  - Text that overflows a row's item sideways is torn after a break: each item would need a list of its own, which its positioned descendants leave.
  - An absolute box that sticks out of its containing block is kept whole, which can end the page earlier; Chromium cuts it.
  - A row whose container is translucent, or has no background of its own, can show a light line between items that paint side by side at 125, 150 and 300 dpi, and any box one where a page's part meets the fill below it.
  - A forced break in an item of a padded row leaves the bottom padding on the first page beside a stretched item.
- **Router, Markdown, OAuth (ADR-298):** Alt+Left navigates a `Router` behind a modal dialog, as in Chromium. `kit.Markdown` builds the blocks out of view, and no app can scroll it to a heading. `oauth` has no DPoP, and checks the redirect's issuer (RFC 9207) only when the server publishes its metadata at the origin of `AuthURL`.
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

- **`tela dev` on Windows:** AF_UNIX sometimes misses that the other side ended, so a receive starts again every 250 ms.
- **`tela mcp --attach` (ADR-308):** `test` cannot replay the app's state from before the recording: it mounts a fresh screen. The recording ends at an action that fails part-way, or on a window whose title another one has. `film` is timed by the wall clock. An action on an app that draws without end waits 5 s for it to stop.
- **`telatest`:** while a sound plays, only real time limits a wait.
- **Codec tests:** the test vectors (65 files) are read from `~/.cache/tela/{vp8,vp9,av1}-vectors` and skipped without them, and a job of CI fetches them (ADR-386). Run the container fuzzers with `-fuzzminimizetime 2s`: they stall on large inputs.

## Live checks (not blocking)

They need hardware or a desktop the project lacks and never block a phase. Each list runs in one session when the owner can arrange it; results go to HISTORY.md.

### macOS: one session on a real Mac (rented or borrowed)

This session gates v1.0's "macOS supported".

- [ ] Every example at Retina scale: trackpad scrolling, momentum and gestures, Cmd shortcuts, word movement; IOSurface presents at Retina scale, in a live resize and in a transparent window (ADR-278)
- [ ] Language: on a Mac set to Spanish, an app with `es` and `en` catalogs, opened from the Finder, is in Spanish
- [ ] Keyboard: the swap of kVK_ISO_Section and the grave key on ISO keyboards, `charactersIgnoringModifiers` with Cmd+Shift, dead keys without an IME, the `flagsChanged:` pattern of Caps Lock, the keycode of the Globe key on new keyboards
- [ ] Pointer lock (ADR-404): `TestPointerLock` of `internal/platform/cocoa`; then, with a mouse and with a touchpad, the cursor stays hidden and in place, without a jump at the start or a pause at the end, also in clicks and drags near the edges; Cmd+Tab, Cmd+H, Cmd+M, a sheet and a menu opened with Ctrl+F2 give the mouse back, and a shortcut of the menu bar does not
- [ ] Japanese through the macOS IME, and dead keys with real key presses (synthetic events do not finish a composition)
- [ ] VoiceOver on `login`: reads, navigates and operates it, lines, labels and incremental updates, whether it speaks announcements and layout changes (they are posted on the NSWindow) and offers AXScrollToVisible; the headers and spans of a table and selecting in a list (ADR-246, ADR-277, ADR-376, ADR-387)
- [ ] System fonts: `system-ui` is SF, `ui-serif` New York and `ui-monospace` SF Mono; the glyphs of Apple Color Emoji sit where CoreText puts them
- [ ] `looks/gallery` in its Aqua designs, and `detect.Look()` choosing by the macOS version
- [ ] `examples/notes` as an app (`tela run ./examples/notes`): the tray, two windows, saved position, a file dropped from the Finder, a global shortcut in the background and with a non-US layout, a `tela-notes:` link from Safari into the running app, a note locked in the Keychain, the Trash, the file dialog's "Format:" popup
- [ ] Its notifications: the authorization prompt, actions, a click; and `Notification.Open` (ADR-400), never run on a Mac: a click on one, and on its button, after the app quit starts it and reaches `UseLaunch` once as `LaunchNotification` with `AtStart`, and with the app running, without it; the window in front; whether the buttons of old notifications stay after the app shows others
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
- [ ] Gamepads (ADR-407), never run on a Mac: `go test -v ./internal/gamepad/gamecontroller` with a pad connected; an app sees the pads connected before and after its first `Pad`, also under `tela dev`; every button by its place, on a Nintendo pad too; Home, Menu and Options with and without the focus; the rumble; a pad that goes and comes back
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
- [ ] (VM) A toast's button after the app exited: `TELA_LIVE=1 TELA_LIVE_CLICK=1 go test -run 'TestLiveToastClick|TestLiveToastActivator$' ./internal/platform/win32/`; and with the notes installed from its `.appinstaller` ("Notify when a file is saved", save, quit, click: notes starts from `WindowsApps`). `Notification.Open` (ADR-400) with real clicks: the link of the toast and of a button after the app exited and with it running again, in front; and an app without `SingleInstance` open twice, where only the process that showed the toast reacts
- [ ] (VM) Start at login: the Run value and `Launch.AtLogin` after a logon; jump list tasks with icons reach `UseLaunch`; the Recent category and `ClearRecentDocuments`
- [ ] An arm64 MSIX on arm64 Windows
- [ ] Printing (ADR-327): copies and page ranges, and no printer installed
- [ ] `tela dev`: Mica and Acrylic reach the client area; a file dropped from the Explorer gets the effect that `OnDrop` set; a real press of a global shortcut
- [ ] GPU: `TELA_LIVE=1 go test -tags telagpu -run TestLiveGPU ./internal/core/` (the first frame after `ShowWindow`, images that keep their contents, `PrintWindow`, minimize and restore, a live resize, no flash of the old copy), a driver without an RGBA or BGRA unorm format, and the dashboard's frame times. On an Intel Arc only the tests without a window have run (`TestCompare/conic_x1` differs in one seam pixel)
- [ ] Direct3D textures (ADR-345), which have never run: `go test -c -tags telagpu ./internal/gfx/gpu`, then `TELA_LIVE=1 gpu.test.exe -test.run TestLiveD3D11 -test.v`. The D3D12 path and the window have no test
- [ ] `FrameEvent.Refresh` with two monitors, a change of frequency only and RDP; `examples/texture` without a GPU
- [ ] Sound: a device unplugged or changed while it plays, `IAudioClient3`'s short periods, Bluetooth, a denied microphone, Windows 10, the media flyout and keys
- [ ] Video: the player and `kit.Video` in fullscreen
- [ ] Browser services (ADR-375): the badge, also after a change of the scale, a logout with unsaved changes, also with the window hidden in the tray, the share sheet, the location prompt
- [ ] Pointer lock (ADR-404): `TELA_LIVE=1 go test -run TestLivePointerLock ./internal/platform/win32/` with its window in front; then with a real mouse the unit of the motion, one of 8000 reports a second, Alt+Tab, Win+L and a UAC prompt during a lock, and in a remote desktop and a virtual machine turning on and on past the edge
- [ ] Gamepads (ADR-407), never run with a pad: every button of an Xbox pad (Guide too, with the Game Bar) by cable, dongle and Bluetooth; which motor is the low one, and that both stop on Alt+Tab and at exit; a pad that goes and comes back; the CPU that polling a real pad takes

### Browsers

- [ ] `examples/whiteboard` in Firefox, in Safari and on phones: touch, IME, clipboard, a screen reader, notifications, printing, fullscreen
- [ ] WebGPU on AMD, on Windows and on macOS; a server behind a real proxy
- [ ] Pointer lock (ADR-404) in Firefox and Safari, and with a real mouse in Chromium on each system: the unit of the motion, with a scale other than 1 and the page zoomed
- [ ] Gamepads (ADR-407) in Chromium, Firefox and Safari: every button by its place, a quick press, a pad that goes and comes back, the rumble

### Linux desktops

On Hyprland, a headless sway, GNOME or KDE.

- [ ] Gamepads (ADR-407), by USB and Bluetooth: every button by its place, the rumble, a pad that goes and comes back, a button held while the focus comes back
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
