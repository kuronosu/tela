# Tela Limitations

> Small gaps no phase is planned for, and checks that need hardware the project
> lacks. Read the section of the area you work in, not the whole file (ADR-290).
> Open phases and status are in [`ROADMAP.md`](ROADMAP.md).

## Known limitations (not blocking)

A phase that works in the area, or an application that needs one, moves it into its tasks (ADR-267).

### Platform and desktop

- **Notifications (ADR-400):** on Linux and in the browser a click after the process ended, or the page closed, is lost, and `Notification.Open` with it. Linux needs the notification portal and D-Bus activation (`DBusActivatable` and a service file in every package), and then the desktop does not tell that a notification closed; the browser, a service worker. On Windows a click while the app starts, before `Run`, only raises the window.
- **File watcher on Windows:** on FAT, which keeps no change time, the poller and `tela mcp` miss a write that keeps the size and puts back the modification time.
- **Browser services (ADR-370, ADR-375):** Linux has no `Share`. macOS answers a silent share service only at the next `Share`.
- **Camera (ADR-409, ADR-411, ADR-413):** Linux has only V4L2: no laptop cameras that need libcamera, and no portal, so a Flatpak needs `--device=all`. Windows refuses one that gives only H.264 or RGB. Neither knows which side a camera looks at. A camera that is unplugged and comes back waits for `Open`.
- **Cursors:** on Wayland without `wp_cursor_shape_manager_v1` the app never changes the cursor, nor hides it in a pointer lock.
- **Pointer lock (ADR-404):** on macOS and in some browsers the motion has the system's acceleration. On X11 without XInput2 the motion is accelerated, in whole pixels, and one longer than half the window is cut. When the system refuses a request later than a second, one made meanwhile is refused with it. `tela mcp` does not record the motion of a locked mouse.
- **Touch (ADR-410):** on X11 a window that a finger drags by the app's own title bar does not snap, as in GTK. On the desktop a pen is a mouse. On Windows a field opens no touch keyboard.
- **Gamepads (ADR-407):** on Linux one that does not follow the kernel's gamepad specification (some generic ones, a left Joy-Con alone) is missing or has its buttons elsewhere. On Windows only those of XInput, four at most: a PlayStation or a Switch pad needs something like Steam Input. On macOS only those with an `extendedGamepad`; a button held at an app's first `Pad` counts as a press, and the child of `tela dev` may see no pad. In a browser only those it knows (the "standard" mapping), and no rumble in Firefox.
- **AT-SPI (ADR-387):** no Hypertext: Orca drops U+FFFC with the link's words. Announcements need Orca 45. On Wayland the extents on the screen are those in the window. No screen reader, on any system, can select the app's text outside fields.
- **NSAccessibility (ADR-376):** role descriptions are in English where AppKit has none; `AXFontName` has the family; no `AXColumn` elements, no scroll bars, no scroll by an amount. The client of CI's test runs inside the app, not outside as VoiceOver does.
- **UI Automation (ADR-387):** two scrolls that a client asks for before the app answers the first count from the same offset. A client that asks for the window's text after an update has it made again (17 ms for 10,000 texts, off the UI thread).
- **Packaging and updates (ADR-295, ADR-296):**
  - Delta updates are not written: a manifest's `patches` is read and ignored.
  - The flatpak bundle was never built (no `flatpak-builder` here), and no other squashfs reader checked the AppImage's.
  - A Windows zip swap that is killed between the renames of the program itself leaves a folder with no program to start; the old one is in `.update\old`.

### Text and fonts

- **Hyphenation (ADR-270):** a word does not break inside a ligature (`of-fice` in Source Serif 4, where ffi is one glyph), but at its other points; Chromium shapes both halves again.
- **Fonts (ADR-269):** in text whose language is not Chinese, Japanese or Korean, an installed CJK family that has every character wins over one that lacks some, so Japanese with a Chinese name in it may be all in a Chinese font. An installed family is emboldened by the @font-face rule (from 600, if it has nothing from 600); Chromium on Linux emboldens a named one more than 200 above its weight.
- **Font memory (ADR-279):** go-text keeps its own copy of the outlines of a variable font without HVAR or GPOS lookups, of a CFF font without GPOS lookups, of any font with kerx, and always of CFF2.
- **Selection (ADR-271):**
  - The copy is plain text only, and an app cannot cancel the drag of a selection.
  - A selection that covers more than 256 rows of a `VirtualList` is cleared when the row of one of its ends unmounts. One with both ends outside the list copies only the rows that are mounted.
- **i18n (ADR-266):** plural rules are CLDR 32's, from x/text, so Icelandic and Macedonian pick other compact and currency-name forms than ICU for some numbers, and a message never takes the `many` form of 1,000,000 in Spanish, French, Italian, Portuguese and Catalan. Compact percentages use the locale's percent pattern (ICU the percent unit's, which differs in a dozen languages). Currency names and compact patterns cover the 113 generated locales, and a currency that ended before 2020 shows its code. Skeletons have no rounding increments, cash digits, integer width, units, per mille, nor options after `scientific/`.

### Layout, drawing and input

- **Positioned spans (ADR-268):** on pages they are painted after their paragraph, not among the stacking context's other boxes, and the `opacity` and the filters of a span are not painted. An `absolute` element in an atomic inline (a button) of a `relative` span is placed by the positioned box around the paragraph.
- **Layout against Chromium:** a `min-h-*` over `h-fit` gives its height to a child in percent when the box is `absolute` or an item of a grid or a flex row. A `w-min flex-wrap` row is too wide with an item whose basis is larger than its content. A canvas with `min-w-0` widens a `w-min` grid. A `block` field without a width fills its block. A margin or padding in percent of a field or an `inline-block` counts from its own content's width, so what follows can overlap it.
- **Backgrounds:** a layer that repeats over 4096 times is painted only in its first tiles: 16 px dots stop at half of a 1920x1080 window.
- **Images:** the Exif orientation is ignored, so a phone's photo may show on its side.
- **kit:** an `Input` whose `EndContent` is wider than 24 px or comes after an `IconEnd`, and an `Alert` whose `Action` is over 60 px, rebuild once after mount (ADR-263). A `Checkbox` has no indeterminate state, and a `Table` with `RowHeight` no `Sticky` columns.
- **SVG (ADR-095, ADR-329):** in CSS, ignored are `min()`, `max()` and `clamp()`, the `translate`, `scale` and `rotate` properties, gradients and images in the root's `background`, and a `mask` with more than one layer or with a gradient (Chromium draws them). Text past 2^19 characters is not drawn.
- **Printing against Chromium (ADR-330, ADR-334):**
  - Text that overflows a row's item sideways is torn after a break: each item would need a list of its own.
  - An absolute box that sticks out of its containing block is kept whole, which can end the page earlier; Chromium cuts it.
  - At a resolution that is not a multiple of 96 dpi, a light line can show between the items of a broken row that touch, or that are over a translucent container, and where a page's part meets the fill below it.
  - After a forced break, a stretched item keeps all its height that is left, so the row can be taller.
- **Markdown, OAuth (ADR-298):** `kit.Markdown` builds the blocks out of view. `oauth` has no DPoP.

### Performance

- **Damage and backdrops (ADR-200, ADR-275):** drawn whole are the first theme switch over a backdrop after a rest, a frame that removes a dialog's scrim, and those whose first difference always moves. Backdrop filters are not cached inside layers (opacity, blend, filter or mask groups), over content that changes in every frame, or while they change size or place. Planning is O(commands × rectangles × snapshots). The snapshot of an element growing over 16 px a frame is retaken every other frame.
- **Occlusion (ADR-275):** only opaque colors, linear gradients and opaque images from 64x64 device pixels, not turned, scaled or in layers, hide what is below.
- **Layout (ADR-280):** a cell that changes the width of an `auto` or `fr` column places every cell of the columns that moved: about 11 ms in a `kit.Table` of 2000 rows without `RowHeight`. A grid with items aligned by their baselines sizes its tracks from every item at each change (2 ms with 300). `MarkContent` does not check images, paragraphs with atomic inlines or anchored boxes, nor ancestors with over 32 children (2 ms in a list of 3000 rows).
- **Recording (ADR-274):** every paint appends all the lists to the frame, a box with many leaf children is recorded whole when one changes, and rotations and skews can grow the damage a little.
- **Memory:** the frame's list is made again for each frame. Images that nothing shows, but the last 4 MB, are decoded again when they come back (25 ms of a theme switch). On Wayland, the doubled delay of the buffer trim never shrinks back.
- **Static selection:** a frame that changes over 64 paragraphs, or what is inert, walks the whole selected range.

### GPU

- **Backends:** there is no Metal device (macOS uses the CPU rasterizer under `telagpu`) and no D3D11, by the owner's choice.
- **Speed (ADR-281 to ADR-289):** on the UHD 630 at x2, 14 to 18 of the 704 frames of the dashboard's session take over 16.7 ms: those that draw the whole window or blur a large backdrop for the first time. The theme switch takes 39 ms on the RTX 3060 Ti, 29 of them build and layout. WebGPU copies each new atlas picture apart.
- **Robustness:** a window with an image pattern, a layer, a mask or a backdrop larger than the device's largest texture is drawn by the CPU rasterizer.
- **Presenting:** no explicit sync (`wp_linux_drm_syncobj_v1`), no version 6 feedback, no implicit modifiers (readback). An interactive resize makes a target and a buffer per frame (1.3 to 1.8 ms). Core cannot answer a backend that asks for a full frame when nothing changed.
- **Turned corners:** the tip of a rotated elliptical corner under 2 pixels thin is up to 90 levels off in a pixel.
- **CI** has no GPU, and core's GPU tests (`-tags telagpu ./internal/core`) run only by hand.
- **Textures (ADR-315):** memory that the GPU does not take is copied through its mapping, which is slow from NVIDIA video memory. Planes in several dmabufs are refused.
- **Intel Arc (Meteor Lake, Linux, Mesa 26.2.5; cause unknown):** dmabuf imports read wrong pixels, so the gate fails there (`TestImportStrides`, `TestVulkanDrawsTheScene`, `TestPainterOnTheWindow`), and so do core's `TestTextureGPU*`. Reading a frame back, which a window without dmabufs does in every frame, is slow (8.4 ms for `examples/canvas`).

### Audio and video

- **Audio (ADR-338 to ADR-340):**
  - No WMA. Fedora's `ffmpeg-free` is untried (ADR-416).
  - On macOS, HE-AAC that only the packets declare plays as plain AAC, without its highs.
- **Video files (ADR-341):**
  - On Windows, H.264 cropped at the left or top shows a few pixels off.
  - The rotation that a file asks for is ignored: a video recorded upright on a phone shows on its side.
  - An MP4 whose codec changes midway, or the configuration of its H.264, HEVC, AAC or Vorbis, stops there. Of a fragmented one only the first edit counts. A source that cannot seek plays no MP4 with `moov` after `mdat`.
  - `Duration` is 0 for a file that does not say it when its last fragments or clusters take over 1 MB (an MP4 without `mfra`, a live Matroska).

### Web

- Ctrl+Enter on a link opens no new tab. A list's first frame is slow (0.15 s for 300 rows). Pages do not have the `tela.FontURL` fonts of files with `//go:build js`.
- Two tabs that rewrite one big file may keep the earlier one; a hidden tab that is killed can lose the last change of a file over 100 KB.
- `h.Draggable` starts no drag; `OnDrag` works. Of a proxy's headers only `X-Forwarded-Proto` is read.
- Sound uses the default output, and recording loses samples in frames over 85 ms. 1080p video needs WebGPU and https.
- In a server's pages `i18n.T` and Tela's own labels keep the server's language; `i18n.UseLocale` gives the visitor's. Forms without the program have no checkbox, select or files. Offline, an app with a server opens only the program's page.

### Tools and tests

- **`tela dev` on Windows:** AF_UNIX sometimes misses that the other side ended, so a receive starts again every 250 ms.
- **`tela mcp --attach` (ADR-308):** `test` cannot replay the app's state from before the recording: it mounts a fresh screen. The recording ends at an action that fails part-way, or on a window with another's title. `film` is timed by the wall clock. An action on an app that draws without end waits 5 s for it to stop.
- **`telatest`:** while a sound plays, only real time limits a wait.
- **Codec tests:** the test vectors of the video codecs (65 files) and of Opus are read from `~/.cache/tela/{vp8,vp9,av1,opus}-vectors` and skipped without them, and a job of CI fetches them (ADR-386).

## Live checks (not blocking)

They need hardware or a desktop the project lacks. Each list runs in one session; results go to HISTORY.md.

### Every system

- [ ] Browser services (ADR-375): the badge, a logout with unsaved changes (on Windows with the window in the tray too), on a Mac the share sheet, the location prompt, the screen kept on, the network that goes and comes back
- [ ] H.264, HEVC and AAC (ADR-415, ADR-416): an MP4 of a phone at 4K, with seeks and a pause; sleep in the middle; on Windows without the HEVC extension, and an N edition; on a Mac, where they never ran, `TELA_LIVE=1 go test -count=1 -v -run LiveDecoders ./internal/video/videotoolbox` first
- [ ] Sound and video: `examples/player` on speakers and over Bluetooth, at 44.1 and 48 kHz (clicks, latency), in fullscreen (`kit.Video` too); a device unplugged or changed while it plays, sleep; the system's media controls and keys, with shuffle and repeat. On a Mac, the microphone's prompt from the bundle and from the Terminal; on Windows, `IAudioClient3`'s short periods, a denied microphone, Windows 10; on Linux, GNOME, KDE, `playerctl`, PulseAudio on real hardware
- [ ] Gamepads (ADR-407), by cable and Bluetooth: every button by its place, on a Nintendo pad too, and Home, Menu and Options with and without the focus; a quick press, one held while the focus comes back; the rumble; a pad that goes and comes back, or is there before the first `Pad`, also under `tela dev`. On a Mac, where they never ran, `go test -v ./internal/gamepad/gamecontroller` with a pad connected first; on Windows, never run with a pad, an Xbox pad's dongle and Guide (with the Game Bar), which motor is the low one, both stopped by Alt+Tab and at exit, the CPU that polling takes; in Chromium, Firefox and Safari
- [ ] Saved positions on a screen that is gone open inside the visible frame: titled, frameless and maximized, a second screen left of or above the first, mixed DPI, the Windows taskbar at the top or left
- [ ] The alpha of tray and notification icons on Windows and Linux, by eye

### macOS: one session on a real Mac (rented or borrowed)

This session gates v1.0's "macOS supported".

- [ ] Every example at Retina scale: trackpad scrolling, momentum and gestures, Cmd shortcuts, word movement; IOSurface presents at Retina scale, in a live resize and in a transparent window (ADR-278)
- [ ] Language: on a Mac in Spanish, an app with `es` and `en` catalogs, opened from the Finder, is in Spanish
- [ ] Keyboard: the swap of kVK_ISO_Section and the grave key on ISO keyboards, `charactersIgnoringModifiers` with Cmd+Shift, dead keys without an IME, the `flagsChanged:` pattern of Caps Lock, the keycode of the Globe key on new keyboards
- [ ] Pointer lock (ADR-404): `TestPointerLock` of `internal/platform/cocoa`; then, with a mouse and a touchpad, the cursor stays hidden and in place, with no jump at the start or pause at the end, also in clicks and drags near the edges; Cmd+Tab, Cmd+H, Cmd+M, a sheet and a menu opened with Ctrl+F2 give the mouse back, and a shortcut of the menu bar does not
- [ ] Japanese through the macOS IME, and dead keys with real key presses (synthetic events do not finish a composition)
- [ ] VoiceOver on `login`: reads, navigates and operates it, lines, labels and incremental updates, the reader's rectangle after a scroll (ADR-417), whether it speaks announcements and layout changes (they are posted on the NSWindow) and offers AXScrollToVisible; the headers and spans of a table and selecting in a list (ADR-246, ADR-277, ADR-376, ADR-387)
- [ ] System fonts: `system-ui` is SF, `ui-serif` New York and `ui-monospace` SF Mono; the glyphs of Apple Color Emoji sit where CoreText puts them
- [ ] `looks/gallery` in its Aqua designs, and `detect.Look()` choosing by the macOS version
- [ ] `examples/notes` as an app (`tela run .` in its folder): the tray, two windows, saved position, a file dropped from the Finder, a global shortcut in the background and with a non-US layout, a `tela-notes:` link from Safari into the running app, a note locked in the Keychain, the Trash, the file dialog's "Format:" popup
- [ ] Its notifications: the authorization prompt, actions; and `Notification.Open` (ADR-400), never run on a Mac: a click, on it and on its button, starts an app that quit and reaches `UseLaunch` once as `LaunchNotification` with `AtStart` (without it if the app runs), the window in front; whether the buttons of old notifications stay after the app shows others
- [ ] Its windows: the traffic lights and their hover glyphs after they move, vibrancy backdrops, a second start from the Terminal takes the focus (macOS 14)
- [ ] Quitting: Cmd+Q, the Dock's Quit and a logout, with and without `OnQuit`'s dialog, and with unsaved notes (`UseQuitRequest`)
- [ ] Menus: Control-click opens a kit context menu; the app bar's key equivalents with real keys (is cocoa's own matching still needed?); native message boxes and the app, Edit and Window menus in Spanish
- [ ] Drags: from Photos or Mail (file promises) and with another app's private types reach an `OnDrop` target; the image of a drag of text
- [ ] Transparent windows: clicks on the margin and the shadow reach the window below, those on the card do not, one right after the pointer moves onto a faint pixel is not lost; no system shadow or rim, vibrancy only behind the card
- [ ] Resize handles (`h.WindowResize`): transparent and frameless windows resize with the right cursors (diagonal ones are private on macOS 13 and 14), the press on a rounded corner's outer pixel, the size floor with a wide margin; a caption click closes an overlay, a drag does not
- [ ] Launches and associations: a file or link that starts the app reaches `UseLaunch` once as `LaunchOpened` with `AtStart`, a second process's as `LaunchForwarded`; `.note` registered as Viewer, then None (the Finder keeps the name and icon and drops the app from Open With); a role written by hand in Info.plist is reported
- [ ] Files: `tela dev` and a store edited in place past a real `ulimit -n`
- [ ] Login and Dock: `SetStartAtLogin` in System Settings, `Launch.AtLogin` at login, the Dock menu's tasks, Open Recent
- [ ] Packages (commands in `docs/wiki/CLI.md`; CI builds them and checks the ad-hoc signature): opened from the Finder, installed and updated; signed with a Developer ID and notarized, `spctl -a -vv -t execute` and `xcrun stapler validate` pass; run-time registration leaves the signed bundle valid
- [ ] Printing (ADR-327): the sheet and the app-modal panel, the paper and orientation it returns
- [ ] `tela dev`: a vibrancy backdrop shows through (ADR-310)
- [ ] Textures: `examples/texture`, frames of Metal textures and CVPixelBuffer pools, `Refresh` on ProMotion and at 59.94 Hz
- [ ] Camera (ADR-413), never run: `TELA_LIVE=1 go test -count=1 -v -run LiveCamera ./internal/camera/device/avf`; the prompt from a bundle, Terminal and an editor; the light goes out; unplugging, sleep, a closed lid, an iPhone

### Windows on real hardware

The project's VM has no GPU, scale 1 and square corners. Checks marked (VM) need only a person at it. In PowerShell `TELA_LIVE=1 cmd` is `$env:TELA_LIVE=1; cmd`.

- [ ] Camera (ADR-411), tried only through RDP: `TestLiveCamera` of `internal/camera/device/mf` with a local one; the light goes out; unplugged, held by another program, the privacy switches, and in an MSIX
- [ ] Scales above 100%: the rectangles that UI Automation gets, two monitors of different DPI
- [ ] Narrator on `login`, and NVDA and Narrator on incremental updates, lines, tables and the rectangle after a scroll (ADR-277, ADR-376, ADR-417)
- [ ] Windows 11: rounded corners and Mica; a frameless window with a client-area backdrop may hide the snap layouts flyout
- [ ] `TitleBarOverlay`: the snap layouts flyout, hover and presses on DWM's buttons, monitors of different DPI, the taskbar at the top, a monitor above a maximized window (its 8 px hidden band), the glyphs after a theme switch; on Windows 10 22H2 the window is frameless
- [ ] Transparent windows, at 100% and 150% and on Windows 10: clicks through the margin and the shadow, hover at the card's edge, `WindowDrag`, a DPI change, minimize from the taskbar, a press on a shadow pixel after the content changed under a resting cursor
- [ ] Resize handles, at 150% too: every side and corner, also of a 100x30 window; `WS_THICKFRAME` adds no border, shadow or rounded corners; a frameless window shrinks below 136x39 but no further than two corners; a caption click closes an overlay, a drag and Aero Snap do not
- [ ] Menus with real keys: Japanese and Russian bars (Alt and a letter, with and without IME, dark), `MenuItem.AccessKey`, a lone Alt on drawn bars, the setting that always underlines access keys (ADR-403)
- [ ] Message boxes: translated and long button labels keep their padding
- [ ] `examples/notes`: no menu bar in its windows; a file type registered with None keeps its description and icon and leaves "Open with"; a store reloads when another program edits its file
- [ ] (VM) A toast's button after the app exited: `TELA_LIVE=1 TELA_LIVE_CLICK=1 go test -run 'TestLiveToastClick|TestLiveToastActivator$' ./internal/platform/win32/`; and with the notes installed from its `.appinstaller` ("Notify when a file is saved", save, quit, click: notes starts from `WindowsApps`). `Notification.Open` (ADR-400) with real clicks, after the app exited and with it running; without `SingleInstance`, open twice, only the process that showed the toast reacts
- [ ] (VM) The share sheet: the toasts' command with `-run TestLiveShare`
- [ ] (VM) Start at login: the Run value and `Launch.AtLogin` after a logon; jump list tasks with icons reach `UseLaunch`; Recent and `ClearRecentDocuments`
- [ ] An arm64 MSIX on arm64 Windows
- [ ] Printing (ADR-327): copies and page ranges, and no printer installed
- [ ] `tela dev`: Mica and Acrylic reach the client area; a file dropped from the Explorer gets the effect that `OnDrop` set; a real press of a global shortcut
- [ ] GPU: `TELA_LIVE=1 go test -tags telagpu -run TestLiveGPU ./internal/core/` (the first frame after `ShowWindow`, images that keep their contents, `PrintWindow`, minimize and restore, a live resize, no flash of the old copy, back on the GPU after a sleep and a driver reset: ADR-418), a driver without an RGBA or BGRA unorm format, and the dashboard's frame times. On an Intel Arc only the tests without a window have run (`TestCompare/conic_x1` differs in one seam pixel)
- [ ] Direct3D textures (ADR-345), which have never run: `go test -c -tags telagpu ./internal/gfx/gpu`, then `TELA_LIVE=1 gpu.test.exe -test.run TestLiveD3D11 -test.v`. The D3D12 path and the window have no live test
- [ ] `FrameEvent.Refresh` with two monitors, a change of frequency only and RDP; `examples/texture` without a GPU
- [ ] IMEs in Japanese, Korean and Chinese: the candidate window's place at 150%, reconversion
- [ ] Pointer lock (ADR-404): `TELA_LIVE=1 go test -run TestLivePointerLock ./internal/platform/win32/` with its window in front; then with a real mouse the unit of the motion, one of 8000 Hz, Alt+Tab, Win+L and a UAC prompt during a lock, and turning past the edge in a remote desktop and a virtual machine

### Browsers

- [ ] In Firefox, in Safari and on phones: `examples/whiteboard` (touch, IME, clipboard, a screen reader), `examples/player` (sound, fullscreen); notifications and printing, which no example there uses
- [ ] WebGPU on AMD, on Windows and on macOS; a server behind a real proxy
- [ ] Pointer lock (ADR-404) in Firefox and Safari, and with a real mouse in Chromium on each system: the unit of the motion, with a scale other than 1 and the page zoomed

### Linux desktops

On Hyprland, a headless sway, GNOME or KDE.

- [ ] A real touch screen (ADR-410), tried only with made-up fingers (KWin, Xwayland, Windows), on Wayland, X11 and Windows: fling a list; select text and move its handles; a long press with `OnContextMenu`; two fingers on `examples/whiteboard`; a mouse between touches; tap, double tap and drag a title bar that the app draws, resize from an edge; a `Draggable` dropped in another app; a gesture of the system; a screen that is unplugged or turns
- [ ] `pointer-coarse:` (ADR-414), tried on fake devices only: `kit.NumberInput` on a machine with a touch screen while its mouse comes and goes, and on a Windows convertible that turns into a tablet
- [ ] Orca on `login`: lines, labels, errors, announcements and the rectangle after a scroll (ADR-376, ADR-417)
- [ ] The primary selection (ADR-406): selected text pasted with a middle click, to and from another app, on Wayland and X11
- [ ] DevTools: `tela dev --devtools ./examples/hello` on Wayland and X11 (its window beside the app, picking and highlighting, the profiler, resizes down to 760x440), and `tela mcp --attach` on the same session
- [ ] Printing: `TestLivePrint` (`internal/platform/internal/freedesktop`) with a print portal (GTK, GNOME or KDE), to a file
- [ ] Drag and drop, and clipboard data (images, files, rich text), with real apps on Wayland and X11: only a drop from Nautilus into a Wayland window has been tried; text dropped into a field; text drags within a window, between windows and apps (move, and Ctrl to copy)
- [ ] The drag autoscroll and the drag image; static text selection with real presses (double and triple click, Ctrl+C into another app)
- [ ] Camera (ADR-409), tried with a Brio 100: the light goes out; unplugging
- [ ] Video: X11's pacing on a 144 Hz monitor (ADR-343)
- [ ] `examples/notes`: sign in through a real browser with its demo server and a real one, the Secret Service's unlock prompts, desktop entry actions in the launchers (the entry is `NoDisplay`)
- [ ] The Trash (portal and home); the Background portal in a Flatpak; "Open with" lists an app registered with `NoDisplay=true`; an open that D-Bus activates (`gapplication launch`) arrives with `AtStart`
- [ ] X11: scale 2 (`Xft.dpi`), window positions and interactive moves on mutter, KWin and xfwm4 (`_NET_REQUEST_FRAME_EXTENTS` before the map, a title bar below the panel, mutter's `_GTK_WORKAREAS_D<n>`), several monitors and one that is gone (`RRGetMonitors`, Xorg 1.18+), a compositing manager that starts without MANAGER (an old picom), a touchpad fling with xf86-input-libinput
- [ ] Wayland where the compositor has them (sway does not): maximize, the window menu, icons, `xdg-dialog`, session restore, the suspended state on GNOME or KWin
- [ ] The fallback title bar on GNOME on Wayland: its look, `button-layout` from GNOME Tweaks, the resize band above it, double and right click; a file dialog modal to its window, a link opened with the focus
- [ ] Transparent windows on Hyprland: clicks on the margin and the shadow reach the window below, resizing by hand (Wayland and Xwayland) without flicker; the blur behind a card on KDE Plasma 6.5+ (`ext-background-effect-v1`, and `_KDE_NET_WM_BLUR_BEHIND_REGION` on KWin X11)
- [ ] A lone Alt after the compositor's Alt+drag does not open the menu bar
- [ ] GPU: `TestLiveDmabuf` on a visible workspace (its pixels, by eye), a frame of the UHD 630 composited by the RTX 3060 Ti, dmabuf presents on native Xorg with a Mesa driver (`TestLiveDmabufServer` tells what a server offers), the dashboard with `telagpu` on Wayland at scale 2 and through a resize, back on the GPU after a sleep and a driver reset
- [ ] Textures: `examples/texture` at scale 2 and 60 fps on a visible Wayland workspace, imports on AMD and on Intel `xe`, a real device loss, a window moved between outputs of different rates
- [ ] `tela dev` reloads while the window is minimized, on a compositor that sends the suspended state and on one that does not (ADR-310)
