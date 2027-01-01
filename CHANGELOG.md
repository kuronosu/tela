# Changelog

All notable changes to Tela are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow
[Semantic Versioning](https://semver.org/) as Go modules use it: while Tela
is v0, a release that breaks the public API raises the minor version and any
other release (features, fixes, a roadmap phase) the patch version; the owner may
release a small break, such as a rename, as a patch (ADR-208). Compatibility covers the public API only (`tela`,
`h`, the `tela` command's flags, the `Preview()`/`Previews` contract and the
`tela inspect` JSON); everything under `internal/` may change at any time.
In v0 a minor version may break the public API; such changes are listed
under **Breaking**, as are the small breaks released in a patch. See ADR-049 and ADR-208.

## [Unreleased]

<!--
Every entry under Breaking ends with the rewrite that `tela lint -fix` applies
for it, as `migrate: <name>` (a name in internal/lint/migrations.go, several
separated by commas), or with `migrate: none -- <why nothing can be rewritten>`
(ADR-305). internal/lint's tests fail on an entry without one.
-->

## [0.15.4] - 2027-01-01

Tela draws with the GPU by default on Linux and Windows, without a build tag. Nothing in the API breaks, but a Linux program now needs glibc: `-tags telacpu` keeps it static.

### Changed

- Tela draws with the GPU by default on Linux and Windows (amd64 and arm64), through Vulkan; it took the build tag `telagpu`, which means nothing any more and can go (ADR-459). Without a GPU, or with `TELA_RENDERER=cpu`, the CPU draws as before. macOS still draws with the CPU.
- **On Linux a program now needs glibc**, which the GPU's driver does. To keep one static file, for Alpine, an empty container or a server built with `go build`, build with `-tags telacpu`, which leaves the GPU out; in the tests of an app on Alpine, `GOFLAGS=-tags=telacpu`. The servers that `tela build -web` makes are static as before.
- `tela package`: the `.deb` has `Depends: libc6` when its program needs it.
- `tela build -android` and `-ios`: `-tags ""` no longer leaves the GPU out; `-tags telacpu` does.

### Fixed

- Linux, on the GPUs of Intel's Meteor Lake and Arrow Lake: a `tela.Dmabuf` that Tela copies with the CPU (`TELA_RENDERER=cpu`, `-tags telacpu`, or memory that its GPU does not take) shows the frame that the application drew. It mixed in pixels of earlier frames, since the kernel leaves the CPU's cache as it was.

## [0.15.3] - 2026-12-28

On Wayland, a window in view no longer freezes while its parent is out of sight. Nothing in the API breaks.

### Fixed

- Wayland: a window that is in view keeps showing the new frames of its textures, its canvases keep moving and its `web` queries keep refreshing while its parent is out of sight, as with the main window on a hidden workspace. Before, its textures stayed on their last frame, or empty when they were new (ADR-457).

## [0.15.2] - 2026-12-28

The scrollbar of a list is over its rows, also when they are positioned, and a press on it scrolls instead of reaching the row under it. Scrolling such lists draws much less. Nothing in the API breaks.

### Fixed

- The overlay scrollbar of a list whose rows are positioned (`relative`, `sticky`, a `z-*` or an effect) is over them and takes its press, as in browsers. Before, the rows covered it, and a press on it reached the row; `isolate` on the list is no longer needed for this (ADR-456).
- Scrolling redraws only what appears, also in a list whose rows are positioned, and around a list or a card with `overflow-hidden` that holds positioned boxes. Before, those boxes were drawn again on every step, up to the whole window.
- A paused video shows the frame of a seek, also on a busy computer. Before, a seek up to a second ahead could leave the picture on an earlier frame, though `Time` said the new place.
- `tela dev` shows all that the app wrote before it ended, also when you quit. Before, the last lines could be lost if the terminal, or the file, was slow to take them.

## [0.15.1] - 2026-12-27

The same app now runs on Android and on an iPhone, as an experiment: [Phones](docs/wiki/Phones.md) says what it needs and what works. On every system each finger on the screen clicks what it taps, and some faults of touch, video and the sound of browsers are fixed. Nothing in the API breaks.

### Added

- **Android and iPhone, experimental** (ADR-393): the same app, built with `tela build -android` or `-ios`, in every release from this one. Read [Phones](docs/wiki/Phones.md) first: it has run on one iPhone and in the Android emulator, and anything of it may change. Only those builds need Go 1.28, which `tela` downloads (its release candidate, until it is out); the rest of Tela stays on Go 1.27, and an app for a computer carries none of it.
- Android, experimental (ADR-393): an app runs unchanged, with touch and the on-screen keyboard, drawn by the phone's GPU through Vulkan, or by the CPU where that fails (ADR-394, proposed). It is built for Android 12 and later, and tried only in the emulator with Android 16. The keyboard composes, corrects and suggests, the clipboard is the system's (text), and Back closes what is open, goes back in a `Router` and else leaves the app. The app's background goes under the system's bars. It is built with `tela build -android`.
- iOS, experimental (ADR-393): an app runs unchanged on an iPhone, drawn by its GPU through Metal (ADR-395, proposed) or by the CPU, and is built with `tela build -ios`. The content moves with the keyboard, and the app's background goes under the status bar. Tried on one iPhone 17 with eleven of the examples.
- `tela build -android` writes an app as an `.apk`, and `tela run -android` installs it on a phone or the emulator, opens it and shows its log and how it ended, experimental (ADR-452). The ID, the name, the icon and the permissions come from `tela.App`. Without a JDK, the Android SDK or a C compiler: only Go 1.28, which it downloads, LLVM's `ld.lld`, and `adb` to install. `-key` signs with a key of yours instead of this computer's debug key.
- `tela build -ios` writes an app as an `.ipa` on any system, without a Mac or Xcode, and `tela run -ios` installs it on an iPhone by cable and shows its log once you open it, experimental (ADR-452). It is signed with a key and a provisioning profile that you have as files (`-key`, `-profile`) or by a command of yours (`-sign-cmd`): Tela asks for no Apple account. The questions of iOS about the camera and the like have the texts of `Services`. It needs Go 1.28, which it downloads, and LLVM's `ld64.lld`.
- `tela dev -android` and `tela dev -ios`: each save installs the app again on the phone, or the Android emulator, with the state of its components, experimental (ADR-452). The app shows a build that fails, and the panic that ended it when it opens again. On an iPhone the app closes by itself and you open it again.
- Safe area of phones, on Android, iOS and in browsers (ADR-396, proposed): the content stays out of the system's bars, the cutouts and the keyboard, and the background of the page goes under them, with nothing to do in an app. `App.EdgeToEdge` gives the content the whole screen, with the classes `pt-safe`, `pb-safe`, `px-safe`, `mt-safe`, `top-safe` and the rest, and `pb-safe-or-4` and `pb-safe-offset-4`. In tests, `telatest.WithInsets`, `App.SetInsets` and `telatest.EdgeToEdge`. A header or a bar along an edge of the safe area goes on to the edge of the screen too.
- On Android and iOS, experimental: the menu of a touch selection is the system's edit menu, and the text follows the size chosen in the phone's settings (`App.IgnoreTextScale` opts out).
- On Android and iOS, experimental: VoiceOver and TalkBack read and operate an app (ADR-399, proposed). Seven new labels, `tela.access.*`, can be translated with `tela.Labels`.
- On Android and iOS, experimental: `desktop.OpenFile`, `OpenFiles`, `SaveFile`, `Notify`, `Secret`, `SetSecret` and `DeleteSecret`, and on iOS `SetBadge` (ADR-390, proposed). An opened file is a copy, gone at the next start; `PickFolder` and `MoveToTrash` are `ErrUnsupported`.
- On Android and iOS, experimental: `tela.OpenURL` and `OpenPath`, `desktop.Share`, `UseKeepAwake` and `UseOnline`; and `net/http` finds hosts on Android.
- On Android and iOS, experimental: packages `video` and `audio` play with the system's decoders, with nothing to import (ADR-398, proposed): H.264, HEVC and AAC (MP4, .m4a, .aac), and VP8, VP9 and AV1 on Android; an iPhone plays VP9 and AV1 where its chip does, and no VP8. `-codecs` adds Tela's own of the last three.
- Sound on Android and iOS, experimental (ADR-397, proposed): package `audio` plays and records. A player pauses when the headphones go away or another app takes the sound, and waits through a call. Recording needs `Services.Microphone` in `tela.App`; there is no sound in the background yet.
- On Android and iOS, experimental: package `camera`, and `desktop.CurrentLocation` and `UseLocation` (ADR-391, proposed). They need `Services.Camera` and `Services.Location` in `tela.App`; without them the calls return an error.
- `examples/selftest`, an app that tries the features of Tela by itself on the phone or computer where it runs, and lists what fails.
- With several fingers on the screen, each one clicks what it taps, on every platform: before, `OnClick` was only for the first, and two thumbs that type overlap (ADR-392). Two fingers on one element are one click. Fingers that move together no longer lose moves to each other.
- A `Router` also goes back and forward with the keys made for it (`BrowserBack`, `BrowserForward`).

### Changed

- `examples/chat`, `examples/settings` and `examples/dashboard` fit a phone's window: one screen at a time or one column, with targets a finger can hit; desktop sizes look as before, and `tela new`'s settings and dashboard templates follow.

### Fixed

- `tela dev`: on a busy computer the log of the DevTools no longer keeps a warning of Tela twice.
- In a browser without the audio worklet (a page over http, an old browser), a sound that began on a busy computer could have its first 50 ms run into the next ones, heard as a click.
- A finger or a pen that slides off a button before it is lifted no longer clicks it, on every platform, as in browsers and phones (ADR-453).
- A video that the system's decoder takes, and only at its frames turns out not to decode, is an error of `Player.Err`, as one without a decoder is. Before, it played without a picture and Tela only warned in development.
- A box with `overflow-auto` whose content fits no longer shows a scrollbar, nor keeps room for a classic one, for the millionths of a pixel that a fractional scale or size leaves in the layout.

## [0.15.0] - 2026-12-26

Apps for the browser, with their pages and their server (from ADR-350 on); forms that check themselves; cameras, gamepads and touch screens; videos and sound with the decoders of each system; updates by patches; and text, layout, SVG and printing closer to Chromium. It fixes two security faults of `oauth`: update an app that signs in with it.

### Added

- Number skeletons take rounding increments, cash digits, integer width, per mille and exponent options: `precision-increment/0.05`, `precision-currency-cash`, `integer-width/##00` and `000`, `integer-width-trunc`, `permille`, `scientific/+ee/sign-always`, `E00`, `E+!0` (ADR-429).
- An indeterminate checkbox, for "select all" with only some selected: `Indeterminate` in `kit.Checkbox` and in `aria.ToggleOptions` (read by `aria.UseCheckbox`) draws a dash and announces the box as mixed, `h.AriaCheckedMixed()` does it by hand, and the `aria-[checked=mixed]:` variant styles it (ADR-424).
- Package `web`, one app with a client and a server (ADR-351): functions declared once (`web.Query`, `web.Mutation`, `web.Stream`) that run in process in a desktop app or a test, and over HTTP from a browser or, with `web.SetServer`, from a desktop client; the hooks `web.UseQuery` and `web.UseMutation` (shared answers, `StaleTime`, `Invalidates`, `Optimistic`); `web.Handler` and `web.ListenAndServe` for the functions and the built site, with cross-origin protection, limits, a Content-Security-Policy and compressed files; `web.Sessions` in an encrypted cookie; `web.Fetch`; `web.WithFakes` for tests. See the recipe `docs/llms/web.md`.
- Web apps are drawn by the GPU, through WebGPU, in the browsers and on the machines that have it, without a build tag (ADR-354): the same frames as the CPU rasterizer's, which draws everywhere else, while the device opens and after one is lost. A page chooses with `telaOptions = { renderer: "cpu" }`. A site whose own server sends a Content-Security-Policy adds the hash of the renderer's script, which the browser's console names, to `script-src`; `web.Handler` has it already.
- Web apps (ADR-350): `tela build -web` (or `GOOS=js GOARCH=wasm`) writes a folder for any static host, at any path of it: the page with a small loader, the program under a name with its hash, its brotli and gzip copies, a manifest and icons, from `App.Title`, `Description`, `RootClass` and `icon.svg`; it prints what a visitor downloads, and `-size` lists the largest packages. `tela run -web` serves the app on this machine, and `tela dev -web` reloads the page on every save with the state of the app kept, and shows build errors and crashes over it. `tela new`'s `.gitignore` leaves the folder out.
- Web pages without a program (ADR-352): `tela build -web` renders the package's `var App` to HTML and CSS, one page for each path of its `router.Routes`. A site whose pages need no program is only those pages, about 5 kB each; for any other app they are what a visitor and a search engine see until the program has started, and the build names what needs it. `-static` leaves the program out, `-static=false` always adds it. `telatest.SiteJSON` returns the pages.
- Files in a browser (ADR-353): `os`, `desktop.Setting`, `desktop.Store`, `desktop.Logger` and crash reports work in a web app and last after a reload. Tabs of the app share them, and the last change of a file wins. File dialogs, dropped files and "save as" give paths that `os` reads and writes; a file saved where the browser cannot write is downloaded. A page has no safe place for secrets, so `desktop.SetSecret` answers `ErrUnsupported`.
- Text in a browser without fonts in the program (ADR-353): `tela build -web` puts Tela's fonts beside the program and the page fetches each when text first needs it: a small file for the languages of western Europe, and the whole font for other characters. `tela.FontURL` names font files to fetch, for other scripts or an app's own look; `tela build -web` says when only the build for `js` has one, so the pages do not (ADR-443).
- Apps with a server in one package (ADR-355): `func main() { web.Main(App) }` runs the app in a browser, its server in the program that `tela build -web` writes (one static file for `linux/amd64` or `-server os/arch`, with the site in it), and a window otherwise. `tela dev -web` and `tela run -web` run both sides: a change restarts the server while requests wait, sessions go on, and errors of either side show over the page. `web.Configure` sets the server's options, `web.Handle` adds a handler of your own, and `tela new -template web` starts such an app.
- Pages made on the server (ADR-355): `web.Pages(app)`, which `web.Main` uses, renders the address of each request to HTML with the answers of its `web.UseQuery` calls. The program starts with those answers, without a loading state or a second request, and a page that needs no program comes without one. `web.Head` gives a screen its title (the window's too), description, preview, canonical address, status and `MaxAge`; `router.Navigate` is a redirect there and a move in a running app; addresses that the app does not have are a 404. `telatest.OpenPage` tests a page, and starts the app in it.
- What a visitor does before the program of a page has started is not lost: the text typed in its fields, what was checked and chosen, the focus and the last button pressed are given to the app.
- `Name` on `kit.Checkbox`, `kit.Switch`, `kit.RadioGroup` and `kit.Select` (and `h.Name` on what the hooks of `aria` make): a form of `web.SubmitTo` sends them, also from a page without the program, where they are the browser's own fields with the look of `kit` (ADR-425). The open list of a select has that look, and the icons, in the browsers that can (Chromium's, Safari 27); elsewhere it is the system's.
- Files in a form of `web.SubmitTo`, also from a page without the program: `kit.FileInput{Name: "photo"}` in the form and a `web.File` in the request, within `web.MaxRequest`; `web.NewFile` makes one (ADR-438).
- `tela dev` gives the app the arguments that follow the package, and those after `--`: `tela dev ./cmd/notes a.txt -- -v`, as `tela run` does.
- `web.Socket[Req, In, Out]` (ADR-357), a function that talks both ways for as long as it runs, over a WebSocket: the server's `Handle` and the client's call each get a `web.Conn` with `Send` and `Receive`, and the socket closes when either returns. For what a client says many times a second (cursors, a game), where a stream and mutations are as many a second as the network has round trips. It works in process, from a browser and from a desktop client, with the middleware, sessions, origin rules, fakes and `web.Reconnect` of the other functions; behind nginx it needs the `Upgrade` lines of the wiki.
- A touchpad's pinch reaches the app on every platform as browsers have it: `OnWheel` with `Ctrl` true and a small `DeltaY`, where `math.Exp(-DeltaY/100)` is the scale. In a browser Ctrl and the wheel get to the app too, and the page zooms unless the handler calls `PreventDefault` (ADR-358).
- Tailwind's `touch-*` classes (`touch-none`, `touch-pan-x`, `touch-pan-y`, `touch-pinch-zoom`...): what a finger on an element scrolls around it, and in a browser whether two zoom the page.
- `tela mcp`: `hover {"dx": 40}` moves the mouse by a distance, the motion that a locked mouse gets, and `test` writes it as `app.MouseMoveBy`.
- `telatest`: `App.Finger`, a finger moved by hand, several at once; `App.PinchAt` and `App.TouchpadPinchAt`.
- `examples/whiteboard`: a whiteboard that several people draw and write on at the same time, in a browser and in a window, with its server.
- [telaui.dev/examples](https://telaui.dev/examples/) has all the apps of `examples/`, ten of them running in the browser.
- The gallery of `kit` runs in the browser, at [telaui.dev/examples/kit](https://telaui.dev/examples/kit/), with an address for each component, and `examples/kit` fits a phone: under 768 px a menu in the header takes the place of the sidebar.
- `tela.ScaleFn`: a scale read from a `Value` in the paint phase, as `TranslateFn` does with a translation.
- `will-change-transform` and `will-change-auto`: while the transform of a box with the class changes, frames show a kept picture of its content, moved and scaled, and 150 ms after the last change it is drawn sharp. Zooming a large drawing takes the time of an image (ADR-359).
- `web`: a desktop client keeps the cookies of its server between runs, so that who signed in stays signed in; `web.CookiesInMemory` does not keep them (ADR-363).
- `web.ParseFlags`: an app's own flags and arguments beside `web.Main`'s, and whether this run serves. A window warns in development of the arguments it ignores.
- `web.OnSettled`: called when a mutation ends, even if the component that started it is gone.
- `Sessions.SignedIn`: a test calls a handler as someone who signed in.
- `tela build -web` lists the pages that need the program, and why, for an app with a server too.
- `tela build -web -offline`: the web app opens with no network, and takes up a new build at the next load; `-offline=false` removes it (ADR-365). For an app with a server it keeps the program's page and the pages visited that are the same for everyone, those with a `MaxAge` (ADR-438).
- Delta updates (ADR-434): `tela update manifest -patches 3` makes patches from the last three versions of an AppImage, a Windows zip and a macOS bundle, and `update` downloads one instead of the whole file, 1.5 MB instead of 27 for a commit of `examples/notes`. Versions of an app built with an older Tela download the whole file.
- `tela package -web`: one zip of the site, or of the app's server.
- Pages that a server makes are in the visitor's language (`Accept-Language`) when the app has it, with `i18n.T`, the `Format` functions and Tela's own labels as with the hooks (ADR-443), and an app in a browser tries all the languages of the visitor (ADR-362).
- `router.Route.Prerender`: the parameters of the pages that `tela build -web` writes for a route such as `/posts/:slug`.
- `web.TrustProxies`: the addresses of the proxies whose `X-Forwarded-Proto` the server believes.
- `web.SubmitTo` makes an `h.Form` send its fields to a `web.Mutation`, also from a page without the program or with JavaScript off, with an anti-CSRF token in the form and in a cookie (ADR-420); `web.MutationResult.IsSuccess` (ADR-364).
- In a browser, a click or Enter with Ctrl (Command on a Mac) or Shift, or the middle button, opens a link in another tab or window (ADR-360).
- `tela.WindowState.Suspended`: the system shows nothing of the window now, as a hidden tab.
- Package `audio` plays and records in a browser, over plain http too (ADR-366), and in an `AudioWorklet` where the page has one, so that a late page does not click (ADR-421): sound starts after the first click or key, and the microphone needs https or localhost. `audio.UseMediaSession` has the browser's media controls and the media keys. Chromium's browsers play on another output than the default one, listed once a microphone was allowed.
- Every text that `aria` and `kit` say by themselves can be translated with the built-in labels (`tela.Labels`): the color picker, the calendar, the date pickers, dialogs, comboboxes, the video controls (ADR-368).
- In a browser, AAC plays with the browser's decoder: the sound of MP4 and Matroska videos, and `.m4a` and `.aac` files with package `audio` (ADR-369).
- In a browser, the app's files are kept when the disk is full, if the browser agrees (ADR-370).
- In a browser, large images are decoded by the browser, so that the app goes on meanwhile: they show a moment after the rest, with their room already there (ADR-374).
- Package `video` in a browser, with the browser's own decoders (WebCodecs, on https or localhost): 1080p VP8, VP9 and AV1 play smoothly with WebGPU, and H.264 and HEVC play where the browser has them (ADR-367).
- `h.Draggable`, and the drag of selected text, in a browser: to other elements and windows of the app with all of its data, by mouse, pen or finger, and with a mouse out to other tabs, pages and programs with what is text (and a file, in Chromium's browsers).
- Package `camera`: show a camera, take photos and read its pictures (a QR reader), in a browser over https (ADR-372), on Linux with the cameras that the kernel has as `/dev/video*` (ADR-409), those of libcamera through PipeWire, and the portal in a Flatpak (ADR-428), on Windows with Media Foundation (ADR-411), and on macOS with AVFoundation, written without a Mac and never tried on one (ADR-413). `telatest.App.Camera` fakes it.
- The guide for coding agents has a recipe `app`: `router`, OAuth sign-in, self-update, `UseDebounced` and `UseCloseRequest`.
- What the system gives an app, on the desktop and in a browser (ADR-370, ADR-371, ADR-375):
  - `desktop.UseKeepAwake` keeps the screen on, and so does a playing video.
  - `desktop.UseOnline` tells whether there is a network. `web.UseQuery` asks again for old or failed answers when it returns.
  - `desktop.SetBadge` shows a number on the icon: in macOS' Dock, over the task bar buttons on Windows, on Linux in KDE's task bar and the docks that have it, for an app with a desktop entry, and on an app installed from a browser.
  - `tela.UseUnsavedChanges`: a browser asks before the page is closed, reloaded or left; on Windows and in GNOME it holds a logout or a shutdown; on macOS, where a logout already asks the app, it marks the window's close button.
  - `desktop.Share` shows the share sheet in the browsers that have one, on macOS and on Windows 10 (1809) and later. Elsewhere it returns `ErrUnsupported`.
  - `desktop.CurrentLocation` and `desktop.UseLocation`: where the device is, in a browser (https), on Linux (the desktop portal with GeoClue), on Windows 10 and later, and on macOS for an app that declares `Services.Location`. `telatest` sets, moves and refuses it.
- `kit.Markdown` has footnotes, `[^1]` and `[^1]: text`, with links both ways and a "Footnotes" region; their names are the built-in labels `tela.markdown.footnotes`, `.footnote` and `.footnoteBack`. Its headings have GitHub's anchors, and a link to `#anchor` moves the focus to the heading and scrolls it to the top, without calling `OnLink` (ADR-401).
- Screen readers get more from every app (ADR-376):
  - Text by the lines on the screen, soft wraps included, by whole words in any language, with the box of each character, its font, colors and language, and the text selected in the page.
  - The labels, the description and the error message of a control; a `kit.Field` ties its error to its control.
  - A slider, a splitter or a color area can be set to a number at once.
  - On Windows also tables with their headers and dialogs as windows; on macOS the active option, the sort direction, the current item, keyboard shortcuts and the rows of a treegrid; on Linux the selected items inside groups.
- On Linux a screen reader gets more (ADR-387):
  - Tables, grids and tree grids with their rows, columns, merged cells, headers and caption, and where a row is in a virtual one; a table sorted another way says so.
  - Selecting an item no longer opens it, all the items can be selected or none, and it cuts, copies, pastes and deletes in a text field.
  - A value's text, an item's place in its list, the current page, a shortcut and the like are read again when they change; where a link leads; an indeterminate progress bar; a named form as a landmark.
  - Orca's structural navigation finds the next heading, link, button, field, list or table that shows in the window, in its GUI mode: press Orca+Z twice, since Orca starts it off in an app that is not a browser.
  - A paragraph with links is read whole, with each link in its place, and not in pieces.
- A screen reader can select the app's text outside fields, on Linux, Windows and macOS (ADR-446).
- In a browser, screen readers and the tools that drive a page write and select in the app's text fields, and scroll its lists. They get the text selected in the page, and the columns and spans of a table. A touch keyboard that moves the caret, as with a slide on the space bar, moves the app's, and a password manager can fill a password.
- On macOS a screen reader gets the headers, the columns and the spans of a table, also of one that builds only the rows in view, hears a changed sort direction, and selects in a list without opening the item. The names of roles that macOS lacks are built-in labels, `tela.role.navigation` and the like, that a catalog translates (ADR-446).
- On Windows a screen reader hears of every property that changes, and knows how far a list is scrolled and can scroll it, the place of each cell of a table with its spans and of the rows that are not loaded, and the text of the window as one, with a selection over several texts. It selects an item without opening it. Older programs that use MSAA instead of UI Automation read Tela windows too.
- Under `tela dev` a screen reader stays where it was when the app reloads, and an action that it asked for during the reload is done after it (ADR-387).
- `Bind` on every control of `kit` that has a value: the value and its change in one field, `kit.Input{Bind: name}` with `name := tela.UseValue("")`. `Value.Field` makes a binding to one field of a struct, so a form is one value: `kit.Switch{Bind: form.Field(func(f *Form) *bool { return &f.News })}` (ADR-379). `h.BindValue` takes one too.
- `kit.NumberInput`: a field for a number of any integer or float type, `kit.NumberInput[int]{Bind: qty, Min: new(1), Max: new(99)}`, with its limits, its steps and buttons in three places (`kit.NumberStacked`, `NumberSides`, `NumberEnd`), larger where the user points with a finger. It is written and read as the language does (ADR-388).
- `kit.NumberInput{BindOptional: age}`, with a `*int`: a number that may be missing. An empty field is nil. A form of `web.SubmitTo` takes a pointer to a number in its request, nil for an empty text (ADR-412).
- `Sticky` columns in a `kit.Table` with `RowHeight`, and at the end of any table: the last columns that are `Sticky` stay at the end edge when it scrolls sideways (ADR-445).
- `kit.UseMarkdown`: the headings of a document, for a table of contents, and `ScrollTo` one of them: `kit.Markdown{Doc: doc}`. `MarkdownStyle` has `FootnoteRef` and `Footnotes` (ADR-412).
- `oauth.Config.Issuer`: the endpoints that the server publishes (RFC 8414, OpenID Connect Discovery) in place of written ones, and the issuer of every redirect checked. `oauthtest` publishes its own (ADR-412).
- `oauth.Config.DPoP`: the tokens are bound to a key made at each sign-in and kept with them (DPoP, RFC 9449), and the token requests and those of `Session.Client` carry a proof signed with it, with the server's nonce; with a server that does not bind them the sign-in fails (ADR-441).
- Tailwind's `pointer-coarse:`, `pointer-fine:`, `any-pointer-coarse:` and `any-pointer-fine:`, for larger targets where the user points with a finger, on every system and in the pages of a site, and `tela.UseCoarsePointer` for another layout. They follow the devices while the app runs. In tests, `telatest.CoarsePointer` and `App.SetCoarsePointer`; in `tela mcp`, `prefer {"coarsePointer": true}` (ADR-414).
- `bg-radial/srgb`, `bg-radial/oklab`, `bg-conic/srgb` and `bg-conic/oklab`, as Tailwind has them.
- Tailwind's `group-enabled:` and `peer-enabled:`: a group, or a previous peer, that is not disabled.
- `h.AriaColCount`, `h.AriaColIndex`, `h.AriaColSpan` and `h.AriaRowSpan`, for the tables and grids that an app builds itself (ADR-412).
- A program that tests an app from outside finds an element by its `h.ID`: the AutomationId on Windows, the AXIdentifier on macOS, the AccessibleId and the attribute `id` on Linux. An ID of `tela.UseID` is not one (ADR-412).
- `telatest`: `App.SetAccessKeyCues`, the system's setting to always underline the access keys of the menus, and `App.PrimarySelection`, the text of Linux's primary selection (ADR-412).
- Package `hyphen/de`, for `hyphens-auto` in German: `de.German`, with the patterns that Chromium has (ADR-412).
- `BindOpen` on every component of `kit` that opens and closes, in place of `Open` and `OnOpenChange`: `kit.Dialog{BindOpen: open}` with `open := tela.UseValue(false)`. In a menu, `BindChecked` on a checkbox item and `Bind` on a radio group. In dev mode, an `Open`, or a menu item, that nothing stores now warns when the user tries to change it (ADR-383).
- `kit.UseForm`: forms that check themselves. The rules are a func over the whole struct (`e.Add(&a.Email, "Write a full e-mail address.")`), so one may look at two fields. An error shows when the user leaves a field that they changed, or for all when they send the form, which focuses the first one. `Form.Validate(email, password)` is for the Next of a form in steps. `Form.Refuse` shows at their fields the messages of a `*web.Error` (ADR-380). `Form.List` edits a slice row by row: `Add`, `Remove`, `Move`, errors that go with their row, and lists in the rows; the rules name an element by its address, `&o.Lines[i].Qty` (ADR-385).
- Package `form`: `Errors` and `Check`, with nothing of a screen in it, so that a type has its rules and a server runs the same ones.
- Dev mode warns when the user changes a control that has a `Value` (`Checked`, `Pressed`) and nothing that stores the change, in `kit` and in `h.Input` and `h.Textarea`: it went back to its value with no message.
- `Text` in `kit.Button`, `Badge`, `Toggle`, `Label` and `Tooltip` and in `router.Link`: `kit.Button{Text: "Save"}` in place of `Children: Text("Save")`, which stays for a label that is more than text.
- `tela lint` reports `stale-set`: a second `setCount.Set(count + 1)` in the same run of a function, or one in a loop, which overwrites the update before it. `-fix` turns it into a `setCount.Update` where that means the same.
- `tela lint` reports `if-eager`: an argument of `If` or `IfElse` that panics when its condition is false, such as `If(u != nil, Text(u.Name))` or `If(len(xs) > 0, Text(xs[0]))`, since Go evaluates every argument.
- `tela new -template web` checks what a visitor writes with the same rules in the page and in the server.
- Games and cameras (ADR-404, ADR-407):
  - `ElementRef.RequestPointerLock`, `ExitPointerLock` and `PointerLocked`, with `h.OnPointerLockChange`: the mouse hidden and held in place, all its events for one element. The first Escape always releases it.
  - `MovementX` and `MovementY` in `tela.MouseEvent` and `tela.PointerEvent`, as in the DOM.
  - `tela.UseGameInput(view)`: the mouse, the keys and the gamepads as state, read once a frame from any goroutine: `f.Mouse.MovementX`, `f.Keys.Down("KeyW")`, `f.Pad(0).LeftX`, with `Pressed`, `Released` and `Axis`. A quick press is not missed. A loop that rests waits in `Wait`, and a canvas that reads it is drawn again by itself.
  - Gamepads on every system, by the place of their buttons, with their sticks, triggers and rumble. On Windows, those of XInput, the DualShock 4, the DualSense and the Switch Pro Controller (ADR-427).
  - `telatest`: `App.MouseMoveBy` and `App.RefusePointerLock`; `App.KeyDown` and `App.KeyUp` (a modifier held so counts for the clicks, moves and keys that follow), a button for `App.MouseDown` and `App.MouseUp`, and `App.ConnectGamepad`.
  - `examples/texture` has a camera: a click on the planet or the mountains, then the mouse, W A S D, the arrows, the wheel or a gamepad.
- `kit.App(tela.App{...})` gives the window what the kit needs: its theme, unless the app sets one, and `bg-background text-foreground` under its `RootClass` (ADR-382). The apps of `tela new -template web` had no kit theme: their corners are now those of the kit.
- `web.UseStream` listens to a `web.Stream` while its component is mounted: `price := web.UseStream(Prices, symbol)` has the last event, the error and whether it is connected, and a function after them gets each event. It calls again after a lost connection (ADR-384).
- A guide on the [structure of an app](docs/wiki/App-Structure.md): where the state goes, and how to split a screen that grows (ADR-381). The examples and the apps that `tela new` makes follow it.
- Dev mode warns when Tab reaches an element with neither a role nor a name.
- A click on a notification after its app exited says what to open: `Open: "notes:open?id=3"` in `desktop.Notification` and `NotificationAction` arrives in `desktop.UseLaunch`, with the source `desktop.LaunchNotification`, on Windows, macOS and Linux, and in a browser for a site of `tela build -web -offline`, whose notifications have their buttons too (ADR-442), in the app that the click started or in the one that runs. On Linux the app must be installed, by the deb or the flatpak of `tela package` or by `desktop.RegisterApp`, and the notification have no `OnClose`. Without an `OnClick` it arrives there on every system while the app runs (ADR-400, ADR-432).
- On Windows and macOS, H.264, HEVC and AAC play with the system's decoders, with no import (ADR-415): `.mp4` files with their sound in `video`, and `.m4a` and `.aac` in `audio`. On Windows HEVC needs "HEVC Video Extensions" from the Microsoft Store, and an N edition of Windows its Media Feature Pack; without them `Err` says so.
- On Linux, H.264, HEVC and AAC play with the `ffmpeg` program, 4.4 or later, if it is installed, with no import (ADR-416); the deb of an app that uses `video` or `audio` recommends it. Without it `Err` says to install it, and an app that opens no such file runs nothing.
- Selected text is copied and dragged as HTML too, with its headings, lists, tables, links, code, bold, italics and colors. `h.OnSelectionDragStart` changes what a drag of the selection carries, or cancels it with `e.PreventDefault()` (ADR-433).
- On Linux, what the user selects goes to the primary selection, and a middle click pastes it in a text field, on X11 and on a Wayland compositor that has it. A password never goes there.
- A double click on Windows selects the spaces after the word too, and a right click on a Mac selects the word under it, or the text of its link, before `OnContextMenu`.
- `video.UseMediaSession`: a video in the system's media controls, with the media keys, as a sound has with `audio.UseMediaSession`, and `video.RepeatMode` for its `Repeat`. `examples/player` has both (ADR-408).
- Shuffle and repeat in the system's media controls on Linux, Windows and macOS: `Shuffle` with `OnShuffle` and `Repeat` with `OnRepeat` in `audio.MediaSession`. In `telatest`, `App.SetMediaShuffle` and `App.SetMediaRepeat` (ADR-408).
- `audio.Live` and `video.Live`: a source for a radio, a broadcast or a camera. `Pause` ends its connection, and `Play` opens another and plays what is on now (ADR-408).
- Touch screens on Windows and on Linux, on Wayland and on X11 with XInput 2.2: a finger scrolls, pans and clicks as in a browser, and is a pointer of its own in `OnPointerDown` and the others (ADR-410). It was no input at all on Wayland and a mouse on X11 and Windows.
- A finger selects and edits text, in browsers too: a long press selects a word, two handles move the ends, a tap leaves a handle under the caret, and a menu has Cut, Copy, Paste and Select All (ADR-410).
- On Windows a finger or a pen that focuses a text field opens the touch keyboard, and it closes when the focus leaves (ADR-437).
- A long press of a finger or a pen calls `OnContextMenu`, on an element without `OnLongPress`.
- `audio.WithTags`: `audio.NewEncoder` and `audio.Record` write the title, artist, album, track and cover in the file; a WAV has no place for the cover (ADR-408).

### Breaking

- In `kit`, texts that were a component are strings: `Title` and `Description` of `Card`, `Alert`, `Dialog` and `AlertDialog`, `Cancel` and `Action` of `AlertDialog`, `Title` of `TitleBar` and `Caption` of `Separator` (`Title: "Settings"` in place of `Title: Text("Settings")`). A component goes in the field of the same name and `Content`: `TitleContent`, `DescriptionContent`, `CancelContent`, `ActionContent`, `CaptionContent` (ADR-378). migrate: kit-text-fields
- `audio.UseMediaSession` takes the player as its first argument, `audio.UseMediaSession(player, audio.MediaSession{Title: title})`, and `MediaSession` has no `Player` (ADR-408). migrate: media-session-player

### Changed

- An `Input` or a `Textarea` with `block`, `flex` or `grid` and no width has its own width in a `Div` that is not a flex or grid container, as on a line and in a browser; it filled the `Div`, which `w-full` does. `justify-self-stretch` fills it too, and works on a `Button`.
- Plurals follow CLDR 48, as ICU's: 1,000,000 takes `many` in Spanish, French, Italian, Portuguese and Catalan (a message's `many` case is now used there), also in a compact amount's currency name ("1 M euros" in Spanish, was "1 M euro"), and Icelandic and Macedonian pick ICU's forms. A compact percentage uses the percent unit's pattern ("1,2 t pct." in Danish) (ADR-429).
- An image whose width or height a `min-*` or `max-*` class changes keeps its proportions, as in a browser: a picture wider than its container, which `max-w-full` narrows by default, was drawn at its full height. The paragraph around an inline one has its height too, and a grid no longer stretches an image that has no alignment of its own. The same holds in flex rows and columns, in grids and for absolutely positioned images, with both `max-w-*` and `max-h-*`, and with padding or a border, which are added around the picture's own proportions.
- A `w-full` field or image no longer keeps what is around it wide, as in a browser: a flex item, a grid column or a `w-fit` box that holds one can become narrower than the field's own 200 px or the image's natural width, so forms fit a phone. It holds for a width in percent of `Input`, `Textarea` (not with `field-sizing-content`) and images, and for an image's max width in percent, which is every image's by default; `min-w-*` keeps it wider.
- Lines break where a browser breaks them (Chromium's rules between ASCII characters): not after the slashes of `https://example.com/a/b`, `and/or` or `1/2`, so a URL without `break-words` overflows a narrow box; after the hyphens of a date or a phone number, and before punctuation that follows a space.
- Text that ends in a newline (`whitespace-pre`, `pre-wrap`, `pre-line`) has no empty line at its end, as in a browser; a `Textarea` keeps it.
- The CPU rasterizer draws faster on every system, with the same pixels: rounded clips and shadows cost their edges and not their area, and gradients, blurs, layers and scaled images have tighter loops. In a browser it uses WebAssembly's vector instructions too (ADR-356): `tela build`, `run` and `dev` with `-web` turn them on with Go 1.27, and the page then needs Chrome 91, Firefox 89 or Safari 16.4; `GOEXPERIMENT=nosimd` leaves them out.
- The first frame of a long list takes about 40% less time: repeated texts are shaped once, plain ASCII text takes a shorter path, layout no longer measures sizes that nothing reads, and equal rows share their styles, a fifth less memory allocated.
- `video` plays VP8, VP9 and AV1 too with the platform's decoders, with nothing to import, and a program has Tela's own only as a fallback that it asks for: `-codecs` of `tela build`, `run`, `dev` and `package` (the build tag `telacodecs`) on every system, with no change in the app, or on a desktop the import of `video/codecs`. Where a video has no decoder, its error says what to install or how to add Tela's (ADR-422). The tests and the headless captures of an app that imports `video/codecs` decode with them, whatever the computer has (ADR-426).
- An `Input` that appears with text and takes the focus from `AutoFocus` or `ElementRef.Focus` has the caret at the end of it, as with React in a browser: it was at the start, where that of a `Textarea` stays (ADR-412).
- The focus and the caret of a finger move when it goes up and not when it comes down, so a scroll that begins on a field leaves them where they were. `OnFocus` and `OnBlur` run then (ADR-410).
- A finger that comes down ends the hover of the mouse until the mouse moves.
- `oauth`: a 401 to a request of `Session.Client` is answered with a refreshed token and one retry, when the body can be read again; the redirect of a sign-in is checked against the issuer the server publishes (RFC 9207); and a rotated refresh token that cannot be stored shows in `SignedIn`'s error and `State.Err` (ADR-401).
- A `router.Router` keeps the last 50 entries of its history, as Chromium does; in a browser the browser bounds its own (ADR-401).
- `router`: a path that starts with several slashes keeps one, and a backslash in one is written `%5C`, which `UseParams` gives decoded, so that no link of a page leads to another host.
- Smaller programs, with nothing to do in the app: `examples/login`, with `kit`, goes from 23.0 to 18.2 MB on Linux, from 16.3 to 16.1 on Windows and from 15.7 to 15.4 on macOS. What is new in this version makes the smallest one, `examples/hello`, 0.4 MB bigger on Linux (16.5) and 0.8 on Windows (14.4) and macOS (13.6) (ADR-419).
- The installed fonts are found sooner on Linux: with 741 fonts, a start reads their index in 7 ms where it took 23. The index is a new file, `index_1.fonts`, of 1.4 MB in the cache directory (ADR-419).
- A CJK font such as Noto Sans CJK takes 4 MiB of memory in place of 20, for each file of a weight.
- The first Chinese, Japanese or Korean text of an app finds its font in 3 to 9 ms where it took 47 to 90, with 741 fonts installed.
- A large grid lays out what changed. A new text in a cell of a `kit.Table` of 2000 rows without `RowHeight` took a frame of 49 to 57 ms and takes 1 to 2 ms; if it changes the width of its column, 69 to 92 ms and now about 7.5 ms. The grid keeps about 140 bytes a cell for it, and so does one aligned by baselines, which sized its tracks from every item at each change (1.1 ms with 300, and now 0.2).
- A text, an image or an inline box that changes in a row of a long list, without changing the size of the row, lays out that row alone: 0.06 ms with 3000 rows, where it took over 2 ms.
- A flex row that only becomes wider or narrower, with room for its items, keeps the layout of what is in it: a list whose window is resized, the cells of a column.
- In a long page, a sticky box or a popover that appears or leaves takes 0.04 ms of a frame where it took 5.5 ms (12,000 elements), and a change beside a long selected text 0.08 ms where it took 8 (9,000 paragraphs).
- With a screen reader on, a large screen follows its changes with less work. In one of 10,000 elements, building a component again, a new text in a long list or an `ID` that changes took 3 to 10 ms of a frame and takes under 0.5 ms; a wheel notch in a long list, 22 ms and now under 0.1, and what tells the reader of it 10 to 27 ms and now under 1 (ADR-417).
- With `-tags telagpu`:
  - The window opens as soon as with the CPU rasterizer, which draws until the GPU is ready: 38 ms in place of 172 for `examples/hello` on an RTX 3060 Ti, and in place of 1.6 s the first time an application ran. The compiled shaders are kept in the user's cache folder, under `tela/gpu`.
  - A window that the GPU failed to draw goes back to it after a while, and a GPU that was lost (a driver reset, a sleep) is opened again; before, the CPU rasterizer drew until the app ended.
  - An image larger than the GPU's textures, such as a long screenshot, is drawn by the GPU; before, the CPU rasterizer drew its window.
  - On Wayland, a compositor with explicit synchronization (`wp_linux_drm_syncobj_v1`) says when its GPU has finished with a window's buffer, so that no frame is drawn over one it still reads, as could happen with NVIDIA's driver (ADR-447).
  - Large shadows, images and new text take less of an integrated GPU: on an Intel UHD 630 at 2880x1800, the slowest frame of a command palette that opens goes from 43 ms to 38, and the 95th percentile while typing in it from 22 ms to 17.
- With 10,000 paragraphs selected, a frame that changes 100 texts takes 1 ms and not 17.
- The room of a wide `Action` in a `kit.Alert` comes from the layout, so its first frame has it and it is built once. An alert that made it with a padding (`Class: "pe-36"`) drops it: it moves the action too (ADR-445).
- On the CPU rasterizer, the dialogs of `kit` open and close in half the drawing time: a scrim fades without a layer of the size of the window (ADR-444). A page or a glass pane that fades takes about 40% less, and a scrim that appears over a button whose focus ring goes no longer draws the whole window.

### Fixed

- On Hyprland a window without a frame is resized by its edges, and `h.WindowResize` works, on Wayland: the compositor says that every window is maximized, and Tela believed it. `State().Maximized` is no longer always true there.
- On Hyprland `OnDragEnd` gets the effect of the drop: it was always `DropNone`.
- HTML dropped or pasted from Chromium on X11 is read: it comes in UTF-16.
- The tabs of `kit.Tabs` are buttons, as in shadcn/ui: their labels showed the text cursor and could be selected.
- `aria.UseTabs`: a tab made with a `Button` does not submit the form around it.
- Orca says the error of a field once, and not the tooltip of an icon button that repeats its name.
- DevTools shows the size that the app's window has now, not the one it opened with.
- The hover follows what a layout puts under a mouse that rests, as in Chromium: rows inserted above, a box or a dialog that opens, moves or goes. `hover:`, the enter and leave events and the cursor waited for the mouse to move. So the button that opened a modal dialog or menu is not drawn hovered behind it, which a golden shows. A tooltip, a menu bar's menu or a calendar's range still wait for it, also after a scroll.
- A child in flow with positioned descendants is painted when its parent has more than 64 children: it was missing if no other child of its 64 was in flow.
- macOS: an app that quits while a native context menu is still opening ends; the menu stayed open and held it.
- An app in an AppImage registers its own file, not the folder it was extracted to, in `desktop.RegisterApp`, `Register`, `MakeDefault`, `SetStartAtLogin` and the others that write a command to start it.
- `kit.Markdown` takes a time and makes a number of elements in proportion to the length of the document, whatever is in it: 3 KB of a wide table with short rows made 300,000 cells, 80 KB of `[a](b` or of `> ` took seconds and 20 KB of lists in lists 11 GB, and deep emphasis could end the program. Lists more than 25 deep, quotes more than 50 and tables of more than 1000 columns are shown as text, emphasis within a hundred others is plain, references add at most the length of the document (100 KB for a short one), and a link's destination has 32 parentheses within each other at most and, between `<` and `>`, no other `<`.
- `underline-offset-*` moves the underline: it had no effect except in HTML pages.
- `tela.UseAsync` in a headless render: a function that ended before the render waited for it was left out.
- `aria.UseSlider` and `kit.Slider`: a knob pressed off its center reaches both ends of the track (it stopped at 98 of 100).
- `looks/aqua`: the play button of `kit.Video` has no backdrop blur in Sequoia, which has none anywhere.
- An `Input` or an inline-block of a fixed height alone in a `Div` no longer makes it a few pixels too high, and a line that a `w-full` field breaks has its height.
- Text with a word wider than its box, such as a long URL in a narrow column or a chat bubble with `max-w-*`, has the height of its lines: it was that of the lines at the width of the word, and what followed was drawn over the last ones.
- An image shown smaller than its natural size no longer makes the box around it scroll by its natural size, and the row of a grid is no higher than the images in it.
- A letter that an open menu, a list or a select searches for reaches the elements around it with `DefaultPrevented`, so that an app with keys of one letter can leave it alone.
- A canvas that draws more than about a thousand different texts no longer shapes them all again on every draw.
- The first GPU frame of a long dashed line or curve no longer takes hundreds of milliseconds.
- The buttons of `kit.TitleBar` and `kit.WindowControls` are named in the app's language.
- Layout as browsers do it: auto margins on a box that overflows its container, the width of a box with an aspect ratio when it is absolutely positioned or has wide padding, the content of a `Button` centered in its height, `justify-self` and `justify-items` on the children of a block, and an SVG with only a `viewBox`, which fills the width there is.
- `i18n.Formatter.Label`, and so what `aria` and `kit` say, follows a source set with `tela.SetLabelSource`.
- `UseInterval` and the app's other timers no longer stop while a window is minimized, suspended or hidden just after its scrollbars showed.
- `content-center` and `content-end` place the text of a `Textarea` by its own height, and leave that of an `Input` where a browser does.
- A glass box that appears with a scrim over two things that change in that frame no longer shows wrong pixels in its blur (since ADR-275).
- `audio.Record` returns when its context is done while the user is still asked for the microphone: it writes nothing, and a permission given later does not turn the microphone on.
- `desktop.MakeDefault` with `desktop.Replace()` takes over what another application holds; it failed with `ErrAssociationTaken`.
- `i18n.For("es_MX")` and `i18n.For("es-MX")` are the same `Formatter`, as its documentation says.
- `tela lint` warns of a hook of `video` that is called conditionally.
- `tela version -h` prints its help, and `tela new` names the version that the app requires when its dependencies have to be added by hand. The app that it makes passes `tela check`: its button shows the focus of the keyboard.
- `github.com/kuronosu/tela/looks` and `.../icons/lucide` require a version of Tela that exists.
- Security, `oauth`: `Session.Client` sent the access token to another host when a redirect of the API led there and that host redirected again, within itself. It concerns the apps whose API, or something behind it, redirects to hosts that others control: who controls one could take the token. A chain of redirects that leaves the API's host no longer carries it, not even when it comes back.
- Security, `oauth`: a user who signed out at the moment that the token was being refreshed was signed in again at the next start of the app: the refresh stored its tokens after `SignOut` had deleted them. It concerns whoever shares a computer account, in any app with a refresh token. Now nothing is left, and what the server answers to such a refresh after the sign-out is revoked too.
- A photo of a phone is no longer on its side: `Img`, `bg-[url()]`, `mask-[url()]` and the images of an SVG are turned as the Exif data of a JPEG or a PNG says, as in a browser, and have the size of the turned image. What an app decodes itself stays as it is (ADR-423).
- A video of a phone is no longer on its side, whatever decodes it: it is turned as its MP4 or Matroska file says. `VideoWidth` and `VideoHeight` are those of the turned picture (ADR-423).
- `oauth`: the window no longer stops when a component with `UseSession` goes while the system asks the user to unlock the stored tokens.
- The update banner of the guide and of `update.UseUpdate`'s doc panicked until there was an update: it read the version inside an `If`. Who copied it should copy it again.
- A `VirtualList` whose items are added or removed out of view scrolls to them: it kept the height it had while the items on screen were the same.
- `tela dev`: `R` (reload without state) during a reload is not forgotten when a save follows before that reload ends.
- `tela dev`: a notification that the new build shows with other buttons appears with them; the one on screen kept its own.
- `tela mcp --attach`'s `test` writes actions on other windows (those of one title too), replays a resize and dark mode, and leaves an action that failed part-way as a comment instead of refusing; acting on a text merged from several acts on the one named.
- `tela mcp`'s `test` writes a test that compiles and runs after a locale alone, a wait with a fraction of a millisecond, an error or a text with any characters, and a name that ends in a system (`two windows` was a file for Windows only, reported as passing).
- `tela mcp --attach` no longer waits 5 s after each action on an app that draws without end (a spinner, a video) with nothing else pending.
- `tela mcp` no longer waits out its timeout for a miss in an app that loops on `Texture.NextFrame`: `App.Pending` names such a `UseGo` goroutine once, as `PendingNextFrame`.
- An app with a text that is not valid UTF-8, such as the name of a file, no longer ends with a panic when a screen reader runs; the same for a placeholder, a link, `AriaValueText` and `AriaKeyShortcuts`. A NUL in one of them no longer leaves the element without a name on Linux. A NUL in the title of a window no longer ends the app on Wayland.
- A screen reader is told what a window or a scroll container that changes size shows or hides, and what is scrolled out of a container no longer counts as on screen inside the window.
- A screen reader's click or other action on what was hidden, made inert or covered by a modal dialog in the meantime does nothing.
- On Windows a notification with a very long title or text keeps its buttons and its link: the text ends a little after the lines that Windows shows, and the toast stays under the size it takes.
- On Windows the frame meter and the profiler time with `QueryPerformanceCounter`: fast phases showed 0 ms.
- Selecting text does more of what a browser does:
  - `select-none`, `select-text` and `selection:` work on a span inside a paragraph, and an image in a selection is tinted.
  - What is behind a selection shows through it, as over a colored background.
  - In a `relative` span that is moved, the highlight is over its background and a click puts the caret where the text is painted.
  - The rows of a `VirtualList` that a selection covers stay mounted, up to 256, so scrolling no longer clears it.
- An `Input` or a `Textarea` without the focus stays where it is scrolled when the app sets its value or its selection, as in a browser: it went to its caret, mostly at the end.
- A line-through is as thick as a browser's and on whole pixels, so it is sharp. `decoration-from-font` gives a line the thickness of the font: it did nothing.
- `space-x-*` between the inline elements of a paragraph is a margin, as in Tailwind: the negative ones work, it goes on the side where an element with `Dir` ends, elements without a space between them no longer break apart, and it works in a span too. `space-y-*` puts space under buttons, inputs, images and `inline-block` elements too. A class or a last child that changes the space of what was there is applied.
- An `absolute` element in a `Button`, or in any `inline-block`, of a `relative` element or `Span` is placed in it, as in a browser: it had no size. A paragraph that clips what overflows it clips such elements too. One in a `Span` follows a change of the span's padding.
- An element that starts to clip (`overflow-hidden`, `overflow-clip`) in a page that scrolls cuts its `relative` children, their shadows and the outlines in it at once.
- A clip that comes or goes around a `blur-*` or a `drop-shadow-*` leaves nothing of it behind.
- A `Textarea` whose `Rows` change takes its new height.
- An element that goes from `contents` to a block of its own, without the children it had, no longer keeps their height.
- A click on a `relative` span that stands outside its paragraph is no longer lost after some layouts.
- A box that is left 0 pixels wide no longer keeps the background of the `Span` that was in it.
- A frame that scrolls and clips something, or scrolls a layer with a field that stays in place, draws all that changed.
- What changes behind an opaque panel on a `backdrop-blur-*` overlay changes in the blur around the panel.
- An element that goes in or out of a group (the one of a `z-*`, an `opacity-*` or a filter), and one with a `backdrop-*` in a blurred element or in one that is clipped, is drawn whole after a change: a part of it could stay as it was.
- `divide-*` draws no line after text that is beside elements, only after elements, as in Tailwind.
- An `absolute` element without insets follows a change of its display between block and inline, and is no longer placed at a later text when a `Span` without content is before it.
- `ElementRef.Bounds` of an element that was shown and is hidden is zero, as it says.
- A `Portal` is no child of the element it is written in for `space-*`, `divide-*`, `first:`, `last:` and the like: a dialog that opened after a button moved it.
- `hyphens-auto`: a word that spans split breaks as in a browser, each part in its own language and never between two parts, and the hyphen is selected with the letter before it. A word breaks inside a ligature too, also at a soft hyphen: `of-fice` in Source Serif 4, where ffi is one glyph (ADR-448).
- Two elements with `Dir` side by side and nothing between them are in the order of the text around them.
- Installed fonts: a variable font counts with every weight that it has, so it is no longer passed over, or drawn emboldened, for a family with a file of that weight. Text whose language is Chinese, Japanese or Korean is in a font of that region, also when it has some characters that only another one has; in another language, so are Japanese with kana and Korean (ADR-448).
- An emoji in italic text is slanted, as in a browser.
- The language of an `i18n.Provider` above a `Window` reaches that window: its CJK font, glyph forms and hyphenation.
- `i18n.Currency` writes the symbol and the name of the currencies that ended, such as BGN, HRK or DEM ("5,00 лв." in Bulgarian): it wrote their code.
- `kit.Textarea{Rows: n}` is n lines tall and scrolls, as its documentation says; `Rows` did nothing. Leave `Rows` out for a field that grows with its text.
- Accessibility of `kit`, as `tela verify` measures it: the text of `Alert`'s Success, Warning and Info and of `Badge`'s Warning reaches 4.5:1 on its tint; a `Tabs` panel shows the focus; the dots of the macOS title bar take the pointer in 24x24 px each and look the same.
- Screen readers (ADR-387): a slider moves without taking the focus, also one that cannot have it; what is leaving a `Presence` can no longer be pressed; a region that appears with `h.AriaBusy(true)` no longer announces the text it came with; a name taken from a text that is leaving follows it.
- Screen readers get the place of a text that was not on the screen yet as it will be (one in the center was given at the left), and of what moves on its line; whether what is in a `Portal` of a disabled element can take the focus; the name of a field in a `Portal` inside a `Label` when the label changes; and the new names when labels change places.
- The items of a tree without groups are counted by `aria-level` ("2 of 5"), as in Chromium.
- `target-size` (`tela check`, `ExpectAccessible`) measures a small target with the parts inside it that reach out of its box, such as an empty `absolute -inset-2` child; `color-contrast` leaves out transparent text, such as the label of a loading `Button`.
- `target-overlap` (`tela check`, `ExpectAccessible`) no longer reports a target that is clipped away or scrolled out of its container.
- `telatest`: `Press` works with a shortcut that closes or hides the window.
- The GNOME title bar of `kit`, and the toolbar of `looks/adwaita`, grow with large text: their buttons no longer stand out of it.
- On macOS an app has the user's language: the preferred languages of the system settings, for `i18n`, Tela's own texts and the fonts of a language, also in an app opened from the Finder, which followed none. `LC_ALL` and `LC_MESSAGES` still override it; `LANG`, which Terminal sets by itself, no longer does.
- A `fixed` box inside an `absolute` one is in its place, at its size, from the first frame, also when the `absolute` one belongs to a box further up than its parent.
- A long word in a box that scrolls no longer widens the grid column or the row around it past the box's `max-w-*`, and in a grid such a box counts with its padding. A `h-*` or `w-*` over the item's `max-h-*` or `max-w-*` no longer makes its row or column larger than the item.
- `aspect-*` in a `Grid`: a square with text in a narrow column no longer makes its row and its column as large as its text on one line, and with `justify-items-start` it has the width that the height of its row gives. A grid that has an `aspect-*` itself fits its `1fr` rows in that height. A large grid with images lays out only what changed.
- `justify-self-*` and `self-*` place an `absolute` or `fixed` box, as in a browser: `absolute inset-0 justify-self-center self-center` centers it at the size of its content, where it filled the space and stayed at the top left, and in a block without insets they align it where it would be in flow.
- An `Img` of an SVG with only a `viewBox` in a `Row` or a box that fits its content has the size of a browser's: with `min-w-0` it leaves the others their room and shrinks from the width there is, its padding keeps its proportions, and it adds no width of its own to the box around it.
- A `relative` or `sticky` `Span` is drawn, and takes the pointer, over the blocks after its paragraph and among the other positioned boxes by its `z-index`, as in Chromium: it was under any later box. It is so in print and PDF too, except in an `absolute` box. Its `top-1/2` and other vertical insets in percent work inside a box with a height.
- The `opacity`, the filters, the backdrop filters and the `mix-blend-*` of a `Span`, or of another inline element, are drawn, over all its lines and with what is in it, and `transition-opacity` and `animate-pulse` work on it: they did nothing.
- Text with an `inline-block`, a button, a field or an image whose padding, margin or width is in percent has the height of its lines: they were counted as if the text were only as wide as its content, so what comes after covered it (`py-[10%]`) or an empty line was left (`mr-[10%]`).
- An item of a `Row` with horizontal padding in percent has room for it: its text was wrapped into the width without the padding.
- An `inline-block` in the text of a box with a height takes its percentage height (`h-1/2`), and an `absolute` element after a last line break in text is under the last line, not at its end.
- A `Span`, or another inline element, whose content starts to hold a block shows it, and goes back to its line of text when it holds none. The block did not appear, and later the element stayed on a line of its own, until something else built its parent again.
- A box with text, buttons and blocks that becomes a `flex` or `grid` container takes the buttons as items only: its text kept them too, so they were drawn twice.
- Text beside an `inline-block` moves when only the baseline of what is in it changes, also inside a box of a fixed size that clips, and a paragraph has its height when its text and that of the boxes on its lines change at once. One whose text is all in a flex or grid box sits on its baseline.
- A `Span` that takes a shadow, an outline or a `relative` offset while its line is out of view is drawn where those reach into view.
- A negative `outline-offset` past half of its box leaves a small outline in the middle, as in a browser, in place of one that grows out of the box.
- A menu, or any floating element, limited to the room there is ends at the window's edge at a scale such as 150%: it could end a pixel past it.
- A submenu of `kit` wider than the window, by its `ContentClass`, takes the window's width in place of going past its edge.
- `starting:` applies, and `animate-*` starts again, when a `hidden` ancestor is shown, in the frame that shows it. A class that changes with it starts no transition, and a finished `animate-*` also runs again when its own `hidden` ends.
- Margins of a box sized by its content count once, as in a browser. With content that wraps, a `Row`, `Column` or `Grid` with `mx-*` that is `w-fit`, `inline-*`, a `justify-items-start` item or `absolute` and `w-fit` between insets was too narrow by its margins, and a `Div` with `mx-*` in an `items-start` column, or `absolute` with one inset, was too wide by them. A column item with `mx-*` and `max-w-*` was too tall, and a grid row too short for the text of an item with a margin in percent. A layout that made up for it with a wider box can drop that.
- A wrapping `Column` whose height is its content's does not wrap at the height of its container, only at its own `max-h-*`, and a `flex-wrap` box as wide or as tall as its items no longer puts the last one on a new line by a rounding error. A `Column` with `max-w-*` sized by its content has the height of its text at that width.
- A `w-fit` or `w-min` text is as wide as the `w-min` and `w-max` boxes in it are: it counted them as if they had neither class.
- A button, an image or an `inline-block` in a text with a negative margin larger than itself pulls what follows it, as in a browser (`w-5 -ml-10`): the part of the margin that passed its size was dropped. Text pulled out of its paragraph by a margin is no longer missing in a scroll container.
- The padding and margins in percent of a `Span` (`px-[10%]`), or of another inline element, are of the width of its paragraph, as in a browser: they counted as 0.
- A flex box, also an `inline-flex` one, is never narrower or lower than its padding and border, and the length of a `calc()` padding or margin (`px-[calc(10%+5px)]`) counts in the width of what is as wide as its content. A `calc()` padding below 0 is 0.
- A `flex-wrap` box with padding or a border that is as wide as its content (`w-fit`, `inline-flex`, `self-*`) takes the width there is once its items wrap, as in a browser: it was narrower by its padding. Its items wrap within its `max-w-*` less its padding too.
- A box as tall as its content with a `min-h-*` no longer gives that height to children in percent (`h-full`, `h-1/2`, `top-1/2`) when it is `absolute` or an item of a `Grid` or a `Row`, as in a browser. `h-fit` with `aspect-*` has the height of the ratio, and an `absolute` `h-fit` box its content's width.
- In a `Grid` with rows in percent whose height is a `min-h-*` or a `max-h-*`, images and `aspect-*` boxes with a height in percent have that of their row.
- A `flex-wrap` row sized by its content takes the width of its items' content, not of their `basis-*`, as in a browser: `w-min` is as wide as the widest item, and items wider than the row shrink to it before they wrap.
- The columns of a `w-min` `Grid` can be narrower than an item with a `min-w-*`, such as `min-w-0`, as in a browser. So can those of `fit-content()` in any grid, which are no wider than their limit.
- An `absolute` box sized by its content is as tall as its content at the width it takes, as in a browser. With children in percent (`w-1/2`, `p-[10%]`), its height was that of the content before the percentages had a width.
- On Linux an app that starts hidden gets `Launch.AtStart` for the link or file that D-Bus started it to open.
- `tela mcp`, and `tela dev` where it polls, see a write that keeps a file's size and puts back its modification time.
- On Linux a window resized from its own edges or from `h.WindowResize` stops while its handles can still be grabbed, as on Windows and macOS; a card in a wide transparent margin could shrink past them.
- A button, a link or another control painted over the band of an `h.WindowResize`, or over an `h.WindowDrag`, that it is not in takes the press, as one in an `h.Portal` did: it resized or moved the window. `h.WindowNoDrag` does the same for any other element.
- A program that an AppImage app started, such as the browser of a link, no longer keeps the version it came from in the cache.
- `tela update manifest` keeps the fields of a manifest that it does not know, but those of an artifact whose file changed.
- `update`: a Windows zip install whose update or rollback was killed halfway, which kept files of two versions, is put back by the next start of the app or the next `Apply`; the folder has a program to start at every moment, but on a volume without hard links (FAT) between two renames.
- `update.Check` removes the downloads of other releases that were never applied, a day after them; they stayed in the cache.
- A drag that rests near the edge of a list, which scrolls it, goes over the rows that come under it: they get `OnDragEnter`, `OnDragOver` and `OnDragLeave`, the cursor says whether they take it, and a field shows its drop caret, without moving the pointer. Over an `Input` with long text near the edge of a list, the list scrolls too.
- An `Input` narrower than its default width no longer makes the box around it scroll sideways.
- SVG: the geometry properties of CSS (`r`, `width`, `d`, ...) beat the attributes, as in browsers; `calc()`, `min()`, `max()` and `clamp()` are read in every length, attributes included; CSS transforms take `em`, `rem`, `calc()` and 3D functions, of which the flat part is drawn, and the properties `translate`, `rotate` and `scale`; the root's `background` and the `mask` of an element are drawn as in browsers, with layers of linear, radial, conic and repeating gradients and of images (position, size, repetition, boxes, `mask-composite`, `mask-mode`); CSS transforms apply to gradients and patterns too; the text of an SVG image shows inside masks, patterns and filters; an entity may hold other entities, within the limits against hostile files; and sibling selectors no longer end in `ErrTooComplex` with thousands of siblings.
- Printing, as Chromium does it: shadows, outlines and filters cross the end of a page once instead of showing again at the top of the next; absolute boxes in a box split across pages are placed in its fragments, or beside their `relative` `Span`, with the opacity and the `z-index` they have there, and their text is not cut; a forced break in an item of a row fills the page, with every line; the background goes on beside a repeated table header; and the parts of a page meet without a light line at any resolution (in a PDF, those of opaque boxes, where no shadow or long line crosses). An absolute box that sticks out of its container no longer ends the page earlier: the pages cut it. Text or a shadow that goes past an item of a row is whole on every page, and a stretched item is no taller after a break than what is left of its row (ADR-440).
- The menus that Tela draws underline their access keys always when Windows is set to, as its native menus do, and a menu opened by a long press no longer shows them.
- A `kit.Input` with an icon button as its `EndContent` no longer builds twice when it mounts.
- The scrollbars of a `kit.Table` are over its sticky header and columns, which hid them, and what scrolls under a sticky cell does not show through it in a footer under the pointer. In `looks` too, where the sticky cells have the colors of their row.
- Dev mode warns about a `tela.Preview` below the root with a `Theme` or a `ColorScheme`, which it ignores.
- With a layout that has Home on the A key, as Neo's fourth layer, Ctrl+Home outside a text field, and Command+Home on a Mac, no longer select all the text.
- Chained Ogg: `Player.Tags`, `Decoder.Tags` and the media session follow the song that is heard, such as those of a network radio, and files joined into one, whose streams have the same serial, play whole.
- macOS: the position of a sound holds when it pauses. It could go on for as long as the latency.
- `go test -race` reports no race when a sound from `audio.Stream` is closed while it connects.
- The system's media controls stop counting the time while a player waits for data, and the play/pause key pauses it then.
- A damaged MP3 whose tag counts more frames than are left has its right `Duration` once it plays, or seeks, past the damage, and not only at its end.
- `audio.UseDevices` lists the devices on Linux also when the sound server starts, or comes back, after the component mounted.
- Videos and MP4 sound: a file with several edits, or whose codec or its configuration changes midway, plays whole; seeks in a fragmented MP4 read only the fragments around the place when it has an index; its `Duration` is known without one; and the sound of a file no longer reads its picture too. From a `Stream`, a video or an `.m4a` whose index is at its end plays too, once it is whole (up to 64 MB).
- A Matroska or WebM file goes on at its next cluster after damage, and one without a duration, such as a live recording, tells it.
- `visible` and `invisible` on a `Span` inside a text follow CSS: a visible one in an invisible paragraph shows and takes the pointer, and an invisible one hides its text and underline too, not only its background.
- A background or a mask of more than 4096 tiles is painted whole (a page of 8 px dots stopped partway), at a cost that does not grow with their number.
- The examples, of which `dashboard`, `notes` and `settings` are templates of `tela new` too:
  - No text is cut in a narrow window, of 360 px, in `settings`, `chat`, `dashboard`, `notes`, `texture` and `kit`, nor with large text in `hello`, `login`, `settings`, `dashboard` and `notes`: their panes stack, their rows wrap or the screen scrolls.
  - Text reaches 4.5:1 in `hello`, in the light scheme of `notes` and in the dark one of `settings`.
  - `notes`: the note rows and the theme choices show the focus ring, the view toggle has a name, and Ctrl+W closes a window as Preferences lists. With Caps Lock on, Ctrl+D no longer deletes the open note, as only Ctrl+Shift+D should. The keyring is read at the start only after a sign-in, so a locked one no longer prompts a user who never signed in.
  - `dashboard`: deleting a task frees its place, so the board no longer says that it is full after twelve new ones, and a new task for a full column says so and is no longer announced as created.
  - `kit`, the gallery: choosing Español or العربية translates the header, the sidebar, the titles, notes and stages of all pages, and Arabic reads right to left; only some stages did.
- Documentation checked against the code: the README, the guides, `docs/llms.txt` and its recipes, the help of the `tela` command and the doc comments. Four samples of the Hooks guide panicked as they were written, and one of the Testing guide did not compile.
- On X11 the cursors are those of the user's cursor theme, in color, animated and at their size, and change with it. They were the black ones of the X server.
- On a Wayland compositor without the cursor shape protocol, such as GNOME before 48 (Ubuntu 24.04), the cursor changes and hides: it comes from the user's cursor theme.

## [0.14.16] - 2026-12-22

A smaller download (ADR-346 to ADR-349). v0.14.14 and v0.14.15 were never published: this version carries their changes.

### Changed

- Goldens are written as PNGs flushed after every row (ADR-346): the same pixels, readable by any decoder, so that git stores a changed golden as a short delta, and `TELA_UPDATE=1` leaves a golden whose pixels did not change as it is. A golden an older version wrote stays as it is until its pixels change.
- `go get` no longer downloads Tela's test data and the images of its documentation: they are left out of the module zip, which was 113 MB in v0.14.13 (ADR-348). Tela's own tests need a clone of the repository; `docs/llms.txt` is still in the module.
- The repository's history was rewritten without old goldens, so a clone weighs 117 MiB: clone it again. The tags up to v0.14.15 moved to `refs/archive/tags/`; the published versions still download through the Go proxy, not with `GOPROXY=direct` (ADR-349).

## [0.14.15] - 2026-12-20

Phase 34: Video (ADR-341 to ADR-345).

### Added

- `Texture.SubmitYUV` shows a video decoder's frame as it comes, in Y'CbCr planes (`tela.YUVFrame`: 4:2:0, 4:2:2, 4:4:0, 4:4:4 or mono, 8 to 12 bits, BT.601, BT.709 or BT.2020, limited or full range), converted to RGB where it is drawn, the same on every machine: in the GPU's shader, or by the CPU rasterizer on every core; `telatest`'s `App.SubmitTextureYUV` submits one (ADR-342).
- Package `video` (ADR-341): `UsePlayer` plays VP8, VP9 and AV1 in WebM, Matroska, MP4 and IVF, with their Opus or Vorbis sound, with the names and rules of HTML's video element and those of `audio.UsePlayer` (`VideoWidth` and `VideoHeight` besides), and `Player.View` shows its frames. The sound is the clock: each frame is shown when the speaker plays its time, late ones are dropped, a seek shows the exact frame also while paused, loops have no gap, and a paused video runs nothing. A video without sound, or without a device, plays on the computer's clock; H.264 and codecs that the app did not import say so in `Err`.
- `kit.Video`, a player with controls over a `*video.Player` (it takes a `kit.VideoPlayer`, which a `*video.Player` is, so that an app that uses kit but shows no video does not link the decoders): the picture, a big play button, a seek bar and a time that follow the player without building a component on a tick, volume and mute, the window's fullscreen, a buffering indicator, an error panel with "Try again", a bar that hides after 2.5 seconds while it plays (`motion-reduce` aware), a web player's keys (Space/K, arrows, J/L, M, F, Home/End), and the seek bar's `aria-valuetext` in words. The gallery has its page (`examples/kit`).
- `examples/player` plays video too: one clip of its own (`clips/golden-hour.webm`, made by `gen/video.sh` from ffmpeg's synthetic sources) and the video files that are opened or dropped show their picture with `kit.Video`'s controls; the system's media controls stay the music's, because `audio.UseMediaSession` takes an `*audio.Player`.
- `telatest`: a video that plays is named by `PendingVideo`.
- `Texture.Import` takes a `tela.D3DTexture` on Windows: the NT handle of a Direct3D 11 texture or a Direct3D 12 resource (B8G8R8A8 or R8G8B8A8, UNORM or sRGB) of the adapter of `Texture.Device().LUID`, which the GPU samples where it lies, without a copy (sRGB ones are copied once per frame on the GPU), waiting for its keyed mutex or for the frame's `Fence`. It needs `-tags telagpu` and a Vulkan device with `VK_KHR_external_memory_win32`; elsewhere `Import` returns `ErrTextureUnsupported` (ADR-345).

### Changed

- X11 windows are paced at the refresh rate of the monitor they are on, as `FrameEvent.Refresh` reports it, and not at 60 Hz (ADR-343); a 144 Hz monitor gets 144 frames a second. A frame that the timer wakes late no longer delays the next: the interval counts from its deadline.

## [0.14.14] - 2026-12-19

Phase 33: Audio (ADR-338 to ADR-340).

### Added

- Package `audio` (ADR-338, ADR-339): `UsePlayer` plays WAV, FLAC, MP3, Ogg Vorbis and Ogg Opus from files, memory or a network stream, with the names and rules of HTML's audio element and its state in Values, so a seek bar moves without building anything. Pausing, seeking and changing the volume make no click, loops have no gap, and a paused player costs nothing. `Autoplay(true)` plays a source as soon as it loads, and an app that quits fades its sound out. It plays on PipeWire and PulseAudio, WASAPI and CoreAudio.
- `audio.OpenOutput` and `OpenInput` play and capture samples with a function, `Record` writes the microphone to a WAV or FLAC file, `Open`, `NewDecoder` and `NewEncoder` read and write files, and `Devices` and `UseDevices` list the speakers and microphones.
- `telatest`: each app has its own fake speaker and microphone on its clock (`App.Audio`, `WithAudioDevices`), and a player that plays is named by `PendingSound`.
- `audio.UseMediaSession` shows what a player plays in the system's media controls (MPRIS, the System Media Transport Controls, Now Playing) and answers the media keys: play, pause, stop, seeks, next and previous, volume and raising the window. The system gets state, position and duration at changes only, so it costs nothing while the sound plays (ADR-340).
- `telatest`: `App.MediaSession`, `SendMediaAction`, `SeekMedia` and `SetMediaVolume` read the media session and use the media keys, and `Unsupported(telatest.MediaSessions)` plays a system without sessions.
- `examples/player` plays real sound: six original pieces in Opus, Ogg Vorbis, MP3 and FLAC (composed by `examples/player/gen`), the user's files from an "Open files" button or dropped on the window, the volume and mute of the player, and the media keys.

### Fixed

- `tela dev` and `tela mcp` no longer rebuild when a directory inside `testdata` goes away, unless it held a package or an embedded file of the app: on macOS, running the module's tests beside them could start a rebuild for every temporary directory.

## [0.14.13] - 2026-12-16

Phase 32: SVG and PDF (ADR-321 to ADR-337).

### Added

- Printing and PDF: `tela.Paginate` lays a component out on pages and `tela.ExportPDF` writes it as a PDF with vectors and selectable text. `PDFOptions` has Puppeteer's names (`Format`, `Margin`, `Scale`, `Landscape`, `Header` and `Footer` with the page number and count); pages print light unless `ColorScheme` says otherwise. `tela.Document` gives the pages as pixels too (ADR-324, ADR-328, ADR-330).
- `desktop.Print` shows the OS's print dialog for a document: the portal on Linux, `PrintDlgEx` on Windows, `NSPrintOperation` on macOS (ADR-327; platform contract v19, remote protocol 21).
- `tela.Snapshot(ref)` prints what a window shows now: its state, field values, scroll offsets and open popovers, without running its components again (ADR-330).
- The `print:` variant, `break-before-*`, `break-after-*` and `break-inside-*`, and `table-header-group` and `table-footer-group`, whose rows repeat on every page (kit's `Table` uses them). The items of a row break across pages each on its own, as in Chromium (ADR-334).
- SVG: text with everything resvg draws (`tspan`, `textPath`, vertical writing, decorations, `textLength`), every filter primitive, images, patterns, markers, `paint-order`, `transform-origin` and CSS transforms, `transform-box`, full selectors, `mask-mode`, `pathLength` and blend modes. 1,780 of resvg's 1,850 test cases pass; most of the others follow Chromium instead (ADR-321, ADR-322, ADR-323, ADR-329, ADR-332).
- `telatest`: `App.Document`, `PDF`, `Pages` and `GoldenPages`; `PrintDialogs`, `AnswerPrintDialog` and `PrintDialogPage`; the `Printing` service.
- `tela snapshot --pdf out.pdf` writes a screen as a PDF.
- `examples/notes` prints a note and exports it as PDF.

### Changed

- An inline element with `Dir` isolates its text from the text around it, as HTML's `dir` does: a name in another direction no longer reorders its neighbors (ADR-332).
- Outlines are painted after the content of the box that holds them, as Chromium does: a later block no longer covers a focus ring (ADR-335).
- With `-tags telagpu`, paths, strokes, dashes and borders are drawn by the GPU from their edges instead of being rasterized on the CPU and uploaded: a moving canvas at 2400x1900 went from 9–16 ms a frame to 1–3 (ADR-326, ADR-333).
- An SVG document's limits count what drawing it takes, each use of a mask, marker or image included: a small file that asks for minutes or gigabytes is refused as too complex. Filters past the limit are left out, and the element is still drawn (ADR-095).
- The binary of every app grows by about 1.1 MB, most of it SVG text and filters (ADR-336).

### Fixed

- Where contours of one path overlap (strokes that cross themselves, variable fonts' glyphs), edges have the coverage of their union, as Chromium, instead of being too dark or leaving a gap. Strokes cost the CPU rasterizer about 7% more, and dense chart lines up to 5 times as much (ADR-325, ADR-337).
- A mask holding a backdrop filter, or a filter with a huge blur, no longer allocates a surface far beyond the window, which could exhaust the memory.
- A canvas's huge `ClearRect` under a turned, uneven transform clears to the pixel.

## [0.14.12] - 2026-11-24

Phase 31: Canvas (ADR-319, ADR-320).

### Added

- `h.Canvas(draw func(c *tela.Canvas), props...)` and `tela.Canvas`: an element that a Go function draws with the 2D context of a browser's canvas, with its method names over `float64` and its properties as fields: paths (curves, `RoundRect`, `Ellipse`, `Path2D` and `tela.ParsePath` for SVG path data, `Path2D.Contains` for hit testing), `Fill`, `Stroke` and `Clip` with `FillRule`, line dashes, linear, radial and conic gradients, patterns, `DrawImage`, text with `MeasureText`, shadows and the 26 composite operations (`CompositeDestinationOut` erases). The drawing is vectors, sharp at any scale, and its initial fill, stroke and font are the element's (`fill-*`, `stroke-*`, `text-*`, `font-*`; `c.Color` reads the theme). The function runs when something it draws with changes: a build, a size, scale, style, theme or scheme, a `tela.Value` it read, or `c.RequestFrame()`; an app whose canvas does not move asks for no frames. In its handlers `LocalX` and `LocalY` are in the coordinates it draws in (ADR-319).
- `telatest`: `PendingCanvas` names a canvas that asks for a frame in every draw; settling does not wait for it, `Advance` moves it and `ExpectIdle` fails until it rests. `tela mcp` and the idle budgets treat it, and a texture's `NextFrame` loop, as quiet work.
- `examples/canvas`: a chart with a cursor and a spring, a particle field that sleeps when paused and a sketch pad with an eraser and undo, in light and dark. The wiki page Canvas and the recipe `llms/canvas.md` explain it.

### Changed

- `transition` and `transition-colors` animate `fill` and `stroke`, and `transition-all` animates `stroke-width`, as Tailwind 4.3 does, so an icon, an SVG image or a canvas fades between the paints of `hover:stroke-red-500`.
- `h` has a new name, `Canvas`: a package that dot-imports `h` and declares its own `Canvas` stops compiling ("Canvas already declared through dot-import"). Rename yours, as `examples/kit` did (its `Canvas` is `Stage`).

### Fixed

- The children of an element were not restyled when only the fill, the stroke or the stroke width they inherit changed on an ancestor; icons inside a button that gains `hover:stroke-red-500` now follow it.

## [0.14.11] - 2026-11-24

Phase 30: External textures (ADR-315 to ADR-318).

### Added

- External textures: `tela.UseTexture` and `h.Texture` show content the application renders itself, pushed from any goroutine as pixels (`SubmitImage`) or imported memory (`Import` once, `Submit` with a `Fence` and a `Release`); the latest finished frame wins, `Release` runs exactly once, `NextFrame` paces a renderer at the window's rate and drops nothing, `OnResize` gives its size in device pixels (ADR-315).
- `Texture.Import` takes `tela.Dmabuf` on Linux, drawn by Tela's GPU (`-tags telagpu`) without a copy through the CPU, also from another GPU, and copied without one (ADR-316), and `tela.IOSurface` on macOS ('BGRA' and 'RGBA', copied). `Texture.Device` names the GPU that draws the windows and the formats it imports; `tela.SyncFile` is a `Fence`.
- `FrameTime.Refresh`: the refresh interval of the window's display (ADR-317; platform contract v18, remote protocol 20).
- `telatest`: `App.Texture`, `SubmitTexture`, `TextureSize`, `TextureStats`, `StepTexture`, `ExpectReleases`, `WithTextureDevice`, `FakeTextureDevice`, `FakeTextureBuffer`, `FakeFence`, `PendingNextFrame` and `PendingFence` (ADR-318).
- `examples/texture`: three animated scenes the application draws with its own Vulkan renderer (no cgo), or in software without a GPU.

### Changed

- A stream of pixels takes one GPU texture instead of one per frame: 1280x720 frames went from 2.6 to 0.7 ms on an RTX 3060 Ti and from 214 to 3.5 MiB (ADR-316).

### Fixed

- An image drawn pixel for pixel at a fractional scale reproduces its pixels exactly.
- The GPU backend destroyed images the GPU might still read after a wait that timed out.

## [0.14.10] - 2026-11-23

Phase 29: Dev loop and testing (ADR-304 to ADR-314). Released as a patch with the owner's leave: three small breaks of `telatest` and `tela mcp`, listed under Breaking.

### Breaking

- `telatest.ClickOption` and `telatest.DragOption` are interfaces, so one `Modifiers` serves clicks and drags (ADR-307). migrate: none -- only code that declared its own func-typed options breaks, and it has no mechanical rewrite
- `telatest.App.Pending` returns `[]telatest.Pending`, each with a kind, so callers no longer match its text (ADR-308). migrate: none -- a result type change; `Pending.String()` gives the old line
- `tela mcp`'s `open` no longer takes `dark`: use `prefer {"dark": true}` (ADR-308). migrate: none -- an MCP tool argument, not Go code; the server's error names `prefer`

### Added

- `tela lsp`: a quick fix replaces an unknown class with the suggestion; class strings held in constants (`const card = "..."; Class(card)`) and the aliases and theme colors declared in other packages of the module are seen; hover shows the CSS of every utility (`mask-*`, `bg-conic-*` and the rest).
- `telatest.Modifiers("Shift", "ControlOrMeta", …)` holds modifiers during `Click`, `ClickAt`, `DoubleClick` and drags, like Playwright's `click({modifiers})`; `telatest.HasRange(now, min, max)`; `TrayIcon.Template`; `telatest.StartLaunch(desktop.Launch{…, AtLogin})`; `App.AskForFileDefaults` and `App.DefaultsAsked` play Windows' `DefaultAsked` (ADR-307).
- `App.Pending` and `ExpectIdle` name `UseAsync` runs in flight.
- `tela dev` keeps the state kit's components and aria's hooks hold themselves (an uncontrolled radio group, tab, toggle group, select, slider, color picker, calendar date and month, menu checkboxes, a list's selection and focused item, an open context menu's place, an `aria.Selection` in your own state), the state of a component whose function or type you rename, and an IME composition in progress; `tela dev -v` lists every hook slot a reload could not keep, with the reason (ADR-309).
- `tela devtools`: the tree updates incrementally (tools protocol 2: `elements` with a version, `inspect` with a depth), a resizable details pane, copy as JSON, source location or aria line, the Accessibility panel highlights in the app, and a scheme toggle; dark when the system states no preference (ADR-304).
- `telatest`: `App.ExpectAccessible` and `App.Audit` with axe-like rules by ID, plus six rules about what is on screen: `color-contrast`, `click-events-have-key-events`, `text-clipped`, `text-overlap`, `target-overlap`, `focus-visible` (ADR-306, ADR-312).
- `tela check` and `tela verify`: report cut-off or overlapping text, low contrast, small targets and focus problems on a package's screens, in light and dark, at several widths, with large text, in RTL and in another language; `-json`, exit status 1 on findings; `tela mcp` tools `check` and `verify` (ADR-312).
- `tela dev --debug`: builds keep DWARF without optimizations or inlining, and each build prints `dlv attach <pid>` (ADR-310).
- `telatest.App.NodeOf` and `App.TestIDOf`; `tela snapshot --film SPAN --click LOC|--hover LOC|--press KEY` films the motion an action starts; `tela mcp`'s acting tools end with the frames they caused, `state` takes any element, `film` and `test` work under `--attach`, and recorded tests use `ByTestID`, the locale and the direction (ADR-308).
- Platform contract v17: `SystemSettings.LightMode` tells "light" from "no preference"; remote protocol 18.
- `tela lint`: the `migrate` rule rewrites, with `-fix`, the spellings a release removed (`desktop.Launch.Forwarded`, `telatest.App.Move`); a package that no longer type-checks is still checked for it, and `-fix` goes on to the other rules once it compiles (ADR-305).

### Fixed

- `tela dev`: an IME composition that goes on across a reload keeps its candidate window in place when the new build takes over before its field is laid out (on a loaded machine), instead of the window's text input state changing twice.
- The `[src=file:line]` of aria snapshots, `tela inspect` and `tela mcp` is relative to the app's directory when that directory is reached through a symbolic link, such as macOS's `/var` (it was qualified by the module path).
- Under Wine, with the app built on Linux or macOS, the `[src=file:line]` of aria snapshots, `tela inspect` and `tela mcp`, the hooks' sites and the reasons of a render are relative to the app's directory too: a rooted source path such as `/src/app.go` is read on the working directory's drive (`Z:`), as Windows reads it.
- `tela dev`'s tools socket lists a dev warning once, receives entries logged while the app is idle and includes `tela dev`'s own lines (a failed build as an error); a client whose queue filled gets a `dropped` notification and DevTools resync; keys sent to an unfocused window lend it the focus only while they reach it.
- Pick mode keeps the wheel, keys and IME text from the app, picks `pointer-events-none` and inert elements, lets a press the app already held end in the app, and finds the app's source line past deep helper chains.
- `watch` on Windows: a directory moved into a watched tree is no longer missed, a directory being scanned can be renamed meanwhile, and a watch no longer stops when its goroutine's stack grows ("Overlapped I/O incomplete").
- `tela dev` with desktop services: the effect an `OnDrop` handler sets is the drop's outcome; a global shortcut the OS refused, or another app took, is registered again at the next reload; a window a new build opens from an effect keeps its window; a dialog opened at startup is not shown again on every reload; a reload while a Wayland window is minimized no longer stalls; Windows 11 and macOS backdrops show through. Remote protocol 19 (ADR-310).
- `tela mcp`: fail-fast and `wait` read the kinds of what is pending and wait for `UseGo` loads; `scroll` without an element scrolls the largest container and says whether anything moved; under `--attach` it acts where the app paints a target (rounded clips, rotations), on text inside a paragraph, drags before it reveals the end, and `state` shows paths from `tela dev`'s directory; `logs` keeps output printed at init; components made at package level have a source (ADR-308).
- `tela dev`: a child's clean exit no longer reaches the host as "connection reset by peer" (on Windows, "forcibly closed by the remote host": Windows' AF_UNIX sometimes leaves a pending receive waiting after the peer's end, so a receive is restarted every 250 ms); a build error that happens while the first build is being shown stays on screen, docked.

### Changed

- `tela lsp` keeps the module context between lints and lists less of the module: a lint after an edit of `examples/dashboard` goes from about 1.5 s to 0.1 s, the first one from 1.9 s to 0.3 s. `tela lint` no longer type-checks Tela's own packages as context in the Tela repository, as for any other app.
- `docs/llms.txt` is a 31 KB core (it was 100 KB) with an index of recipes in `docs/llms/` (kit, settings-screen, components, styling, animation, windows, desktop-integration, testing, accessibility, i18n, dev), served at `telaui.dev/llms/NAME.md` and, concatenated, at `telaui.dev/llms-full.txt`; its common mistakes are only those reproduced on the current API, as symptom, cause and fix, and leave when `tela lint` catches them (ADR-313). `tela new`'s AGENTS.md and `tela mcp`'s instructions point to the recipes and to `tela check`.
- `tela lint` reports a class held in a constant where the constant is declared (put `//tela:ignore` there), and finds aliases a package declares in another package's map.
- The gate runs staticcheck for Windows and macOS too.
- The gate's report of a failing test keeps its error lines (`file_test.go:N:`, `--- FAIL`, panics) and cuts the long output after them, such as aria snapshots and goroutine dumps; it keeps staticcheck installed in the user cache (`tela-gate/`), runs `go test` without its own vet (the vet step covers it) and starts the root module's tests at once.
- `telatest` settles only when `UseAsync` runs end: a run still going after the `Timeout` fails the test naming it, and `NoSettle()` leaves runs alone; `tela snapshot`, `tela inspect` and `telatest.Render`, `AriaSnapshot` and `LayoutJSON` wait for them (up to the `Timeout`) before capturing.
- A `telatest` wait on a long timer moves the clock to the next deadline instead of one frame per try, and only for what is on the clock: a caret's blink phase no longer depends on the machine's speed (ADR-311).
- A menu role item's key text and a `GlobalShortcut`'s `CmdOrCtrl` follow the window's key flavor (`telatest.PlatformKeys`), not the host's.

## [0.14.9] - 2026-11-20

Phase 28: DevTools and agents (ADR-299 to ADR-303). It breaks no public API; `tela inspect`'s output gains source lines.

### Added

- `telatest.App.AriaSnapshotNodes`, `NodeLocator` and `ScrollAt` (ADR-300).
- `telatest.Instrument()` and `App.AriaSnapshotSources`, `Components`, `ComponentOf` and `Frames`: each element's source line, a component's props, hooks and why it rendered, and the time per phase of frames (ADR-302).
- `tela mcp` tools `state`, `logs`, `perf` and `prefer` (dark, reduced motion, high contrast, text scale, locale, direction) (ADR-302).
- `tela devtools` and `tela dev --devtools`: a DevTools window for a `tela dev` session, with Elements (the tree, pick in the app, source line, props, hooks, why it rendered, box model, computed style), Accessibility, Profiler (frames by phase, what each frame built and why) and Logs (ADR-299).
- `tela dev` opens a tools socket that DevTools and agents attach to; `-v` prints its address.
- `tela mcp --attach [addr]`: the MCP server drives a running `tela dev` session's real windows (a `window` argument on every tool and a `windows` tool; screenshots are the presented frames; `resize`, `open` and `prefer` are unavailable, `wait` waits real time).
- `telatest.App.Film`, `tela snapshot --film SPAN [--every DUR] [--apng file]` and `tela mcp`'s `film`: the frames of a motion over the app's clock, as a contact sheet and an animated PNG (ADR-303).
- `tela mcp`'s `test`: writes the session it drove as a `telatest` test, with expectations on what each action changed, then vets and runs it (ADR-303).
- `tela lsp`: a language server editors run beside gopls, with diagnostics, completion and hover (the CSS a class produces) for Tailwind classes in `Class("...")`, class fields and `ClassAliases` (ADR-301).
- `tela new` also writes `AGENTS.md` (the agent loop with `tela mcp`, `tela lint` and `llms.txt`), `CLAUDE.md` (`@AGENTS.md`) and `.mcp.json`, which starts `tela mcp .`.

### Changed

- `tela inspect` and `tela mcp` print the line that created each element: `[src=settings.go:42]` in the aria output and `"src"` in the layout JSON.
- `tela inspect --layout`, `telatest.App.LayoutJSON` and `tela mcp inspect`: the `font` field names the family that drew most of the box's glyphs (`Inter`), not the first name of the font stack (`ui-sans-serif`); a box with no text names the first family of its stack that has a font.
- `tela mcp`: a ref follows its element across rebuilds, renames and removed siblings, and a ref whose element is gone is an error; `scroll` without an element scrolls at `x`, `y` or the window's center; a locator that matches nothing fails at once when nothing is pending, instead of waiting 2 s; `notifications/cancelled` stops the call.
- `tela snapshot` and `tela inspect` render the screen at rest, as `telatest` settles it: state set by effects, toasts and finished animations show (endless ones at their frame after about 5 s of app time); a screen that never goes quiet is rendered with a warning. The render's window starts focused.

### Fixed

- `TELA_DEBUG` overlay labels are laid out at the display scale: at x2 their text sat one device pixel low in its pill.

## [0.14.8] - 2026-11-19

Phase 27: App building blocks (ADR-298). It breaks no public API; `examples/notes` is now a module of its own.

### Added

- `tela.UseAsync`: runs a loader on a goroutine and returns a comparable `Async[T]` with `Loading`, `Err`, `Data` and `Reload`; a change of its dependencies cancels the run and resets it, `Reload` keeps `Data`, results of cancelled runs are dropped, and `tela dev` keeps `Data`. Without dependencies it runs once.
- `tela.UseDebounced`: a value once it has not changed for a duration of the app's clock.
- `kit.Markdown{Source, OnLink, OnToggleTask}`: CommonMark with GFM tables, task lists, strikethrough and autolinks (parsed by goldmark, a new dependency) as themed, selectable text; links through `OnLink` or `tela.OpenURL`, images from `tela.Assets` only (other sources show their alt text); its look is the recipe `kit.Style.Markdown`. The `examples/kit` gallery has a Markdown page.
- Package `oauth`: sign in to an OAuth 2.0 server with the authorization code flow and PKCE through the system browser and a loopback redirect (RFC 8252), or the device flow (RFC 8628); `oauth.New(cfg)` gives a `Session` whose tokens are kept in the OS's secret storage, whose `Client` sends and refreshes them (with refresh-token rotation), and whose `SignOut` revokes them (RFC 7009); `oauth.UseSession` gives components the status and the commands.
- Package `router` (React Router's names over a memory history): `Router`, `Routes`, `Route` (with `Index` and nested `Children`), `Outlet`, `Link`, `UseNavigate`, `UseParams`, `UseLocation`, with ranked matching; screens enter and leave through `Presence`, so `Exit` classes and `LayoutID` animate route changes. Inside a `Router` the mouse's back and forward buttons and Alt+Left/Right (Cmd+[ and Cmd+] under the Mac flavor) navigate when no handler or text field took the event, as in Chromium; with `Router.Scheme` the app's deep links (`notes://notes/3`) open their path.
- `telatest.MouseBack()` and `telatest.MouseForward()` click options.
- `desktop.SetStartAtLogin`, `StartsAtLogin` and `Launch.AtLogin` (the Windows Run key, XDG autostart or the Flatpak Background portal, a macOS login item); `desktop.SetTasks` (Windows jump list tasks, the macOS Dock menu, Linux desktop entry actions; a chosen task reaches `UseLaunch` as a forwarded launch everywhere); `desktop.AddRecentDocument` and `ClearRecentDocuments` (jump list, Open Recent, `recently-used.xbel`). `telatest`: `App.StartsAtLogin`, `SetStartsAtLogin`, `Tasks`, `RunTask`, `RecentDocuments`, `FailSurfaces`.
- `telatest.App.OpenedURLs`: the URLs the app opened (`tela.OpenURL`, `oauth`'s default sign-in).
- Wiki pages: Routing, SQLite.
- `tela new -template counter|notes|settings|dashboard`: start from the notes, settings or dashboard example with its tests (without pixel goldens); counter stays the default. The templates are generated from the examples by `go generate ./cmd/tela`. A template needs a Tela release with the APIs it uses (notes: this one).

### Changed

- `examples/notes` is a module of its own (`cd examples/notes`), with a SQLite library (its `notes.json` is imported once into `notes.db`), an OAuth sign-in with sync against a demo or real server, a Markdown preview, routes with back and forward, start at login, recent documents and a New note task. The gate and CI check it as a module.
- Platform contract v16 and `tela dev`'s remote protocol 17: rebuild `tela` and the app together.
- `tela dev` no longer warns on every reload about the internal state of `desktop` hooks such as `UseLaunch`.
- Package `oauth/oauthtest`: a fake OAuth server and browser (approve, deny, expire, refresh-token reuse detection) for the tests of apps that sign in.

## [0.14.7] - 2026-11-17

Phase 26: Packaging and auto-update (ADR-294 to ADR-297). It breaks no public API; `tela build` for Windows now makes a GUI program by default (`-console` keeps the console).

### Added

- `desktop.Logger()`, a `log/slog` logger that writes JSON lines to `LogDir()/<app ID>.log` (opened on the first record, rotated at 5 MB with three old files kept, closed by `desktop.FlushAll` and so when `tela.Run` returns; on Windows opened shared for deletion, so it can be renamed and deleted while open, as on Unix) and text to the standard error when the process has one (a Windows GUI program has none), with `desktop.SetLogLevel`. Tela's own dev warnings and logged errors are written to the file too once `tela.Run` starts, as before on the standard error (ADR-297).
- Crash reports: a panic on the UI thread or in a `UseGo` goroutine, and a fatal error of the Go runtime (`runtime/debug.SetCrashOutput`), are written to `LogDir()/crash-<UTC time>.txt` with the version, OS, Go version and stack by a release build (dev mode off) or a program without a standard error, and the program still crashes as before. `desktop.OnCrash(func(desktop.Crash))` receives each report not yet handled on the next start, after the first frame, and marks it handled; Tela sends nothing (ADR-297).
- `tela.App` declares the app for the packaging commands (ADR-294): `Publisher`, `Description`, `Category`, `Schemes`, `FileTypes` (`tela.FileType` with `Ext`, `MIME`, `Description` and `Role`, a `tela.HandlerRole`) and `Services` (`tela.Services`: usage strings for the camera, microphone, location, contacts, calendars, photos and Bluetooth, and booleans for the network, notifications, secrets, global shortcuts and files outside the user's choices). `Run` ignores them, and in dev mode panics with the fix for a malformed scheme or file type; `tela build` reads them from the source like `AppID` and `Title`, and a value that is not a constant is an error that names the field.
- `tela build`: for Windows targets the program is a GUI program (`-H=windowsgui`; `-console` keeps the console subsystem) and the executable gets the app's icon and version information (`icon.svg` or `icon.png` in the package's folder, or `-icon`; the name, publisher, description and version of the declaration), added to the linked file without touching the package's folder. `tela run` keeps the console.
- `tela build` and `tela run` take `-version`, written into the program with the linker's `-X` flag (merged into `-ldflags`) for `internal/appver`; the macOS `Info.plist`'s version uses it too.
- Package `update` (ADR-296): an installed app updates itself from a signed JSON manifest on any web server. `update.Check` verifies the manifest's detached ed25519 signature (key IDs, several keys for rotation) before reading it, refuses expired manifests and ones older than the newest seen, and picks the newest release of the app's channel that is rolled out to the install (a hash of a random install ID and the version), accepts its version (`minVersion`) and has a file for its platform and install format; `EndOfSupportError` for versions that can no longer update, `ManagedError` for deb, flatpak and MSIX installs. `Update.Download` resumes and checks size and SHA-256; `Update.Apply` swaps an AppImage, a macOS bundle or a Windows zip folder (marked by `tela-install.json`) by renames and keeps the old copy, putting the folder back when a rename fails partway; `Restart` starts the new version once everything that ends with `tela.Run` has run; a new version not marked healthy (`MarkHealthy`) within two starts is rolled back at the next (`RolledBack`), before a single-instance app claims its instance. `UseUpdate` does it all for a banner. The manifest lists patches from older versions for delta updates later; this version downloads full files.
- `tela update keygen|manifest|sign`: make the signing key, add a release to the manifest from the packaged files, and sign it.
- Windows: a toast clicked after the app exited starts the app again (ADR-297). Tela registers a COM toast activator for the current user with the toast's AppUserModelID (`CustomActivator`, and `HKCU\Software\Classes\CLSID\{…}\LocalServer32` running the executable with `-ToastActivated`, rewritten when the executable moves; nothing is written inside an MSIX package or by `tela dev`). Its CLSID is a name-based UUID of the app ID, the same in every version. The app starts as at any start: Tela removes COM's `-ToastActivated` and `-Embedding` from `os.Args` before `main` runs, so an app that parses its flags with package `flag` does not fail on them; while it runs, the click reaches the running process instead, and is reported once. The callbacks of the run that showed the notification are gone, so none runs.
- `tela package [-format list] [-os list] [-arch list] [-o dir] [-sign] [-sign-cmd cmd] [build flags] [pkg]` (ADR-295): builds the program for each target from one machine and writes its packages from the app's declaration, named `<name>-<version>-<os>-<arch>.<ext>` (what `tela update manifest` reads), with the same bytes for the same inputs (times from `SOURCE_DATE_EPOCH`, else the stamped commit time; sorted entries, root-owned, fixed modes). Linux formats: `appimage` (default), on Tela's own pure-Go runtime without FUSE, which checks the payload's SHA-256, extracts it once per version into `~/.cache/tela-appimage/<AppID>/` under a lock, re-extracts an altered tree, removes versions no running instance uses and execs the app with `APPIMAGE`, `APPDIR`, `ARGV0` and `OWD`, with the usual `--appimage-*` options; `deb` (default), with the desktop entry, AppStream metainfo, MIME package, hicolor icons and `postinst`/`postrm`; `flatpak`, a flatpak-builder manifest for `org.freedesktop.Platform` 25.08 with permissions from `App.Services`, and the bundle when `flatpak-builder` is installed. The declaration (schemes, file types, category, the flatpak ID) is checked before anything is built. `-sign-cmd` runs a command on each file to sign.
- `tela package` for Windows (ADR-295): `zip` (default), the folder `<name>/` with the program (GUI, icon, version information) and `tela-install.json`, the `update.Marker` through which package `update` updates the unpacked folder; `msix` (default), written in Go with `AppxManifest.xml` (identity from the app ID and the version as four numbers, Windows 10 1809 or later, tiles drawn from the icon, a protocol per scheme, a file type association per MIME type, the toast activator's COM server and `ToastActivatorCLSID`, `runFullTrust` and the capabilities of `App.Services`), `AppxBlockMap.xml` and `[Content_Types].xml`. `-msix-publisher` sets the publisher (the signing certificate's subject); without it an unsigned package carries Windows 11's unsigned-publisher mark and installs with `Add-AppxPackage -AllowUnsigned`. `-appinstaller-url` writes `<name>-windows-<arch>.appinstaller`, through which Windows installs and updates the MSIX. `-sign` on Windows runs `signtool` on each program before it is packaged and on each MSIX, with `-cert-file` (and `-cert-password-file`), `-cert-sha1` or the store's best certificate, and `-timestamp-url`; elsewhere it says to use `-sign-cmd`, which now also signs each Windows program before it is packaged.
- `tela package` for macOS (ADR-295): the `app` format (default) writes `<name>-<version>-darwin-<arch>.zip` with `<Name>.app` at its top level, as `ditto -c -k --keepParent` makes it (Unix modes and symbolic links, deterministic; written on Windows, which keeps no executable bits, the programs are found by place and content: `Contents/MacOS`, Mach-O files, `#!` scripts), which package `update` swaps in; `dmg` makes a disk image with `hdiutil` on a Mac. `-arch universal` builds amd64 and arm64 and joins them in one fat Mach-O written by tela (each slice the linker's file, so the arm64 one keeps its ad-hoc signature); `tela update manifest` lists a universal zip for both architectures. The `Info.plist` gets the icon (`Resources/<name>.icns`), `LSApplicationCategoryType` from `App.Category`, `NSHumanReadableCopyright` from `App.Publisher`, the usage descriptions of `App.Services`, `CFBundleURLTypes` for `App.Schemes` and `CFBundleDocumentTypes` for `App.FileTypes`, with the app's own types exported (`UTExportedTypeDeclarations`, rank Owner) and public ones at rank Alternate, so that registration at run time never edits a signed bundle. `<name>.entitlements` holds the hardened runtime's entitlements of `App.Services` (no App Sandbox). On a Mac, `-sign -codesign-identity <identity>` signs the program and the bundle with `codesign --options runtime --timestamp --entitlements`, and a dmg as a whole; `-notary-profile <profile>` notarizes them with `xcrun notarytool submit --wait` and staples the ticket before the zip is made. Elsewhere `-sign` says to use `-sign-cmd` (such as `rcodesign`).
- `tela build` and `tela run` for darwin write the same declaration into the development bundle's `Info.plist`, and the icon (`icon.svg` or `icon.png`, or `-icon`); a rebuild keeps what a running app registered that the declaration does not declare, and drops keys the declaration no longer has.
- `tela update manifest` takes the whole output folder of `tela package` (`dist/*`): folders (a flatpak build folder), files that are not packages (the manifest and its `.sig`, `.entitlements`, `.appinstaller`, a `-sign-cmd` signature) and packages of other versions are skipped, each with a line saying why; a file of a package's extension whose name does not say its target is still an error, and so is a run where no file is a package of the release.
- `examples/notes` is the sample app of the packaging and update flow: its `tela.App` declares the publisher, description, category (`Office`), the `tela-notes` scheme and `.md` files it registers at run time, and the services it uses (network, notifications, secrets, global shortcuts); it has an `icon.svg` (a placeholder until a design is chosen); and a build given an update URL and key (`-ldflags "-X main.updateURL=... -X main.updateKey=..."`) checks for updates with `update.UseUpdate` and shows a small "Notes 1.1.0 is ready" notice with a Restart button at the foot of the rail. Without them (`go run`, `tela dev`) it does not check. `docs/wiki/Updates.md` walks through shipping it.

## [0.14.6] - 2026-11-17

Work on the dev loop between phases (ADR-290 to ADR-293). It breaks no public API.

### Added

- `telatest`: `App.ExpectIdle()` fails a test whose settled app would not sleep, naming what keeps it awake, and `App.Pending()` returns that list: a frame request, a running or endless animation, queued updates, and each deadline of the tree, such as a `UseInterval` or `UseTimeout` (with its component and call site), a caret blink or a scrollbar fade (ADR-291).

### Changed

- `tela.Post`, `SetColorScheme`, `SetTheme`, `Quit` and package `desktop`'s calls go to the app whose UI thread or `UseGo` goroutine makes them when several apps receive posts (ADR-292), so `telatest` apps that post from their test's goroutine can run in parallel; with one app nothing changes.
- `tela lint` reads the standard library and the packages it does not lint from the compiled export data in the go command's build cache instead of type-checking them from source; the findings, `-json` and `-fix` are the same, the run over the repository takes about 20% less time, and the lint tests of a process share what they read, which makes them about three times faster. A package that does not compile is still checked from source. The first run after a dependency changed waits for the go command to compile it, as `go vet` does.

### Fixed

- `telatest`: an app mounted in a parallel test is released once its cleanups ran; Go keeps a parallel test's cleanups until the whole run ends, so every app and its framebuffers stayed alive (a package of parallel tests reached 10 GB).
- A data race when a value was published during a frame (floating positions, color pickers) while another tree was building on another goroutine, as apps mounted in parallel tests do.

## [0.14.5] - 2026-11-16

Phase 25, the GPU backend (ADR-281 to ADR-289). It breaks no public API: the GPU renderer is compiled only with the build tag `telagpu`.

### Added

- A GPU renderer, opt-in with the build tag `telagpu` (ADR-281, ADR-282, ADR-284): on Linux and Windows, windows are drawn with Vulkan; on Wayland and X11 the frames reach the compositor as dmabufs, without a copy (ADR-283, ADR-285), and elsewhere they are read back into the framebuffer. The GPU is the default on hardware devices, integrated ones included (ADR-288); Windows presents through a swapchain (ADR-289), never run on Windows yet. On the dashboard at 2880x1800 x2, frames over 16.7 ms: 99 of 704 on the CPU, 2 on an RTX 3060 Ti, 25–26 on a UHD 630. `TELA_RENDERER=cpu|gpu` chooses at run time and `TELA_GPU_DEVICE` the device; any GPU error falls back to the CPU rasterizer. Without the tag nothing changes and Linux binaries stay static; with it a Linux binary is dynamically linked to glibc.

## [0.14.4] - 2026-11-12

Phase 24, CPU performance (ADR-274 to ADR-280). It breaks no public API; a theme or scheme change now applies without transitions by default. The dashboard's session at 1080p x1 runs at p50 2.1 ms and p95 9.7 ms on the CPU (p95 19.3 ms before).

### Added

- `telatest.Stats` counts `LaidOut`, `Remapped` and `Placed` (ADR-280).
- `tela.App.ThemeTransitions` and `telatest.ThemeTransitions()` keep the fade of a theme or scheme change (ADR-276).

### Changed

- `tela.SetColorScheme`, `tela.SetTheme`, a system dark-mode or contrast change the app follows, and a text scale change now apply without transitions, as next-themes' `disableTransitionOnChange` (ADR-276): elements with `transition-colors` show the new colors in the next frame, and running transitions toward replaced values jump to their end. An element's `h.Scheme` change still transitions.
- Frames that build, restyle or lay out no longer walk the whole tree (ADR-280): only the changed boxes' layout styles are mapped, a leaf whose text or image changed lays out its ancestors only when its size changes, and the paint phase places only the changed boxes and those that moved; a hover on a plain 2000-row `kit.Table` costs about 1 ms instead of 30 ms, a cell text change in a fixed-width column 1 ms instead of 125 ms.
- A hover, a transition step, a hoisted box that mounts, a `TextColorFn` that changes and a layout animation record a few dozen commands at most, instead of the whole window outside scroll content (ADR-274): the dashboard's rail hover records 17 commands instead of 475; an element built again with equal `BgFn`, `BackgroundGradientFn` or `TranslateFn` props records nothing.
- Accessibility: while a screen reader is active, a change updates only the semantics nodes it reaches and the bridges' views of them (AT-SPI, UI Automation, NSAccessibility; ADR-277): in a 10,000-node tree a one-node change went from about 26 ms to about 0.15 ms in core, and from milliseconds to microseconds in each bridge; `tela inspect --aria`, `telatest` and `tela mcp` queries after a small change no longer rebuild the whole semantics tree.
- Frames allocate about half as much: display lists get exact-size storage from reused builders, stroke outlines (icons, dashed borders) are cached between bands and frames, and layout, style and text painting reuse their scratch memory; the dashboard's 1080p session allocates 378 MiB instead of 702 MiB.
- Extending a selection of static text (a drag, Shift+click) updates only the paragraphs between the old and the new ends: a word further at the end of a 900-paragraph selection takes 0.9 µs instead of 454 µs.
- Content scrolling over a fixed glass pane, and a scrim, dialog or palette opening or animating over a page, no longer rasterize the whole window: they are drawn over what lies under them, from the framebuffer or a snapshot the previous frame took (ADR-275); the dashboard's orders scroll costs about half a full frame and the palette's opening frame about a fifth. Switching the theme back to one shown just before reuses its blurred glass, and a scheme or theme switch no longer blurs the glass again when what lies under it does not change (a background hidden under an opaque wallpaper).
- An emoji or other color glyph that does not use the text color is rendered and cached once for every text color (8 colors: 2 glyph-cache entries instead of 9).
- Fonts take less memory and load faster: go-text no longer parses the TrueType outlines Tela loads itself (ADR-279; `fonts/standard`: 42 → 17 MiB of heap, 54 → 13 ms to parse; system fonts 40–75% less).
- Linux: the XDG Desktop Portal's settings are read off the UI thread from the start of `tela.Run`, beside the font index and the display connection; the first frame still waits for them (at most 5 s), and a later answer arrives as a settings change.
- Wayland: a third shared-memory buffer, allocated when the compositor held two, is released after a second unused (the delay doubles with each release, up to a minute) instead of staying until the next resize.
- macOS: a frame copies only its damaged pixels, through IOSurfaces shown by the window's layer, instead of the whole window twice (about 41 MB per frame for a 2880x1800 Retina window) (ADR-278).

### Fixed

- On a transparent window (a root without a background), a glass pane over translucent content blurred pixels left from the previous frame when only part of the window was redrawn.
- The decoded emoji bitmap cache no longer keeps the typefaces and font files of a dropped font collection alive.

## [0.14.3] - 2026-11-11

Phase 23, Layout, text and engine fidelity (ADR-268 to ADR-273). It breaks no public API, but static text is now selectable by default, `cursor: auto` and links show the cursors browsers do, borders snap to device pixels at fractional scales and a soft hyphen shows its hyphen.

### Added

- Static text is selectable and copyable, as on the web (ADR-271): press and drag across paragraphs, Shift+click, double and triple click, Ctrl/Cmd+C, Ctrl/Cmd+A, the context menu keys at the selection, a drag of the selection, `select-none`/`select-text`/`select-all`, and `selection:` colors. Buttons, aria presses and kit chrome start no selection.
- `aria.PressOptions.AllowTextSelectionOnPress`: the aria hooks' presses start no text selection unless it is set; `telatest.App.SelectedText`.
- `h.Lang(tag)`, HTML's `lang`, inherited like `h.Dir` (ADR-269): text shapes with its language, so pan-CJK fonts draw Japanese, Simplified or Traditional Chinese, Hong Kong or Korean forms, and Han fallback takes the fonts of that region first. `tela.SetDefaultLang` and `tela.DefaultLang` set the language of text with no `h.Lang` above it (default: the user's language); `i18n` keeps it at its current locale, and `i18n.Provider` sets the language of its children.
- Synthetic bold and oblique as in Chromium (ADR-269): a weight of 600 or more on a font without one is emboldened, italic on an upright font is slanted; advances do not change.
- `hyphens-none`, `hyphens-manual` and `hyphens-auto` (ADR-270): soft hyphens (U+00AD) break words with a hyphen, and `hyphens-auto` hyphenates in the text's language as Chromium does, with the dictionaries the app registers in `tela.App.Hyphenation` (`tela.Hyphenation`, `tela.HyphenationPatterns`, `telatest.Hyphenation`). Opt-in packages `hyphen/en` (`en.US`, `en.GB`), `hyphen/es` (`es.Spanish`) and `hyphen/fr` (`fr.French`); a binary that imports none carries no patterns.
- Underlines and overlines skip descenders and other glyph ink, as Chromium's default `text-decoration-skip-ink: auto` (ADR-273).
- `[grid-template-areas:'head_head'_'side_main']` and `[grid-area:main]` (also `[grid-area:1/2/3/4]`) as arbitrary properties (ADR-268).
- A drag near the edge of a scroll container, or of the window, scrolls it after 0.2 s as in Chrome, not only text fields (ADR-272): the innermost overflowing container scrolls, outer ones follow once it reaches its end, and a field whose text fits lets its container scroll.

### Changed

- `cursor: auto` shows the text cursor over selectable text instead of the arrow, and an `A` with `Href` shows the hand by default, as browsers do.
- Border and outline widths and outline offsets snap to whole device pixels at the display scale, in layout too, as Chromium computes them: at x1.25 and x1.5 a 1px border is one device pixel (`border-[0.5px]` is 1 px at x1) (ADR-273).
- A line broken at a soft hyphen ends with a visible hyphen (CSS `hyphens: manual`), unless `hyphens-none`.
- Bold or italic text in fonts with one face (CJK fallbacks, Noto Sans Arabic in italic) is synthesized instead of drawn regular.
- Overlines have the underline's thickness and sit above the text, as in Chromium.

### Fixed

- `aspect-*` flex items with `max-h-*`/`min-h-*` are limited by them only as in Chromium (two `w-full aspect-square max-h-[20px]` in 280 px: 140×20, were 20×20); a `flex` or `grid` box with `aspect-*` takes its height from its width, and an `aspect-*` box grows to fit taller content unless it has `min-h-0` or scrolls; an `aspect-*` item in a `w-fit` flex column is sized from its width (ADR-268).
- A grid item's percentage min size (`min-w-[50%]`) no longer makes its track as wide as its content.
- An absolutely positioned element without insets inside text sits where Chromium puts it on the line (its left or right edge by the direction of the text around it, inside split numbers, at the end of a line before a wrap), and a `relative` span is the containing block of its absolute children; Arabic letters joined across such an element no longer break apart.
- A `relative` span with `top-*`/`left-*`/`start-*` insets moves with its text, decorations, inline boxes and absolute children, and is painted over the text after it.
- `aspect-*` grid items, absolutely positioned boxes, flex row items and text with an explicit width grow to fit taller content (unless `min-h-*` is set or they scroll), as in Chromium.
- An `Input` or `Textarea` with no width is as wide as Chromium's at display scales other than 1 (219.5 px for a `text-sm` input at x2).
- A growing `Textarea` (`field-sizing-content`) with long text no longer widens its grid column past the card.
- A family installed in one weight only (such as Noto Sans JP Thin on Windows) no longer draws regular text when a family with a Regular is installed; CJK text of one paragraph is drawn by one installed family.
- Text baselines and box edges on an exact half device pixel are drawn on Chromium's row (one row higher before, at fractional scales).
- A soft hyphen no longer switches the text to a fallback font, which changed kerning around it.
- `i18n` no longer sets the default text language to "en" when it has no catalogs and the system names no locale; only a locale the app chose is published.
- `ElementRef.ScrollOffset` read in a layout effect returns the offset the scrolls made before it give, clamped to that frame's layout, as `scrollTop` does in Chromium (ADR-272).
- A popover shown again after `display: none` in a frame where its placement flips enters once, from the final side's `starting:` style; boxes with `AnimateLayout` that appear in such a frame appear at their place.
- The drag image of text selected in a rotated field keeps the rotation, as in Chrome.

## [0.14.2] - 2026-11-09

Phase 22, Desktop, kit and text details (ADR-260 to ADR-266). It breaks `tela.BackgroundGradientFn`'s layering, `telatest.ByClass` counts and `i18n`'s rounding of some floats.

### Breaking

- `tela.BackgroundGradientFn` is a layer over the classes' background images instead of replacing the topmost one (`bg-none` leaves it alone).
- `telatest.ByClass` and `ByTestID` also match a decorative `h.Icon`, so counts of a class icons share (such as `pointer-events-none`) can change.
- `i18n` rounds a float from its shortest decimal digits (`2.675` with two fraction digits is "2.68", was "2.67"), and a tag's `-u-nu-` uses ICU's symbols for that numbering system (`en-u-nu-arab` writes the Arabic minus sign).

### Added

- Access keys in drawn menus on Windows and Linux (ADR-260): `kit.MenuItem.AccessKey` and `kit.MenubarMenu.AccessKey` (also given to native menus), underlined while Alt is held or the keyboard is in the bar; Alt+key opens a menu and the key alone chooses an item; items without one get the Win32 bar's letters. `aria.AccessKeys`, `aria.ValidAccessKey`, `MenuBarOptions.AccessKey`, `MenuBarResult.ShowAccessKeys`, `MenuOptions.AccessKey`.
- Typeahead on menu bar triggers (`aria.MenuBarOptions.TextValue`); `kit.Menubar.ActivationKeys`, and a bar drawn in place of a native one gets F10, Alt and access keys.
- `aria.ContextMenuTriggerOptions.Position` and `kit.ContextMenu.Position` place a context menu the app opens.
- `i18n` number options in `Intl.NumberFormat`'s style, from CLDR 48 (ADR-266): `SignDisplay`, `Currency` with `CurrencyDisplay` and `CurrencySign`, `Notation` (scientific, engineering, compact) and `CompactDisplay`; messages accept `{n, number, currency}` and ICU number skeletons (`::currency/EUR`, `::compact-short`, `::scientific`, `::sign-always`, `::.00`…).
- `i18n.RoundingMode` with `Intl.NumberFormat`'s nine rounding modes (`RoundHalfEven`, the default, `RoundHalfExpand`, Intl's default, `RoundCeil`, `RoundFloor`, `RoundExpand`, `RoundTrunc`, `RoundHalfCeil`, `RoundHalfFloor`, `RoundHalfTrunc`) and the skeleton stems `rounding-mode-…`.
- `paused`, `running` and `[animation-play-state:…]` (ADR-263).
- `Backdrop` on a transparent window blurs behind its card on Wayland compositors with `ext-background-effect-v1` and on KWin under X11 (ADR-261).
- A drag hovering near the edges of an Input or Textarea scrolls it after 0.2 s, at Chromium's speed (ADR-265).
- The gallery's Title Bar and Menubar pages open a frameless, transparent demo window with a resizable card and its own drawn `AppMenu` bar.

### Changed

- `kit.Input`'s end padding follows the measured `EndContent`, and `IconEnd` and `EndContent` can be used together; `kit.Alert`'s room for `Action` grows with an action wider than 60 px.
- A loading `kit.Button` inside a `TriggerFunc` blocks its overlay without `kit.LoadingTrigger`.
- A keyboard context menu with nothing focused opens at the window's corner plus 1 px (Chromium); `SetOpen(true)` places it like a keyboard opening.
- A lone Alt is also cancelled by the pointer leaving the window, a resize or a focus change.
- The drag image of a field's selection is its text alone at 75% opacity, without the highlight or the field around it.
- `h.WindowResize` corners resize over their whole square, outside a rounded card's curve too; resizing a frameless or transparent window on Windows and macOS stops before its handles get closer than two corners; macOS shows AppKit's two-way resize cursors, diagonals included.
- `desktop.Launch.AtStart` is also true for links and files the OS opens before the main window first shows (Linux D-Bus activation).
- On Windows, renamed message box buttons are padded in the box's dialog units.
- `examples/login` builds its alert, counter and separator with `kit.Alert`, `Field.LabelEnd` and `Separator.Caption`.

### Fixed

- Arabic and other fallback-font text in an Input sits centered as in Chromium, and the placeholder sits on the value's baseline.
- Moving text inside one field by drag and drop is one undo step.
- Popovers, menus and dialogs over a resize band or a title bar take the press instead of resizing or moving the window.
- A submenu wider than the room on either side is shifted into the window.
- `FocusedBefore` no longer keeps a stale origin when the focus came from nowhere.
- 'ー' and CJK symbols are no longer chosen as access keys, on the Win32 native bar too.
- On Linux and macOS a store write no longer loses another program's write made at the moment of the replace; stores see a write that keeps size, modification time and inode; on macOS files watched past the open-file limit are polled.
- A flat watch reports a removed subfolder as a folder on Windows and Linux.
- On X11, a window manager that answers the frame-extents request late delays only the first window.
- The gallery's Internationalization page translates its `Count` presets.
- `telatest`'s message for a click on a `pointer-events-none` element names the cause.

## [0.14.1] - 2026-11-09

Phase 21, Kit and window follow-ups (ADR-255 to ADR-259). It breaks `telatest.App.Move`.

### Breaking

- `telatest.App.Move` is renamed `App.MoveWindow` (it moves the window; `MouseMove` moves the pointer).

### Added

- Window resizing (ADR-257): `h.WindowResize` with `tela.ResizeBand` and `tela.ResizeEdges` puts resize handles inside a card's edges, so transparent and frameless windows can be resized on Wayland, X11, Windows and macOS.
- Menus (ADR-255): a drawn `kit.Menubar` with `AppMenu` is reached with F10 or a lone Alt on Windows and Linux (`aria.MenuBarOptions.ActivationKeys`); `MenuBarResult.FocusedBefore` and `MenuTriggerResult.FocusedBefore`; `aria.MenuOptions.ShouldCloseOnInteractOutside`; `kit.MenuItem.ContentClass` styles a submenu's panel; `kit.LoadingTrigger` keeps an overlay closed while a custom trigger is loading.
- kit (ADR-256): `Input.EndContent` (a button inside the field, such as a password reveal), `Separator.CaptionAlign`, `Alert.Action`, `Field.ErrorContent`; `kit.SelectStyle.DefaultIcon` (ADR-258).
- Animations (ADR-256): `duration-*` and `ease-*` also act on `animate-*` animations, and `animation-duration-*`, `repeat-*`, `direction-*`, `fill-mode-*` and the arbitrary `[animation-duration:…]`, `[animation-timing-function:…]`, `[animation-iteration-count:…]`, `[animation-direction:…]`, `[animation-fill-mode:…]`.
- `aria.ProgressBarOptions.ValueFn` and `MeterOptions.ValueFn`, with `PercentFn` and `ValueTextFn` (ADR-256).
- `i18n.Replace` and `i18n.Unload` (ADR-258).
- Desktop (ADR-259): `desktop.MenuItem.AccessKey` (the app's own access key in Windows menus, "ファイル(&F)"), `desktop.Launch.AtStart` (the file that started a macOS app), `desktop.Registration.Role`, `tela.WindowHandle.Destroy` (closes without asking the `UseCloseRequest` handlers).
- Text fields: a drop selects the dropped text, a caret shows where dragged text would go, and selected text can be dragged out (a move; Ctrl, or Option on a Mac, copies) (ADR-259).

### Changed

- A click on a `WindowDrag` area closes an outside-press overlay on X11, Windows and macOS too (ADR-257); macOS gives a transparent window's backdrop the card's shape and hands the pointer back from click-through on mouse events, a press on a faint pixel is no longer swallowed (macOS, Windows), and X11 notices a compositing manager that starts without announcing itself (XFixes).
- Menus: a press on another menu bar button while a submenu is open switches to that menu; standard items (Copy, Paste…) act on the field the focus came from, also when the menu was opened from the keyboard; shortcuts read left to right in right-to-left menus; Shift+F10 opens a context menu at the focused element's center or a text field's caret, as Chromium does; a controlled `ContextMenu.Open` set to true counts as an opening; drawn role labels follow `i18n.Provider`; `WindowHandle.ActiveElement` returns a stable ref (ADR-255).
- A `Field` around a `RadioGroup` or `ToggleGroup` no longer warns that its label names no control; `BackgroundGradientFn` keeps the background layers below it; a `Preview` as `App.Root` applies its theme and scheme in `Run` and `Main` (ADR-256).
- `i18n`: plain `ar` uses Latin digits as CLDR 48 and ICU do (`ar-EG`, `ar-SA` keep Arabic-Indic); numbers use CLDR 48 symbols, patterns and minimum grouping (Nepali grouping, ckb and sd symbols, French's narrow no-break space; es, pl and pt-PT no longer group four-digit numbers) (ADR-258, ADR-259).
- Windows: translated message box buttons widen to their text. X11 and Windows: a window restored to a saved position keeps its title bar and frame on screen (ADR-259).
- Stores merge another program's change made during a write and see a file appear in a folder created later; macOS watches files with kqueue instead of polling, `tela dev` too (ADR-259).
- `looks/aqua`: red text and Tahoe's dark glass controls pass WCAG AA, the toolbar search field follows the controls' design, and pop-up buttons draw the double chevron by default (ADR-258).
- The kit gallery is translated into Spanish and Arabic on every page, and shows phase 20 and 21's pieces; `examples/dashboard` uses `kit.Progress{ValueFn}` and `ToggleGroup.Indicator`; `examples/login`'s password reveal is `kit.Input`'s `EndContent`.

### Fixed

- `tela dev`'s error overlay no longer paints a transparent window's margin black; an open drawn message box's window title follows a language change.
- A text move inside one field whose delete an `OnBeforeInput` handler cancels inserts a copy at the drop point; Alt with the wheel no longer activates a drawn menu bar, a hidden bar takes no F10 or Alt, and leaving the bar with a menu open leaves the focus where it was; small transparent windows on Windows keep their size while resized, and macOS's resize loop keeps a minimum and counts the title bar; numbers in locales whose CLDR data sits under a script (`pa-PK`, `uz-AF`, `zh-TW`) use their own symbols, and `-u-nu-` systems that are not a locale's default (`hanidec`, `thai`, `tamldec`) write their digits; a store whose folder does not exist yet watches only the folders on its way, not their whole subtree.

## [0.14.0] - 2026-11-08

Phase 20, API and kit gaps (ADR-247 to ADR-254): submenus, transparent windows, new kit pieces, deferred forms, built-in labels, and app and desktop gaps. It breaks `desktop.Launch.Forwarded`.

### Added

- Transparent windows (ADR-249): `tela.App.Transparent` and `tela.Window.Transparent`, with `Frameless`, leave unpainted pixels showing the desktop, so the root's first element floats with its own radius and `shadow-*`. Clicks on pixels under a quarter opaque go to what is below, on Wayland (input region), X11 (SHAPE input; ARGB visual while a compositing manager runs, else opaque and `UseWindow().State().Transparent` is false), Windows (layered window) and macOS (non-opaque window). Goldens and `tela snapshot` keep alpha; `telatest.Transparent()`, `NoCompositing()` and `App.TakesInput`.
- kit (ADR-248): `kit.Alert` (default, destructive and the new `kit.Success`, `kit.Warning`, `kit.Info` tones, also on Badge), `Badge.Dot`, `Button.Loading` (a spinner, `aria-busy`, presses ignored, size kept), `Input.Icon` and `IconEnd`, `Separator.Caption` ("or continue with"), `Avatar.Name` and `Avatar.Color` (`kit.AvatarAuto` picks one from the name), `kit.AvatarGroup` with a "+N", `Field.LabelContent`, `DescriptionContent`, `LabelEnd` and `DescriptionEnd` slots (a RadioGroup or ToggleGroup inside a Field is named by its label), `Table.AlwaysSorted`, `HideUnsortedIcon` and the `kit.Other` sort.
- Animation delays (ADR-248): `delay-*` also delays `animate-*` (as tw-animate-css does), `animation-delay-<ms>`, `-animation-delay-<ms>` and the arbitrary property `[animation-delay:-0.3s]`; the `aria-[sort=other]:` and `aria-[sort=none]:` variants.
- Submenus (ADR-247): `kit.MenuSub` in dropdown, context and menu bar menus (native submenus where the OS draws the menu), on `aria.UseMenu`'s `SubmenuKeys` and `SubmenuTrigger` with React Aria's keys, hover delay and pointer grace. `kit.MenuItem.Role` makes a standard item (Copy, Paste…) next to the app's own; `desktop.PerformRole`; `tela.UsePlatformKeys()`; `WindowHandle.ActiveElement()`.
- Triggers (ADR-247): Toggle, Checkbox, Switch and Slider are `Trigger`s, and overlays nest (`kit.Tooltip{Trigger: kit.DropdownMenu[K]{Trigger: btn}}`); `aria.ContextMenuTriggerResult.Opening`.
- Deferred forms (ADR-250): `tela.BackgroundGradientFn` (a gradient repainted without rebuild or relayout), `h.AriaValueNowFn` and `h.AriaValueTextFn`, `kit.Progress.ValueFn`, `kit.ToggleGroup`'s `ValueFn`, `SelectedFn` and `Indicator` (a sliding pill with `LayoutID`), and `tela.Preview.Theme` and `ColorScheme`, which win over the App's and `--dark` in `tela snapshot`, `inspect`, `mcp` and `dev`.
- Built-in labels (ADR-251): every text Tela shows by itself (the fallback title bar, message boxes, kit's toasts, the macOS app, Edit and Window menus, the save panel's "Format:") has an ID (`tela.Labels()`) translated by `i18n` catalog keys such as `tela.toast.close`; `tela.Label`, `tela.UseLabels`, `i18n.Formatter.Label`, `kit.Toaster.AriaLabel` and `CloseLabel`. Native message box buttons and macOS menus follow the language.
- looks (ADR-254): `kit.ToggleStyle.IconVariants`; `looks/aqua` tints sidebar glyphs with the accent, draws Sequoia's toolbar search field borderless gray (`looks.Regions.SearchField`) and makes Tahoe dark's destructive text readable (the `destructive-text` token).

- App and desktop (ADR-253): `tela.UseCloseRequest` and `tela.UseQuitRequest` answer a window's close request and the app's quit request inside the component tree, before `App.OnClose`, a Window's `OnClose` and `App.OnQuit`; `desktop.Launch.Source` (`LaunchStart`, `LaunchForwarded`, `LaunchOpened`: macOS opened a link or file with the app); `desktop.AppMenuBar.NativeOnly` (the bar only where it is the app's own, with no window bars elsewhere); `desktop.HandlerRole` and `Association.WithRole` (Editor, Viewer, Shell, None) for schemes and file types; `telatest.Monitors` and `InjectLaunch` with `LaunchOpened`.

### Changed

- Text fields (`Input`, `Textarea`) take text drops by default, as HTML's do; a drop zone that takes the text itself calls `PreventDefault` in `OnDrop` (ADR-253).
- A saved window position is fitted to the monitors present at the next start; `desktop` stores see changes other programs make to their files (merged per key; a key this process changed and has not written wins); app-scoped events (launches, notifications, tray, shortcuts) that arrive before the first frame reach their listeners on every backend (ADR-253).
- A right click, or a Control+click on a Mac, on an unselected list box option selects it before the context menu opens, as Finder does (ADR-247); a context menu opened with Shift+F10 or the Menu key opens below the focused element.
- `CmdOrCtrl` in a kit menu shortcut follows the app's platform keys, not the build machine's; a shortcut written in glyphs (`⌘T`) is announced as its ARIA key shortcuts.
- A trigger's own `Disabled` (`kit.Button{Disabled: true}`) now wins over the overlay's trigger props.
- Numbers and dates use the locale's default numbering system from CLDR 48: `ar-EG` and `ar-SA` give Arabic-Indic digits, as ICU does (ADR-251).
- The fallback title bar follows a `Dir` on the element that is the window's whole content, and a click on it (Wayland) closes an open dialog or popover that closes on outside presses (ADR-252).
- kit: a loading `Button` used as an overlay's trigger opens nothing, from the pointer or the keyboard; a radio menu item with a `Role` panics in dev mode; menu keys must be unique across every submenu level (dev mode).
- Windows menu bars give Chinese, Japanese and Korean labels an appended access key ("ファイル(&F)"), and Cyrillic, Greek, Arabic and Hebrew labels a letter of their own (ADR-252).

### Breaking

- `desktop.Launch.Forwarded` is removed: `Launch.Source` (`LaunchStart`, `LaunchForwarded`, `LaunchOpened`) replaces it and tells a forwarded launch from one the OS opened (ADR-253).

## [0.13.7] - 2026-11-08

Phase 19, Accessibility (ADR-246): screen readers read and operate Tela apps on Linux, Windows and macOS.

### Added

- Accessibility props (ADR-246): `h.AriaLive("polite"|"assertive"|"off")` and `h.AriaAtomic(bool)` for live regions (`Role("status")`, `"log"` and `"alert"` are live without them), `h.AriaKeyShortcuts("Control+S Meta+S")` (dev mode rejects `Ctrl`, `Cmd` and empty keys with the right name), `h.AriaPosInSet(i)` and `h.AriaSetSize(n)` for sets that have only some of their items in the tree (otherwise positions are counted as Chromium does), and `h.AriaLabelFn(func() string)`, a name read when the semantics tree is built, so a `tela.Value` it reads rebuilds nothing. The aria snapshot prints none of them, as Playwright's does not.
- macOS: VoiceOver through NSAccessibility (ADR-246): a Tela window exposes its semantics tree to VoiceOver and every AX client, with roles after W3C Core-AAM, values, text fields with their selection, actions (press, increment, decrement, show menu, focus, set value and selection, expand and collapse, scroll into view), notifications of changes and focus moves, and live-region announcements. Nothing runs until an assistive technology first asks.

- Linux: screen readers (Orca) through AT-SPI. While an assistive technology is enabled (`org.a11y.Status`), Wayland and X11 windows join the accessibility registry: Orca reads their tree (roles after W3C Core-AAM, names, states, text with words, sentences and lines), follows focus, value, text and caret changes, speaks live regions through AT-SPI announcements, and operates the app (activate, focus, check, expand, set text, select, scroll into view). `NO_AT_BRIDGE=1` turns it off.

- Windows: screen readers (Narrator, NVDA) through UI Automation. Elements map to UIA control types after Core-AAM; buttons, checkboxes, text fields, sliders, combo boxes, lists and tabs can be read and operated (Invoke, Toggle, Value, RangeValue, ExpandCollapse, SelectionItem, Selection, ScrollItem, Scroll and Text patterns); focus, name, value and state changes are raised as events, and live regions are announced with UIA notifications. Nothing runs until a UIA client asks for the window.

### Changed

- kit: a menu item's `Shortcut` is announced as its ARIA key shortcuts (`Shift+Cmd+P` is `Shift+Meta+P`); a `MenuRadioGroup`'s `Label` names its group; a `Popover` without `AriaLabel` is named by its trigger, as React Aria's dialogs; the `Toaster`'s region is a polite live region and each toast is named by its title, so a new toast is announced.

## [0.13.6] - 2026-11-08

Phase 18, Font system (ADR-244): no font is in an app's binary unless the app brings it, and text uses the fonts installed on the system.

### Added

- `tela.App.Fonts []tela.Font`: the fonts an app brings, before the system's. `tela.FontData(family, files...)` takes font files in memory (usually `//go:embed`), `tela.FontFS(fsys, family, patterns...)` the files of an `fs.FS` that `fs.Glob` patterns match, read when text first needs the family. `Sans()`, `Serif()`, `Mono()` and `Emoji()` make a font the family of the generic names `ui-sans-serif`/`system-ui`/`sans-serif`, `ui-serif`/`serif`, `ui-monospace`/`monospace` and `emoji`, and `Scripts("Arab", "Hebr")` makes it the fallback for those scripts (the umbrella codes stand for theirs, as in browsers: `Hans` and `Hant` for `Hani`, `Jpan` for `Hani`, `Hira` and `Kana`, `Kore` for `Hang` and `Hani`). The copies of a font share one parse whatever their roles. `Run` returns an error naming a `FontFS` pattern that matches no file before it opens the window; a script code that is not the ISO 15924 code of a script of text panics in dev mode.
- The packages `fonts/inter` (`inter.Sans`, 1.8 MB), `fonts/jetbrainsmono` (`Mono`, 0.6 MB), `fonts/sourceserif` (Source Serif 4, `Serif`, 2.1 MB), `fonts/notoemoji` (`Emoji`, the COLRv1 Noto Color Emoji, 5.0 MB), `fonts/notoarabic` (`Arabic`, 0.8 MB) and `fonts/standard` (`standard.Fonts`, all of them): import the ones an app wants and list them in `App.Fonts`. A font is read and parsed when text first needs it.
- `telatest.Fonts(fonts...)` adds fonts to a mounted app; `telatest.FromApp` takes `App.Fonts`, so `tela snapshot`, `tela inspect` and `tela mcp` render with the package's `var App` fonts.
- Bitmap color glyphs are drawn: CBDT/CBLC and sbix (PNG) strikes, scaled from the closest strike, so the system's emoji fonts work (Noto Color Emoji on most Linux distributions, Apple Color Emoji).
- A new wiki page, Fonts.

### Changed

- Apps no longer embed fonts: the binary of `examples/hello` went from 27.8 to 19.6 MB. Text uses the installed system fonts (on unless the program is a test binary), so an app looks like its OS unless it embeds a font. `tela new` apps use the system's fonts and carry a commented line showing how to embed Inter.
- The theme's font stacks are generic names: `font-sans` is `ui-sans-serif, system-ui, sans-serif`, `font-serif` is `ui-serif, serif` and `font-mono` is `ui-monospace, monospace`, and each generic name (and `emoji`) resolves per operating system to the first installed family of a list (macOS: SF, New York, SF Mono, Apple Color Emoji; Windows: Segoe UI, Cambria, Cascadia Mono or Consolas, Segoe UI Emoji; Linux: the desktop's interface and monospace fonts from the GNOME or KDE settings, which change live, then fontconfig's usual preferences). The system font index loads in the background while the first window opens. `tela inspect --layout` shows `ui-sans-serif` as the `font` of default text instead of `Inter`.
- Tests, `telatest`, `tela snapshot` and `tela mcp` use the app's fonts and then Tela's standard fonts (now with Source Serif 4 as the serif, so `font-serif` draws a serif there), never the system's. No golden changed.
- System font files of 2 MiB or more (emoji, CJK) are mapped instead of read into memory, and bitmap emoji fonts no longer keep a copy of their images: the system's Noto Color Emoji takes 1.7 MiB of heap instead of 22 (ADR-245). On KDE Plasma the desktop's KDE fonts win even when xdg-desktop-portal-gtk is installed.
- Text with no font at all (nothing installed, none embedded, as in a minimal container) draws nothing and the app prints once which package to import.

## [0.13.5] - 2026-11-08

Phase 17, Memory (ADR-240 to ADR-243): an app holds about 30 MiB less in every window, and memory comes back after heavy screens close.

### Changed

- Fonts load each glyph's outline the first time it is drawn, straight from the embedded file, instead of parsing every glyph of every font at start (ADR-243): about 26 MiB less in every app (`examples/hello`: 70 → 43 MiB of heap, 98 → 69 MiB resident), and the fonts are parsed a third faster. Pixels and text layout are unchanged.
- The rasterizer releases the buffers recent frames did not use, and everything but the cached backdrops after a second at rest (ADR-241): after the dashboard's scripted session at 4K the heap goes back to 163 MiB instead of staying at 353 MiB.
- Decoded images (`Img`, `url()` backgrounds and masks, `tela.Assets` paths, `tela.BgImage`, icons) are released once nothing shows them, and decoded again, with the same pixels, when shown again; the most recently used ones are kept up to 4 MiB (ADR-242). Before, path images stayed for the life of the process and the others in caches of up to 256 MiB.
- A window's framebuffer is allocated at its exact size, trimmed half a second after a resize settles, and dropped while the window is hidden (ADR-242).

### Fixed

- A masked layer painted before a backdrop filter in a parallel render could draw before the filter's input was ready, so its pixels could differ from a sequential render.

### Added (development)

- `go run ./internal/testutil/memreport` measures the heap, its peak, the bytes allocated and the resident memory of `examples/hello`, `kit`, `dashboard` and `notes` at x1 and x2, with the live heap split by subsystem, against a checked-in baseline (ADR-240).

## [0.13.4] - 2026-11-07

Phase 16, Platform parity (ADR-230 to ADR-239): input methods on X11 through XIM, touchpad flings and drag images on X11, portal dialogs attached to their Wayland window, WinRT toast notifications with buttons, the Windows menu bar from the keyboard and in dark mode, Windows 11's own caption buttons over an app's title bar, macOS drags from other apps and file promises, and a title bar Tela draws itself where the desktop draws none (GNOME on Wayland). Checked on the owner's Linux machine (Japanese through fcitx5-mozc on X11), a Windows 11 VM and `macos-latest` CI.

### Added

- X11: input methods through XIM (ADR-231). With `XMODIFIERS=@im=<name>` (fcitx, ibus), text fields take Japanese, Chinese and Korean from the input method as on Wayland, Windows and macOS: inline when the server offers on-the-spot preedit, else in the server's own window at the caret. Password fields bypass the input method; dead keys and Compose keep working without one; an input method that quits or restarts does not break typing.
- X11: a touchpad flings when the fingers lift, where the driver reports it (xf86-input-libinput; ADR-232). An `h.Draggable` drag shows its image under the pointer, and a drag with several allowed actions offers `XdndActionAsk` (right or middle button, or Alt).
- Wayland: file dialogs and the other portal requests are attached to their window (xdg-foreign), opening a link or file passes an activation token so the opened app may take the focus, and a window's activation uses the token a notification or tray click brings (ADR-233). A window the compositor suspends (minimized, on a hidden workspace, the screen locked) stops waiting for frames and draws its current state when it comes back.
- Windows: notifications are toasts with action buttons on Windows 10 1809 and later, withdrawn by `CloseNotification` (ADR-235); balloons remain where toasts are unavailable. Notifications the user turned off report `ErrUnsupported`.
- Windows: the native menu bar opens with Alt and F10 and Alt plus an access key (assigned from each label), and is drawn dark under the system's dark mode; its drop-down menus, context menus and tray menus are dark too, through `uxtheme.dll` (Windows 10 1903+, ADR-234, ADR-239).
- Windows 11: `TitleBarOverlay` keeps the system's minimize, maximize and close buttons, with snap layouts, over the app's title bar, restored and maximized, on the bar's own color (`TitleBar.Background`, else sampled from the bar), and reports them in `WindowState.TitleBarControls`; `kit.TitleBar` leaves room for them at the end (ADR-236). On Windows 10 it stays frameless.
- macOS: drops see drags that carry only another app's private types (as `application/x-uti.<type>`), receive file promises from Photos and Mail, and a drag without an image shows the file's or type's icon; a message box without a parent no longer blocks the app's other windows (ADR-237).
- `desktop.Tray.Template` (ADR-237): on macOS the icon is a template image the menu bar tints; ignored elsewhere.
- A fallback title bar (ADR-230, ADR-238): on a desktop whose compositor draws no title bars (GNOME on Wayland), a framed window (neither `Frameless` nor `TitleBarOverlay`) gets a plain one drawn by Tela in the app's theme, with the window's title, minimize, maximize and close in the desktop's button layout, drag, double-click maximize and the window menu; the content is laid out below it (`h-full`, `h-screen` and dialogs see the rest of the window). It hides in full screen and wherever the window has a title bar of its own (an `h.WindowDrag` area, such as `kit.TitleBar`), so apps that draw theirs are unchanged.

### Changed

- Windows: reading a drop from another process gives up after 5 s without progress instead of freezing the window (ADR-234). Tray icons are drawn again at a new display scale, and global shortcuts declared by character follow a keyboard layout change (also on macOS).
- `tela dev` speaks remote protocol 7 (ADR-237): the `tela` command and the app must be built with the same Tela version.

## [0.13.3] - 2026-11-02

Phase 15, the macOS desktop integration (ADR-224 to ADR-228): window control, the traffic lights over an app's own title bar (`TitleBarOverlay`), vibrancy backdrops, the desktop services, one app menu bar with the standard macOS menus and Cmd+Q (`desktop.AppMenuBar`, `tela.App.OnQuit`), drag and drop, global shortcuts, single instance, deep links and file types through Launch Services, the Keychain and the Trash, and `tela build`/`tela run` for a development `.app`. Verified on `macos-latest` CI, where `examples/notes` registers itself and a `tela-notes:` link reaches the running instance; a session on a real Mac is still to come.

### Added

- `tela.App.OnQuit` (ADR-224, ADR-225) runs when the user or the OS asks the app to quit: on macOS Cmd+Q, the app menu's Quit, the Dock's Quit or a logout. Without it every window gets a close request, as before, so an app whose main window has no `OnClose` quits; a close-to-tray app (its `OnClose` hides the window) sets `OnQuit: tela.Quit`, or its own "ask about unsaved changes, then quit".
- `TitleBarOverlay` on `tela.App` and `tela.Window` (ADR-224, ADR-225): the content extends under a transparent title bar while the OS keeps its window buttons over it, as Apple's apps do with the traffic lights. `WindowState.TitleBarControls` is the rectangle the buttons cover, so the app's title bar leaves it free. On macOS the window keeps the system's traffic lights over the content, centered in the height of the app's drag area along the top (`kit.TitleBar`'s), or where macOS puts them without one; the close button asks the app to close, minimize and zoom are the system's, and in full screen the buttons are in the system's auto-hiding title bar (an empty rectangle). Where the OS cannot do this (Windows, Linux) the window is frameless and the rectangle is empty. `Frameless` keeps its meaning; setting both panics with the fix.
- macOS: window control in the `cocoa` backend (ADR-224). Minimize, maximize (zoom), native full screen, always on top, minimum and maximum sizes, positions and activation work, and the window's state comes back to the app (`WindowStateEvent`), so saved windows reopen where they were. Positions on macOS are points from the top-left of the main screen, the same on screens of any scale. A frameless window keeps the system's shadow, rounded corners and resizing from its edges. A custom title bar (`HitCaption` regions) moves the window, and a double click on it does what System Settings says (zoom, minimize or nothing). Child windows stay above their parent and move with it; a modal one disables the parent's window buttons and takes the focus back whenever the parent is clicked. `Backdrop` Mica, Mica Alt and Acrylic show a translucent macOS material behind the window's transparent pixels (window background, under-window background and sidebar).
- macOS: the desktop services in the `cocoa` backend. `tela.OpenURL` and `tela.OpenPath` open links, files and folders (in the Finder); the file dialogs are the native open and save panels, shown as a sheet on the window they belong to, with the filters as file types and a "Format:" menu when there are several; `desktop.ShowMessage` is a native alert (a sheet on its window); `desktop.Tray` is a menu bar item with its menu; `desktop.SetSecret` and `desktop.Secret` keep secrets in the login keychain; `desktop.MoveToTrash` moves files to the Trash, where the Finder's Put Back restores them. Notifications need the app to run from an app bundle: under `go run` they report themselves unsupported and say to use `tela run`.
- macOS: native menus and quitting in the `cocoa` backend (ADR-224, ADR-225). Every Tela app now has the macOS menu bar: the app menu (About, Services, Hide, Hide Others, Show All, Quit) and, until the app sets its own, Edit and Window menus, so Cmd+Q, Cmd+H, Cmd+M and Cmd+C, Cmd+V, Cmd+X, Cmd+Z, Cmd+A work everywhere; Edit's items act on the focused text field exactly as their keys do. The app's own bar (`Desktop.SetAppMenu`, for `desktop.AppMenuBar`) comes after the app menu, its app items (Settings…) go in the app menu, roles are AppKit's own items, and an item's accelerator is its key equivalent (`CmdOrCtrl` is Command): the key chooses the item and does not reach the app as a key event. Context menus (`desktop.PopupMenu`, kit's native context menus) are native. A quit request (Cmd+Q, the Dock, a logout) runs `OnQuit`; an app that quits lets a logout go on and its code after `Run` still runs, an app that stays cancels it, and an unsaved-changes dialog shown from `OnQuit` keeps the request waiting until it is answered. The menu bar's own labels are English for now. A window's own `desktop.MenuBar` stays unsupported on macOS (kit draws it).
- macOS: `desktop.Register`, `Unregister`, `MakeDefault` and `RegistrationStatus` (ADR-228) register the app for its URL schemes and file types, for the current user. The app is its bundle: the scheme or the document type is added to the bundle's `Info.plist` (with a type declaration for an extension no app declares yet), every other key kept, and Launch Services reads the bundle again. Registering makes the app a candidate and never takes another app's default; `MakeDefault` sets it without a prompt. `RegisterApp` registers the bundle with Launch Services and `AppStatus` says whether Launch Services knows the app. The program must run from a bundle made by `tela build` or `tela run`, and the app's ID must be the bundle's: otherwise the calls fail with an error that says what to do (outside a bundle, `ErrUnsupported`).
- `tela build` and `tela run` (ADR-227). `tela build [-o path] [-id ID] [-name NAME] [pkg]` builds the program of a package main for the environment's `GOOS` and `GOARCH`; for darwin (also cross-compiled from Linux or Windows) it wraps it in `<Name>.app`, whose `Info.plist` names the app: the ID (`tela.App.AppID`) and the title, read from the source without running it (also an `App` that a function wraps, as in `tela.Main(desktop.SingleInstance(App))`), or `-id` and `-name`; elsewhere it writes the plain executable. `tela run [pkg] [args...]` builds that bundle in the user cache (`tela/run/<AppID>/<Name>.app`, one stable folder per app) and runs the executable inside it with the terminal, Ctrl+C and exit status; on other systems it builds and runs the program like `go run`. Rebuilding writes only what changed and keeps the keys a running app added to the `Info.plist`. Nothing is signed beyond the linker's ad-hoc signature.
- `desktop.AppMenuBar{Menus, AppItems, OnError}` (ADR-226, on ADR-224's design; Electron's `Menu.setApplicationMenu`) is the app's one menu bar, declared once anywhere in the tree. On macOS it is the menu bar of every window and `AppItems` go in the app menu after About; on Windows it is the bar of every framed window that has no `desktop.MenuBar` of its own, windows opened later included; elsewhere `OnError` gets an error wrapping `ErrUnsupported` and the app draws it. A window's own `desktop.MenuBar` is unsupported on macOS. On macOS an `Accelerator` in the app bar is the item's key equivalent: the key chooses the item and does not reach the app (`CmdOrCtrl+N` is the portable spelling).
- `desktop.Role` and `desktop.MenuItem.Role`, with Electron's names (`RoleUndo`, `RoleRedo`, `RoleCut`, `RoleCopy`, `RolePaste`, `RoleSelectAll`, `RoleMinimize`, `RoleZoom`, `RoleClose`, `RoleEditMenu`, `RoleWindowMenu`, `RoleHelpMenu`): a role item with no `Label` gets the role's English label, and an Edit or Window menu with no `Submenu` gets the standard items. Where the platform only reports a role item (Windows, drawn menus, tests), package desktop performs it: minimize, zoom and close on the window, the edit roles as the focused element's shortcut (Command on a Mac). An item's own `OnSelect` replaces the role. In menus (tray, popup, window bars) too.
- `kit.Menubar` can be the app's bar: `AppMenu`, `AppItems` and `OnAppSelect` (native: `desktop.AppMenuBar`, nothing drawn; else drawn where it is declared), and `MenubarMenu.Role` for the OS's Edit, Window and Help menus.
- `kit.TitleBar` keeps room for the OS's window buttons of a `TitleBarOverlay` window (the traffic lights on macOS: the leading slot starts after them) and draws no controls of its own; `kit.WindowControls` draws nothing there. With no rectangle, nothing changes.
- telatest: `MountApp` applies `TitleBarOverlay` and `OnQuit` (options `TitleBarOverlay()` and `OnQuit(f)` too); `App.RequestQuit()` plays Cmd+Q; `TitleBarControls(rect)` and `App.SetTitleBarControls(rect)` place the OS's buttons, and `PlatformKeys("darwin")` gives overlay windows the Mac's (`telatest.MacTitleBarControls`); `App.AppMenuBar()`, `AppMenuItems()` and `ChooseAppMenuItem(path...)` read and use the app's bar; `WithUnsupported(...)` and `Unsupported(telatest.AppMenu)` play Windows and Linux. The headless desktop has the app bar by default; kit's menus stay drawn unless `PreferNativeMenus()`.
- macOS: drag and drop in the `cocoa` backend. Files from the Finder, text, HTML, images and links from other apps drop on `OnDrop` targets (an `OnDragOver` that calls `PreventDefault` accepts, and the cursor shows copy, move or link as the app and the Option and Command keys choose); an `h.Draggable` element drags its data out to the Finder (files), other apps (text, HTML, PNG, links) and the app's own windows (custom MIME types too), with its picture under the pointer, and `OnDragEnd` reports what the target did. A drag from another app that carries only that app's private types is not seen.
- macOS: global shortcuts, single instance and opened links and files in the `cocoa` backend (ADR-224). `desktop.GlobalShortcut` works without asking for any permission and reports releases too (`OnRelease`); a combination another app holds reports `ShortcutTaken`, and the trigger reads as macOS shows it ("⌃⌥⌘K"). `desktop.SingleInstance` hands a second start's arguments to the running app, which comes to the front. In an app bundle, a link or a file the user opens with the app (from another app or the Finder) reaches `desktop.UseLaunch`, also when it starts the app (then as a launch after the start).
- `examples/notes` on macOS (phase 15's acceptance test): `TitleBarOverlay` instead of `Frameless` (the traffic lights over its title bar; frameless elsewhere), an app menu bar (Settings…, File, Edit, View, Window) declared on macOS, `OnQuit` asking about unsaved files even when it runs in the tray, registration only from its app bundle (`tela run ./examples/notes`), and `TestNotesMacOS`, which builds it with `tela build` and checks the `tela-notes:` registration, a link into the running instance and a second start that forwards its link.
- `examples/notes`: its link scheme is now `tela-notes:` (`tela-notes://new?title=...&text=...`, `tela-notes://open?id=3`) on every platform, because macOS's Notes app owns `notes:` and an app never takes another's association; the old `notes://` links still work as a command-line argument.

### Changed

- `tela dev` speaks remote protocol 6 (ADR-225): the `tela` command and the app must be built with the same Tela version, as with every protocol change.

## [0.13.2] - 2026-11-02

Phase 14, the macOS backend (ADR-220 to ADR-223): a native Cocoa backend without cgo (purego) for macOS 13 or later, with input, a display link, the clipboard, system settings and the IME; `tela dev` in a real macOS window; `looks/aqua` in two designs; one platform flavor for keyboard conventions with the public `CmdOrCtrl()` and `telatest.PlatformKeys`. Verified on `macos-latest` CI, where every example's window matches its headless render pixel for pixel; a session on a real Mac is still to come.

### Added

- `looks/aqua` (ADR-223), the macOS look of the `looks` module, in two designs that an app can mix per part: `aqua.Tahoe` (macOS 26: capsule controls, the toolbar's groups and the sidebar as floating glass, opaque content; the default) and `aqua.Sequoia` (macOS 11 to 15: rounded rectangles, a flat unified toolbar, a plain sidebar). `aqua.Look(opts ...Option)` takes them as options that set every part, and `Controls(d)`, `Chrome(d)` and `GlassContent()` set the controls, the window's frame and glass cards; options apply in order, so `aqua.Look(aqua.Sequoia, aqua.Chrome(aqua.Tahoe))` is a complete look in light and dark. `detect.For("darwin", "")` is Tahoe, and `detect.Look()` on a Mac picks Tahoe from macOS 26 and Sequoia before it (read with `sysctl`, no cgo); `detect.All()` lists both. `looks.Regions` gains `ToolbarSegments`, the class of the toolbar's view switcher, and every look defines the glass tokens (`glass`, `glass-strong`, `glass-selected`, `glass-edge`, `glass-highlight`, `glass-shadow`, `primary-glow`, `control-shadow` and `segment`), which follow the surfaces in the flat looks. The gallery shows Tahoe, Sequoia and a mix (`-look=tahoe|sequoia|mixed`).
- `CmdOrCtrl()` on `tela.KeyboardEvent`, `MouseEvent`, `PointerEvent`, `WheelEvent` and `DragEvent` (ADR-221): the platform's shortcut modifier, Command (`Meta`) on a Mac and `Ctrl` elsewhere, like React Aria's isCtrlKeyPressed. Write `e.CmdOrCtrl() && e.Key == "s"` for a save shortcut that works on every OS.
- `telatest.PlatformKeys(goos)` gives one app another platform's key conventions (text field bindings such as Command+A and Option+Left on a Mac, `CmdOrCtrl`, the aria collections' Command+click and Command+A, and what `Press("ControlOrMeta+…")` presses), so Mac behavior is tested on Linux or Windows; parallel tests with different platforms do not interfere.
- macOS: the native `cocoa` backend (ADR-222), with no cgo: a Tela app on macOS 13 or later opens a real window and draws into it, sharp on Retina displays, instead of needing `TELA_BACKEND=headless`. It adds the `github.com/ebitengine/purego` dependency, used only when building for macOS.
- macOS: the clipboard and system settings in the `cocoa` backend. Copy and paste work with other apps for text, HTML, PNG images (TIFF images from other apps are converted), files and links (as Finder copies them) and custom MIME types; dark mode (`dark:`), the accent color, reduced motion, increased contrast (`contrast-more:`) and the double-click speed follow System Settings, and a change, including an app that sets its own appearance, re-renders the app at once.
- macOS: keyboard, mouse and trackpad input in the `cocoa` backend: keys with their modifiers (Command shortcuts and their releases included), clicks of every mouse button, hover, wheel and trackpad scrolling with Tela's own fling after the fingers lift, a hidden cursor with `cursor-none`, and animations paced by the display's refresh (a display link) that stop using the CPU when idle.
- macOS: `tela dev` shows the app in a real macOS window that stays open across reloads: each new build takes over the same window with its state kept, clicks and keys reach the app, and a build error is drawn over the last good frame.
- macOS: input methods in text fields (`NSTextInputClient`): Japanese, Chinese and Korean input sources compose inline with their candidate window next to the caret, dead keys show their accent until the next key (Option+E, E types "é"), the emoji picker and the character viewer insert into the focused field, and password fields keep input methods off and turn on the system's secure keyboard input.

### Changed

- The examples' shortcuts (`dashboard`'s Ctrl+K and Ctrl+1–3, `notes`' Ctrl+N/S/O and Ctrl+Shift+D, `settings`' Ctrl+S) use `CmdOrCtrl`: Meta alone no longer triggers them on Linux and Windows, and Control alone no longer triggers them on a Mac.

### Fixed

- `tela dev` no longer misses a save made right after a build when it starts watching a new directory (the app's `tela.Assets` directory, or a dependency found by the build): the change used to be dropped and the app was not reloaded until the next save.
- `desktop.MakeDefault` and registration on Linux no longer replace a `mimeapps.list` (or desktop entry) that is a symbolic link they cannot follow, such as a dotfiles link whose file does not exist yet: links are followed as GLib follows them (the target is created if missing), and a loop or an unreadable link is an error that leaves the link alone.
- macOS: a Control+click opens context menus (`h.OnContextMenu`, `aria.UseContextMenuTrigger`, `kit.ContextMenu`), as in Chrome and Safari on a Mac, which matters on a one-button trackpad; it no longer also clicks what it is on. This follows the platform flavor, so `telatest.PlatformKeys("darwin")` tests it on any OS.
- macOS: a two-finger touch on the trackpad that does not scroll no longer breaks the next wheel scroll of a nested scroll container (it could jump to the outer one), and input methods no longer place their composition at the wrong offset after a text field rejected typed text (a field at its `MaxLength`).
- Documentation brought up to date with the code: the README (version, phase table, kit's 37 components, the X11 IME and fling, the layout fixtures), the wiki guides, `docs/llms.txt`, the examples' READMEs and the doc comments that pkg.go.dev shows (`Run` on macOS, theme variables in arbitrary values, `telatest.Render` running frames until the tree is quiet, `tela lint -fix` and `tela icons gen -deprecated` in the usage, `tela snapshot` applying `NativeMenus` and `IgnoreTextScale`). `THIRD_PARTY.md` lists every ported file.

## [0.13.1] - 2026-11-01

Phase 13, desktop integration (ADR-209 to ADR-217): drag and drop with the OS, clipboard data, opt-in native menus, global shortcuts, single instance with links and file types, system settings v2, secrets and the Trash, on Linux and Windows. No public API breaks.

### Added

- HTML drag and drop (ADR-211): `h.OnDragEnter`, `h.OnDragOver`, `h.OnDragLeave` and `h.OnDrop` on any element, with HTML's rules (a drop is accepted when `OnDragOver` calls `PreventDefault`; copy, move and link effects), and `h.Draggable(true)` to make an element a drag source that fills `DragEvent.DataTransfer` in its `OnDragStart`. Elements without `Draggable` keep the drag gesture as before. Drags go through the OS (Wayland, X11 XDND, Win32 OLE), so they work between windows and with other applications. `tela.DataTransfer` holds text, HTML, PNG images, files and custom types.
- System settings v2: `tela.UseHighContrast`, `tela.UseTextScale` and `tela.UseAccentColor`, the `contrast-more:` variant, and the system's text scale applied to `rem` like a browser's default font size (on by default; `App.IgnoreTextScale` turns it off). Linux now reads dark mode, the accent color, contrast, reduced motion and the text scale from the settings portal (before, Linux had no dark-mode detection); Windows adds the accent color, high contrast and the text scale.
- Package `desktop` (ADR-213): the clipboard with every data type (`ReadClipboard`, `WriteClipboard`); `GlobalShortcut`, a component that registers a system-wide shortcut while mounted and reports whether it was bound, taken or refused (Win32 `RegisterHotKey`, the Linux GlobalShortcuts portal, X11 key grabs); `SingleInstance` and `UseLaunch`, so a second start hands its arguments, links and files to the running app and exits; `Register`, `Unregister`, `MakeDefault` and `RegistrationStatus` for `notes:`-style links and file types, per user, never taking another app's association or the default without an explicit call, and usable without a running app; `SetSecret`, `Secret` and `DeleteSecret` in the Windows Credential Manager or the Linux Secret Service; `PopupMenu` and `MenuBar` for native menus where the OS has them.
- Native menus, opt-in (ADR-215): `kit.ContextMenu` and `kit.Menubar` take `Native: kit.NativeOn` (or `kit.NativeOff`) to use the OS menu where one exists, Windows for now (a menu bar only on framed windows), and fall back to the drawn menu elsewhere; `tela.App.NativeMenus` turns them on for the whole app, and a menu's own setting wins. Drawn stays the default. New `aria.ContextMenuTriggerOptions.Intercept` lets a trigger take an opening over.
- `telatest`: drag and drop (`DragTo`, `DragToWindow`, `DropFiles`, `DropData`, `HoverDrag`, `StartDrag`, `DropOn`, `DropOutside`), system settings while mounted (`SetDarkMode`, `SetHighContrast`, `SetTextScale`, `SetAccentColor`…), and the new `desktop` services (`PressShortcut`, `InjectLaunch`, `StoredSecret`, `ChoosePopupItem`, `ChooseMenuItem`, `Registrations`…).
- `tela dev` carries all of it (remote protocol 5, ADR-214): drags, native menus, clipboard data, global shortcuts (kept across reloads, so the portal does not ask again on every save), single instance, secrets and registrations.
- `examples/notes` is phase 13's acceptance test: drop `.txt` and `.md` files (or text) on the window to import them, a Quick note global shortcut (`Ctrl+Alt+N`, with its status in Preferences), one instance that `notes://new?…` and `notes://open?id=N` links and file arguments reach, a "Links and files" section that registers `notes:` and `.md` without taking defaults, and locked notes, encrypted in the library with a key in the system keyring.
- Documentation: a Desktop integration guide in the wiki and on the website, `docs/llms.txt` sections for phase 13 and its tests, `contrast-more:` and the text scale in the Styling guide, the drag and settings helpers in the Testing guide.
- The X11 backend gets a clipboard (it had none, not even for text).
- `desktop.MoveToTrash(path)` (ADR-216) moves a file or folder to the trash (the Recycle Bin on Windows) from any goroutine, and never deletes it: a file the trash cannot take stays where it is, with `ErrUnsupported`. Linux uses the Trash portal, else the freedesktop home trash; Windows uses `IFileOperation` and refuses what it would delete for good. `telatest`: `Trashed`, `FailTrash` and `Unsupported(telatest.Trash)`.
- `examples/notes`: locking a note that was opened from a file detaches it from the file (its path leaves `notes.json`) and asks whether to move the file, which still holds the text, to the Trash. A locked note cannot be saved to a file and never counts as unsaved.
- `desktop.RegisterApp`, `UnregisterApp` and `AppStatus` (ADR-217): on Linux, the app's own desktop entry (`~/.local/share/applications/<AppID>.desktop`, per user, no launcher in the menus, no file types), which the global shortcuts portal needs; written only when called, looking first, and never over another program's entry without `desktop.Replace()`. Scheme and file-type registration share the file. Windows needs no entry and writes nothing. `desktop.ErrAppNotRegistered`. `telatest`: `RegisteredApps`, `HoldAppEntry`, `FailShortcuts` and `SetShortcutUnassigned`.
- `examples/notes` calls `desktop.RegisterApp` at start (in the built program), and Preferences, Shortcuts shows a shortcut the desktop registered without keys (Hyprland) with the `hyprland.conf` line that binds it.

### Fixed

- On Windows, a `desktop` store's write no longer fails when another program holds its file for a moment (an antivirus scanning the file just written, the search indexer): replacing the file is retried for up to a second, as `cmd/go` does.
- On Windows, `tela dev` and `tela mcp` remove the executables of old builds even when Windows still holds one for a moment after its process exited; they retry for up to two seconds, off the supervisor's loop.
- An element whose classes changed its layout (`flex` to `flex flex-col`, `grid` to `flex`) in the same update in which a child's own structure or an image child's size changed (a first child wrapped in a new `Div`, for example) kept its old layout until something else touched it; it is now laid out as a fresh mount would be.

## [0.13.0] - 2026-10-31

The work between phases 12 and 13, released so the new website's docs and landing page match the version `go install …@latest` gets (ADR-208): ADR-205's `tela.Node` change, the `looks` module, the consolidated examples, `kit` and engine improvements, and the website.

### Added

- The project website, `https://telaui.dev` (ADR-206): the guides and API reference of the wiki with search, light and dark themes and checked links, built from `docs/wiki` and published with each release's docs. The Theming guide's link to theme variables pointed to an anchor that does not exist; it now points to their section of the Styling guide.
- The website's landing page and Tela's logo (ADR-207). The page has the install steps with OS tabs and a prompt for coding agents (`https://telaui.dev/llms.txt` now serves `docs/llms.txt`), the counter beside its window, tabs of Go code and the PNG `tela snapshot` makes of it, one terminal for the snapshot, inspect, lint, mcp and dev loop, a carousel of the example apps, and a comparison with Fyne, Gio, Wails and Electron where every cell cites its source. The logo is a manila punched card with a hollow T, one file for light and dark pages, redrawn for small sizes; the README shows it, and the site uses it for the header, favicons and the social card. The README's status and its `tela inspect` example were out of date and are fixed.

- `tela lint -fix` applies the fixes a rule can make safely, and two rules come with ADR-205: `fragment` (a `Fragment(x)` around a single node or component that is no longer needed; it is reported only where removing it type-checks and keeps the child's state) and `prop-node` (a `Prop` where a `tela.Node` is expected, which compiles but panics when used). The repo's 92 redundant wraps were removed with it; `docs/llms.txt` and the wiki no longer tell you to wrap a component.

- The theme's own CSS variables work inside arbitrary values (ADR-202): `var(--color-<token>)` (custom tokens too, with the light or dark value of the element's scheme), `var(--radius)`, `var(--radius-*)`, `var(--spacing)` and `var(--x, fallback)`, in colors, opacity modifiers, gradients and their stops, shadows, lengths and `calc()`; also the `bg-(--color-primary)` shorthand. An unknown token is an error with a suggestion; an app's own variables are still not supported. The dashboard's goal ring now follows the theme's primary color.
- `divide-x`, `divide-y`, their widths and `-reverse`, `divide-<color>` and `divide-solid|dashed|dotted|double|none`, following Tailwind v4 (every child but the last; a child's own border classes win) and compared with Chromium (ADR-203).

- `kit.Plain`, a variant of `kit.TitleBar` and `kit.WindowControls` for apps with a design of their own (ADR-201): the platform's arrangement and glyphs (Windows, GNOME or macOS, chosen by the new `Look` field or the running platform) with no background, border or outline of its own, and quiet ghost window buttons in the theme's colors. `examples/notes` uses it, and the kit gallery's Title Bar page shows it.

- `kit.Table.RowHeight` makes a table virtual (ADR-199): only the rows in view are built, on an `h.VirtualList`, so a frame that rebuilds the page costs the same with 240 or 100,000 rows (about 1.2 ms where a plain 2000-row table took 59 ms). New `h.AriaRowCount` and `h.AriaRowIndex`, which a virtual table sets. Sticky columns are not supported in a virtual table yet.

- `aria.ComboboxOptions.AutoFocusFirst`: while the list is open and nothing is highlighted, the first item is, on opening and after each change of the text, so Enter chooses it (ADR-198).

- New module `github.com/kuronosu/tela/looks` (ADR-197), separate from the core like `icons/lucide`: the looks of Windows 11, GNOME and KDE for `kit`, each in light and dark. A `looks.Look` is a `tela.Theme`, a `kit.Style` and the classes of the window regions kit has no component for (`Regions`: toolbar, location bar, sidebar, content, details pane, status bar); `win11.Look()`, `adwaita.Look()` and `breeze.Look()` return one, and `detect.Look()` picks the running desktop's. `looks/gallery` shows kit's controls in each look and switches between them at run time.

### Changed

- **Breaking:** `tela.Node` is now the interface every renderable implements, `interface{ Build() Node }` (ADR-205). A struct component such as `kit.Button{...}` is a `Node`, so a function, a `Build` method or a `Map`/`Cell` callback declared to return `tela.Node` can return it directly, with no `Fragment(...)` around it; `return If(...)` works too. Elements stay functions (`Div(...)`) and components stay structs; `tela.Component` stays as an alias of `Node` and `tela.Child` is unchanged. Core's benchmarks and allocations are unchanged. Migration:

  | Before | After |
  |---|---|
  | `tela.Node{}` | `nil` |
  | `n.IsZero()` | `n == nil` |
  | `n.Key()`, `n.String()` | removed |
  | `case tela.Node:` in a type switch | also matches struct components and props |
  | a generic union `~func(int) tela.Node \| ~func(int) tela.Component` | `func(int) tela.Node` (`h.Range` and `h.VirtualList` take it) |
  | `n1 == n2` on two Nodes | may panic for non-comparable struct components (`== nil` is safe) |
  | a Prop returned where a Node is expected | compiles, and panics when used, naming the place |
  | `func Preview() tela.Component` | `func Preview() tela.Node` (one form, always mounted as a component; a nil result renders nothing) |

- A paint records again only the layers whose content changed (ADR-204), with the same pixels: a hover, a color transition step or a one-element change used to record every layer of the window (359 on the kit gallery's Calendar page, now about 2; a hover there goes from 1.45 to 0.41 ms). The dashboard's board cards fade their colors again. `TELA_CHECK_LAYERS=1` compares every partial frame with a full recording.

- The CPU renderer keeps the output of a backdrop filter between frames while what lies behind it is unchanged (ADR-200), with the same pixels as before: the dashboard's median frame at 1080p goes from 15 to 4.7 ms at scale 1 and from 48 to 11 ms at scale 2.

- `examples/settings` is now **Darkroom**'s Preferences window (ADR-195): five sections (General, Develop, Export, Safelight, Account), a form that is one comparable value, validation that disables Save, Discard and sign-out confirmations, a theme and an accent applied on Save, and a dark-room voice, built by an LLM (Claude Sonnet) from `docs/llms.txt` and the prompt in its README in two render iterations. It replaces the previous `examples/settings` and `examples/llms/settings`; `docs/images/settings.png` shows it, with new goldens and behavior tests.
- `docs/llms.txt`, from what that experiment found: `kit.AlertDialog`'s `Title`, `Description`, `Cancel` and `Action` are components, not strings; an explicit `App.ColorScheme` overrides `tela snapshot --dark`; the fields of `tela.Preview` and a recipe for state previews (and `--size` to see below the fold); `kit.UseToast()` returns a `kit.ToastHandle`; a `kit.Field` wraps one form control, not an overlay trigger, with the "label + button" row pattern; where to find Lucide names. Its compact settings screen (section 7) is now a block of its own, which `internal/gen/llmsdoc` type-checks, lints and mounts headlessly in dev mode instead of comparing it to an example.

- The Counter example has a new design: a stone card with a "COUNT" label, a large number and a full-width dark button, in place of the gradient card. It applies to `examples/counter`, the README and wiki snippets and image, and the app that `tela new` creates (480x400 window, test clicks Increment).

- The `login` example has a Create account mode (ADR-195): the "Sign up" link turns the card into the longer form (display name, e-mail, password with a strength meter, a bio bound with `BindValue` and a `TextFn` counter, terms, a submit button that waits until the form is valid, the same fake request and a confirmation), and "Sign in" turns it back. Its goldens, aria snapshots and tests include the new mode; the show/hide password button has a tooltip and the "Sign up" link an accessible name that says where it goes.

- The `kit` gallery opens on an Introduction page (ADR-195): a hero in the spirit of `examples/hello` (an eyebrow, a very large headline, a tagline, a hairline), what kit is, a small program that uses it and a button for each component that opens its page; it is made of theme tokens only, so it follows Dark mode and the Rounded style. The header has a Language menu (English, Spanish, Arabic, each named in its own language) that sets the locale and the direction of the whole window, so every page can be seen in Spanish and in right-to-left Arabic; the date pickers, calendars, dialogs and alert dialog take their English defaults from the catalogs. A new Internationalization page shows catalog messages with arguments, plurals (a counter walks Arabic's six categories), an ordinal, nested keys and the formatter's numbers, percentages, dates, times and lists. New previews: `Introduction`, `Internationalization` (and `Internationalization es`, `Internationalization ar`) and `Gallery Arabic`.

- `examples/notes` has a new design, "Graphite" (ADR-195): a rail with All notes, Pinned and Unsaved, the folders and the `#tags` found in the text; a column of note cards with search; and the editor with a title of its own, a folder menu, a pin, a delete button and a status line. With no note open the pane is a grid of cards. The light scheme is hello's stone and the dark one graphite, with an amber accent the Preferences window can change, along with the theme, line spacing and list previews. Notes gain a title, a folder, a pin and a modification date (libraries of the previous version still load); a deleted note can be restored from the toast. The app icon is the new amber badge, and `docs/images/notes.png` shows the new screen.


- `examples/dashboard` has a new design, "Frosted graphite" (ADR-195): three fixed glass panes (rail, main, Pulse) over a calm dune wallpaper with one amber accent, in light and dark. Overview (a headline figure with metric tabs and 48 spring bars, four figures with sparklines, latest orders, a goal ring, traffic and activity), Tasks (a sortable table and a board with drag and drop, card menus, edit, new and delete dialogs, a sprint strip) and Orders; a command palette (Ctrl+K) and tooltips built directly on `aria` hooks; Ctrl+1/2/3 switch views. `docs/images/dashboard.png`, `dashboard-dark.png` and `dashboard-palette.png` show it. Its frame times are in the README; it is heavier on the CPU than the page it replaces, as phase 16 expects.

### Fixed

- A deferred layer (a modal, a card with an opacity or transform animation) inside a scrolling area was recorded again on every scroll frame that moved the area's interest rect, although its list does not depend on it: a frame of such a scroll goes from 0.43 to 0.10 ms.
- Animation steps are now seen by the partial recording of ADR-204 through the same comparison of every `ComputedStyle` field as any restyle, instead of a special case inside the animation code, so an animated property that painting reads can no longer leave a stale layer.

- The backdrop-filter cache (ADR-200) could draw a wrong blur under stacked glass panes: a filter planned as a cache hit missed at draw time (its region was grown by an earlier filter, or it was under a mirroring transform) and was recomputed from pixels the incremental render had not made exact. The planning now checks the whole cache key and binds what is drawn from the cache.

- A virtual `kit.Table` (`RowHeight`) keeps its header and footer aligned with the rows when the scrollbars take layout width (classic scrollbars, the Windows look), left to right and right to left.
- `tela lint`'s `fragment` rule no longer offers to remove a `Fragment` around a single node when the same variable or the function's other returns hold a `Fragment` of several (declared with `var`, `:=`, assigned in a branch or a switch, or captured by a closure): the child would remount when the form changes.

- Dev mode no longer reports a duplicate `ID` when an element takes the place of another with the same ID in one build, such as an input replacing another inside a `kit.Field` that keeps its ID (Darkroom's General and Account sections): the check runs after the build, when the old element is gone. Two elements mounted with one ID are still reported.

- Damage under a `backdrop-blur` (or any backdrop filter that reaches beyond a pixel) no longer grows by the filter's reach when what changed is painted above the filter, such as content moving inside a glass pane: only a change behind the filter does (ADR-200). A card dragged in the dashboard's glass pane repaints its own area instead of about twice it.

- `aria.UseCombobox` consumes Escape only when it used it (closed a list that can close, or reverted the text): a command palette whose list is always open now closes from the keyboard, and reverting the text of a selected item no longer also closes the enclosing dialog (ADR-198).

- `desktop.UseSetting`, `UseStoreSetting` and `Store.Get`: the elements of a stored slice, array or map start from zero values instead of inheriting, by position, the fields of the default's elements that the stored JSON leaves out (an `omitempty` field cleared by the user came back after a resync). Struct fields missing from the stored value still keep the default's.
- `tela lint` learns the custom theme tokens set through a helper function (`set("gold", ...)` where the helper assigns `t.Colors[name]`), not only constant-key assignments.

### Removed

- The examples `board` and `aria` are gone, merged into `dashboard` (ADR-195): the board's model, drag, menu, dialog, bench and damage tests are the dashboard's board tests, and the behaviors `examples/aria` tested that the `aria` package did not are tests of a hooks-only screen in `aria/screen_test.go` (tab order, menus, combobox, dialog, pointer, damage, idle, aria snapshot). `docs/images/aria*.png` and `board.png` are removed.

- The example `native` is gone (ADR-195, ADR-197): its three looks are the `looks` module, and its file explorer is replaced by the `looks` gallery; `docs/images/native-*.png` are replaced by `docs/images/looks-*.png`.

- The example `llms/settings` is gone (ADR-195): its screen stays in `docs/llms.txt` (section 7) and its Lucide subset is `examples/settings/lucide`.
- The example `i18n` is gone, merged into the `kit` gallery (ADR-195): its catalogs are `examples/kit/locales`, and its framework checks (plural categories, formatter output, kit's defaults from the catalog, the calendar of each language, the window mirrored for Arabic, aria snapshots) are tests of the gallery's Internationalization page and Language menu.
- The example `signup` is gone, merged into `login` (ADR-195): its fields and tests live in the Create account mode of `examples/login`, and `docs/images/signup.png` is replaced by `docs/images/login-create-account.png`.
- The examples `pricing`, `motion`, `layout`, `virtuallist` and `shapes` are gone (ADR-195). What they tested is covered by package tests and godoc Examples: frames of `Presence`, drags with `Animate`/`Velocity` and `UsePresenceTween` in `anim_frames_test.go`, layout animation frames in `h/layoutanim_frames_test.go`, `VirtualList` goldens in `h/virtual_golden_test.go` with new `ExampleOverscan` and `ExampleElementRef_ScrollToIndex`, and the full-page paint golden in `h/paint_showcase_test.go`.
- The example `text` is gone (ADR-195). Its content (mixed-script paragraphs, a monospace block with ligatures, truncate and line-clamp, decorations, an inline box, tabular figures) is a golden of `h` elements, and its selection of Arabic text a golden of a right-to-left field in `internal/core`; the rest is covered by the tests of `internal/text` and `internal/core`.
- `tela snapshot` no longer renders a package that only defines `func Scene(w, h float32) *gfx.DisplayList`, the phase-1 contract, which could not be used outside the Tela module (ADR-196). Define `Preview`, `Previews` or `App`.

## [0.12.6] - 2026-10-29

### Fixed

- `tela dev`: the app's clock (`Now`) no longer reads earlier than the time of the frame it is drawing when the machine is loaded (the remote backend estimates the host's clock; it now never goes behind the last frame time).
- Tests: `TestDebounce` of the `tela dev` watcher retries a burst of writes that a loaded runner stalled (it then rightly saw two bursts).

## [0.12.5] - 2026-10-29

CI is green again (tests and module metadata only; no change to the framework's behavior).

### Fixed

- `icons/lucide`: its `go.mod` and `go.sum` list `godbus/dbus`, which the Linux desktop services of Tela need, so the module builds and tests on its own.
- Tests: the ones that need what Wine lacks (AF_UNIX sockets for `tela dev`'s remote host, Windows file-change and rename semantics) are skipped only under Wine; the Win32 pointer tests move the real cursor off their window; the Win32 tests that depend on the shell (common dialogs, notifications, the file-dialog modal check) run with `TELA_LIVE=1`, like the Linux live tests; the `examples/player` and remote-clock tests no longer depend on timing; the Wayland live tests find their window on sway as well as Hyprland and skip when no seat has a keyboard; `TestDPIChanged` works at any monitor scale.

## [0.12.4] - 2026-10-29

Fixes from the codebase review of 2026-10-29 (`docs/reviews/2026-10-29.md`).

### Added

- `telatest.App.LayoutJSONOf(locator)`: the layout tree of one element's box, in the shape of `LayoutJSON` (ADR-194). The `inspect` tool of `tela mcp` uses it for a `ref`, so it returns that element's box instead of guessing it from its bounds and role (with a module on an older Tela it returns the whole layout and the element's bounds).

### Changed

- `rgb()`, `rgba()`, `hsl()`, `hsla()`, `oklch()` and `oklab()` in arbitrary values follow CSS Color 4, the grammar SVG colors already used (ADR-193): mixed separators (`rgb(1, 2 3)`, `rgb(1,2,3 / 0.5)`), empty arguments, mixed numbers and percentages in the comma form, `hsl()` with commas but without `%`, and commas or an alpha without `/` in `oklch()`/`oklab()` are errors, and `none` is accepted in the space form. An HSL channel that falls exactly between two 8-bit levels can round one level differently.
- The hint for a package without `Previews` ends the same way in `tela snapshot`, `tela dev` and `tela mcp`.
- One double-click rule for content and for title bars the app draws (ADR-192): on Windows, `OnDoubleClick` and word selection follow the user's double-click time (they were fixed at 500 ms); on Wayland and X11 a double click on a drawn title bar uses the content's 500 ms and 5 px (it used 400 ms and 4 px). Touch keeps 300 ms and 100 px.
- X11: the resize band of a frameless window is 5 logical pixels, as on Wayland (it was 6), and in a window too small for both bands the nearer side wins.

### Fixed

- Handlers of `InputEvent`, `ChangeEvent`, `CompositionEvent`, `SelectEvent` and `SubmitEvent` passed to `UseCallback` no longer allocate on each call (they went through reflection; ADR-190).
- `tela mcp` gives a ref to an element whose name is `/`.
- `tela mcp` actions on a ref to a text that has since been removed report the node as gone instead of acting on its parent element.
- Errors of color functions in arbitrary values name the real problem (an empty or doubled alpha after `/`, commas in `oklch()`) and their examples parse (the `hsl()` one did not).
- An unknown `aria-[sort=…]:` or `aria-[current=…]:` variant no longer suggests itself or another token that has no variant (`aria-[current=false]:` was offered as the fix for `aria-[current=false]:`).

## [0.12.3] - 2026-10-28

### Changed

- Less work per frame (a codebase-wide cleanup, no change in output): a `Textarea` repaints only its visible lines, and with a selection only the selected lines (selecting all of a long text repainted the whole text once per selected line); events no handler listens to (pointer moves with no handlers) no longer allocate; animated boxes no longer copy their whole style every frame; the damage tracker and the window framebuffer (during an interactive resize) reuse their buffers; shaping reuses the paragraph's grapheme segmentation and font candidates for each run.

### Fixed

- The wiki's API reference prints the constants of a type aliased from an internal package with their comments in place (`tela.ColorScheme`, `tela.MouseButton`, `telatest.HitKind` and others had blank lines inside their comments, or the comments after the closing parenthesis, some of them dropped).

## [0.12.2] - 2026-10-28

### Fixed

- A `Textarea` whose lines do not wrap (`text-nowrap`, `whitespace-pre`, `whitespace-nowrap`) scrolls horizontally, as in Chromium: long lines were clipped at the right edge (`examples/notes` with word wrap off). The wheel with Shift and a touchpad scroll it, the caret stays in view while typing and with Home, End and the arrow keys, a selection drag autoscrolls sideways, and with classic scrollbars the horizontal bar takes its gutter. Clicking into a scrolled, unfocused field no longer scrolls it back to the start first (ADR-188).

## [0.12.1] - 2026-10-28

### Added

- `telatest.NoServerDecorations()` (and `headless.Options.NoServerDecorations`): a fake window manager that draws no title bars, as GNOME on Wayland, so every window reports `ClientSideDecorations` and a test can check the app draws its own.

### Fixed

- Linux tray menus: a changed label or check state of an item that keeps its place (a "Show"/"Hide" item following the window) is sent with `ItemsPropertiesUpdated`; GNOME's AppIndicator extension rereads only the menu's structure on `LayoutUpdated` and kept showing the old label.
- `examples/notes`: the Preferences window had no title bar on GNOME (Wayland draws none there), so it could not be moved or closed; it now draws a `kit.TitleBar` when the window reports `ClientSideDecorations`.

## [0.12.0] - 2026-10-28

### Added

- Multiple windows, declaratively: `tela.Window{Title, Width, Height, MinWidth…, FixedSize, Frameless, AlwaysOnTop, Modal, Hidden, Icon, RootClass, Placement, OnClose, Root}` opens a window while it is mounted and closes it when it unmounts; state and context flow into it, and a `Modal` window blocks input to the window it is declared in (ADR-178, ADR-180).
- `tela.UseWindow()` returns a handle of the component's window: `Minimize`, `Maximize`, `Unmaximize`, `ToggleMaximize`, `SetFullscreen`, `Hide`, `Show`, `Focus`, `Close`, a reactive `State()` and `Placement()` (ADR-180).
- `tela.App` gains `MinWidth`, `MinHeight`, `MaxWidth`, `MaxHeight`, `FixedSize`, `Frameless`, `AlwaysOnTop`, `Hidden`, `Icon`, `Placement` and `OnClose func(tela.WindowHandle)`; with `OnClose: func(w tela.WindowHandle) { w.Hide() }` the app keeps running with its window hidden (close to tray). A nil `OnClose` quits as before (ADR-180).
- `tela.Quit()`, safe from any goroutine; `tela.OpenURL(url)` and `tela.OpenPath(path)` open the default application (ADR-180).
- Custom title bars: `h.WindowDrag()` marks a drag region (its buttons, fields and other interactive descendants stay clickable; `h.WindowNoDrag()` opts out), `h.WindowControl(tela.WindowMinimize|WindowMaximize|WindowClose)` makes a button a window control. Windows answers them natively (Aero Snap, snap layouts on the maximize button), Wayland and X11 through the compositor and window manager (ADR-180).
- New package `desktop` (ADR-181): file and folder dialogs (`OpenFile`, `OpenFiles`, `SaveFile`, `PickFolder` with `Filter`, `Directory`, `DefaultName` options), `ShowMessage` (native on Windows, drawn by Tela as a modal window elsewhere), `Notify` with actions, a declarative `desktop.Tray` with a menu, per-app `ConfigDir`/`DataDir`/`CacheDir`/`StateDir`/`LogDir`, a JSON settings store with change events and the `UseSetting` hook (a field missing from the stored value keeps the default's, slices and maps are replaced whole; a file that cannot be read is never overwritten), and persisted window placement (`PersistApp`, `SavedWindow`, `UseSavePlacement`).
- `kit.TitleBar` and `kit.WindowControls` for frameless windows, in Windows, GNOME and macOS looks chosen by the OS or a `Variant`; a gallery page (ADR-182).
- `telatest` for several windows: `app.Windows()`, `Window(title)`, `WaitForWindow(f)` return an `*App` scoped to one window; window state and actions through the fake window manager, modality, title-bar hit regions, `ExpectQuit`; `MountApp` applies the window fields of `tela.App`; `telatest/desktop.go` answers dialogs and message boxes and clicks notifications and tray items (ADR-183, ADR-181).
- `tela dev` forwards the new window options, window control, hit regions and desktop services; child windows, trays and notifications survive reloads, and a window closed to the tray stays hidden (ADR-184).
- Platform: window state (minimize, maximize, fullscreen, hide, always on top, size limits, position where the OS allows it, icons), frameless windows with resize edges, parent and modal windows, Wayland session restore (`xdg-session-management-v1`), and the desktop services the coming `desktop` package uses: file and folder dialogs (XDG portal, common item dialogs), message boxes (Windows), notifications (`org.freedesktop.Notifications`, balloons) and tray icons (StatusNotifierItem, `Shell_NotifyIconW`) (ADR-179). New dependency: `github.com/godbus/dbus/v5` (Linux).
- Example `notes`: a frameless plain-text notes app with `kit.TitleBar`, native open and save dialogs, a Preferences window whose settings both windows share (`desktop.UseSetting`), a library in the app's data folder, a tray icon whose menu follows the window, close to tray, a question before quitting with unsaved files, a notification on save and remembered placement of both windows; goldens and behavior tests.
- `docs/llms.txt` has a section on windows and desktop services, and the wiki a "Windows and Desktop" guide and a `desktop` API page; Go blocks of one package in `llms.txt` compile together.
- A hidden or minimized window keeps building and running its effects without drawing, so a tray menu follows a hidden main window, a window opens from it, and timers and setting changes reach it; it is drawn in full when shown (ADR-185).

- Windows 11 look: `TitleBar: tela.TitleBarColors{Background, Text, Border}` colors a window's native title bar and border, and `Backdrop: tela.BackdropMica` (`BackdropMicaAlt`, `BackdropAcrylic`, `BackdropNone`) gives it the system material, in the title bar and, where the root has no background, in the content. Fields of `tela.App` and `tela.Window`, applied on change; Windows 10, Linux and headless ignore them; `tela dev` forwards them (protocol 4); `telatest` records them (`app.TitleBar()`, `app.Backdrop()`). A frameless window with a backdrop may lose the snap layouts flyout. The `notes` Preferences window is Mica (ADR-187).

### Fixed

- Wayland: a hidden window shown again stayed invisible on Hyprland, which sends no configure to a surface that commits again after an unmap; hiding now destroys the window's `xdg_toplevel` and `xdg_surface` and showing creates them again, as GTK and Qt do (ADR-186).
- Windows: a window is painted again from its retained copy when the OS discards what it shows (a reconnected remote session, a display, theme or DWM composition change, resume from sleep); the retained copy is always opaque.

## [0.11.0] - 2026-10-26

### Changed

- A `func Preview() tela.Node` is mounted as `tela.C(Preview)` by `tela snapshot`, `inspect`, `dev` and `mcp`, so it may use hooks itself; it panicked with "called outside a component build". `tela inspect --layout` names `Preview` as the root's component (ADR-175).

### Added

- `telatest`: `Right()` makes `Click` and `ClickAt` use the secondary button (Playwright's `button: 'right'`), so a test opens a context menu with `app.Click(area, telatest.Right())`; `app.Tap(loc)` taps with a touch pointer and `app.LongPress(loc)` holds a touch past the long-press threshold (ADR-170).
- `tela.UseTimeout(d, f, deps...)` calls `f` once, `d` after the frame that shows the component, on the frame clock like `UseInterval`; a new `d` or new dependencies restart it, `d <= 0` cancels it (ADR-171).
- `h.AriaCurrent("page")` (`page`, `step`, `location`, `date`, `time`, `true`), the `aria-[current=page]:` class variant and `telatest.Current(value)` for `Expect`; like Playwright, the aria snapshot does not print it (ADR-171).
- `tela lint [-json] [-tests] [packages]` checks the source statically with the runtime's own rules and suggestions: unknown classes (in `h.Class`, kit `Class` fields and recipes, `ClassAliases`), roles, ARIA tokens, `h.Dir`/`h.Type`/`tela.Ease` values, duplicate keys, lists without keys, and React's rules of hooks; only constant values are checked; `//tela:ignore <rule>` silences a line. CI runs it on the repository (ADR-173).
- `tela mcp [pkg]`: a Model Context Protocol server over stdio that keeps the package's screen mounted headlessly for an agent, with Playwright MCP's model: `snapshot` (the aria snapshot with `[ref=eN]`), `screenshot`, `click`, `hover`, `fill`, `press`, `scroll`, `drag`, `resize`, `open` (another preview, dark, size), `wait`, `inspect` and `lint`. It rebuilds when the sources change, returns compile errors and lint findings without losing the last good screen, and reports the dev-mode warnings of each call (ADR-174). For Claude Code: `claude mcp add tela -- tela mcp ./myapp`.
- `telatest`: `App.Resize`, `App.SetScale` and `App.LayoutJSON` (ADR-174).
- `docs/llms.txt`: the whole guide an LLM needs to build Tela screens (the API, the kit catalog, the `tela mcp` loop, a complete settings screen in `examples/llms/settings`, the common mistakes); a test type-checks and lints every Go block in it against the current API and checks that it names every kit component (ADR-177).
- Examples `login` (a sign-in card with a brand panel, `kit.Field` errors, a show/hide password button, a spinner on `tela.UseTimeout`, a wrong-password alert) and `chat` (a messaging app: one reducer, `h.AriaCurrent` on the open conversation, a virtualized message list scrolled to its end, a growing composer, a typing indicator and a reply on `tela.UseTimeout`), with goldens and behavior tests.
- `kit.Field.ControlAfter` puts the control after the label and description of a horizontal field, as shadcn's switch rows do, and `kit.FieldSet` (shadcn's FieldSet and FieldLegend, with `LegendVariant` `legend` or `label`) groups fields under a legend that names a `RadioGroup` or `ToggleGroup` inside it. `examples/settings` uses both; its pixels are unchanged (ADR-172).

### Fixed

- `//tela:ignore class, key -- reason` ignores both rules, and `//tela:ignore -- reason` every rule; only the first name was read (ADR-173).
- The `tela mcp` `click` tool with `x`, `y` and `double` double-clicks (it sent two single clicks); a ref no longer passes to an element that has a ref's old name; after a rebuild that fails to mount, the session keeps describing the running screen; JSON-RPC batches are answered in one array, and the server answers pings while tool calls wait.
- A dev-mode hook-order message that swapped `tela.UseTimeout` and an aria component's timer named the same hook twice; outside dev mode such a swap with `UseInterval` reused the slot silently.
- `tela mcp` says in which color scheme the screen was mounted (`mounted in dark mode`); it said "light" after the app had switched itself to dark with `tela.SetColorScheme`.
- `tela mcp /path/to/app` works when the client starts the server outside the app's module (Claude Desktop starts it in `/`): a directory argument becomes the working directory.
- `ScrollTo`, `ScrollBy` and `ScrollIntoView` called from a `tela.UseLayoutEffect` use the layout of that frame: on mount they did nothing, and after content grew they landed one item short, though `UseLayoutEffect`'s documentation shows that idiom. `ScrollIntoView` and a focus reveal reach an element mounted in the same frame (ADR-176).
- An `absolute` or `fixed` inline element (`Span`, `A`, `Strong`…) is blockified as in CSS (an `inline-flex` one is a flex box), so a status dot made with a `Span` draws like a `Div`; an absolutely positioned box among a paragraph's text no longer splits its lines, and `truncate` and `line-clamp` keep working beside it (ADR-176).

## [0.10.4] - 2026-10-26

### Changed

- A press outside an overlay with the secondary or middle mouse button dismisses it, as a primary press does (Radix's rule): a right click outside an open context menu, dropdown, popover or dismissable dialog closes it. A right click elsewhere on a context-menu area closes the menu and opens it again at the new point, focused; one in another area opens that area's menu (ADR-167).
- `text-balance` and `text-pretty` break lines as Chromium does; they wrapped greedily. The signup quote and wrapped tooltips are balanced (ADR-166).

### Fixed

- A slow mouse click (held over 500 ms) on a button inside a `kit.ContextMenu` area no longer loses its click to the area's long press, which is now recognized for touch and pens only; a pen held down opens the menu. A touch or pen long press elsewhere on the area of an open context menu moves the menu there instead of closing it at the release (ADR-167).
- When the focused element inside a modal dialog (any scope that contains the focus) unmounts, the focus moves to the dialog instead of nowhere, so Escape, shortcuts and Tab keep working; a layout effect that focuses another element in the same commit (a wizard's next step) is the only focus change, and the dialog's focus does not scroll (ADR-168).
- `invalid:` no longer matches read-only or disabled fields, as CSS `:invalid`; disabling an ancestor updates `read-only:` and `invalid:` of the fields inside it (ADR-169).
- Wayland: scroll events from seat version 8 compositors carry the time of their frame. It was 0 or stale, so the wheel latch never timed out: a wheel notch long after the last one kept scrolling the container scrolled before until the pointer moved.

## [0.10.3] - 2026-10-25

### Fixed

- An overlay that flips to its other side in the frame it opens is restyled completely in that frame: classes of the new side that change inherited text styles or `display` reach its children and fields, a text color function is counted once, and an overlay holding a `VirtualList` restarts its entrance from the right side; a placement published again in the frame it was already published in is applied in that frame (ADR-164).
- Keyboard navigation in a scrolling menu no longer jumps back to the first item when the mouse rests over the menu (the leave events that scrolling fires under a still pointer no longer clear the highlight); a controlled `ColorPicker` or `ColorInput` shows the new code in the frame of a drag move, not one frame later; a bad paste in the hex field during a drag restores the current code (ADR-162, ADR-164).
- An `Input` with a zero-percentage height (`h-[0%]`, `h-[calc(0%+20px)]`) places its text as Chromium does (ADR-159).

## [0.10.2] - 2026-10-25

### Added

- `kit.ColorInputStyle` gains the recipe parts `Code` and `CodeAlpha`, the classes of the color code on a `ColorInput`'s button (ADR-162).

### Fixed

- Calendar pages are fast: scrolling a page of `kit.Calendar`s or `kit.RangeCalendar`s took 90–190 ms per frame (up to 530 ms) and takes 2–8 ms, because scrolled content painted in many chunks (every `relative` box) is shifted instead of damaged box by box, and many damage rectangles are merged in linear time; tables scroll faster too. A text whose only change is its color is repainted without shaping it again or laying out the page. A calendar rebuilds only the day cells whose state changed (ADR-161).
- `kit.ColorInput`: the code on the button and the hex field of the picker follow a drag live, controlled or not, without rebuilding the picker; a value being typed in the field is not overwritten. The button keeps one width whatever the color (ADR-162).
- Menus (`kit.ContextMenu`, `DropdownMenu`, `Menubar`) and `kit.Select` no longer scroll or cut their content when they fit within 10 px of the window edge: they open on the side where they fit, flipping if needed, and scroll only when the window has no room for them (ADR-163).
- A popover, menu, select or tooltip that flips to the other side is styled for that side (transform origin, entrance slide) from its first frame, instead of starting its entrance from the wrong side and jumping two frames later. A menu clears its highlighted item when the mouse leaves the item or moves over a disabled one, as Radix does (ADR-164).
- `examples/kit`: the custom radio options no longer move when checked, the row-actions menu button sits at the end of its row, and the context menu demo box can be focused so Shift+F10 opens it; `kit.ContextMenu`'s doc says how the keyboard reaches an area.

## [0.10.1] - 2026-10-25

### Fixed

- Flex layout matches Chromium in three more cases: a zero percentage (`flex-1`, whose basis is `0%`, `basis-[0%]`, `h-[0%]`, `top-[0%]`, a `0%` grid track) is no longer taken for `0px`, so a `flex-1` scroller in an auto-height column gets its content height instead of collapsing to its padding; a flex item with `aspect-ratio` and a percentage size (`w-full aspect-square`) shrinks to fit its line; a `w-fit` (or `w-min`, `w-max`) item in a stretching column is laid out at its own width, so a `kit.Calendar` there is 291 px tall instead of 685. A percentage `min-h-*` of a flex item with an indefinite basis resolves as in Chromium. `kit.Calendar`'s day cells get shadcn's `aspect-square` back (ADR-157).
- Gradients written as CSS (`bg-[linear-gradient(…)]`, `bg-linear-[…]`, `bg-radial-[…]`, `bg-conic-[…]`, gradient masks) interpolate in sRGB, as in CSS and Tailwind; the named utilities (`bg-linear-to-r`, `bg-radial`, `bg-conic`) keep Tailwind's Oklab. `in srgb` and `in oklab` are understood in the gradient's prelude; other color spaces are reported (ADR-158).
- Text lines are placed on the device pixel grid as in Chromium: ascent, descent and half-leading round in device pixels, so text at scale 2 (and fractional scales) sits on Chromium's rows instead of up to one device pixel off; an `Input` with a fixed height centers its text with the font's normal line height, as Chromium's inner editor does. Text in snapshots at scales other than 1, and in fixed-height inputs, moves by one device pixel (ADR-159).
- A modal dialog keeps the focus inside: a press on its scrim or on anything that cannot take the focus leaves it where it was (an alert dialog no longer loses it), and focusing an element outside the dialog from a handler or script brings it back to the last focused element inside (ADR-160).

## [0.10.0] - 2026-10-25

### Added

- Package `kit`: styled components on the theme tokens, in the look of shadcn/ui v4 (`new-york-v4`) and checked against it in Chromium, light and dark, at scales 1 and 2. Every component is a struct with its props as fields, `Class` and `Props` for the root element and slots for its parts: Button, Badge, Card, Avatar, Label, Input, Textarea, Separator, Skeleton, Field, Checkbox, Switch, RadioGroup, Toggle, ToggleGroup (a segmented control), Slider, Progress, Dialog, AlertDialog, Popover, Tooltip, Select, Tabs, Table (sortable, with a sticky header and leading columns), a Toaster with `kit.UseToast`, DropdownMenu, Menubar, ContextMenu, Calendar, RangeCalendar, DatePicker, DateRangePicker, ColorPicker and ColorInput (ADR-129, ADR-130, ADR-136 to ADR-143).
- Customizing `kit`: the whole look is data. `kit.DefaultStyle()` returns the recipes (classes per part, variant, size and state), an app edits them, adds variants, and applies them to a subtree with `kit.StyleProvider`; `kit.Theme()` is shadcn's neutral theme. Trigger slots take any `kit.Trigger` (`kit.Button`, a component with `WithTriggerProps`, or `kit.TriggerFunc`). Recipes use logical utilities and components read `tela.UseDirection()`, so `h.Dir("rtl")` mirrors their drawing, arrow keys and drags; a component's `Direction` field overrides it (ADR-129, ADR-137, ADR-151, ADR-155).
- `examples/kit`: a gallery with a page and a `Previews` entry per component, a second style built from recipe edits and a light/dark switch; the wiki's Kit guide and generated kit API reference (ADR-150).
- `aria`: `UseRadioGroup`, `UseToggleGroup`, `UseSlider`, `UseProgressBar`, `UseMeter` (ADR-132), `UseMenuBar`, `UseContextMenuTrigger` (ADR-133), `UseCalendar`, `UseRangeCalendar` and the `aria.Date` type (ADR-134), `UseColorState`, `UseColorArea`, `UseColorSlider`, `UseColorField`, HSB/HSL and hex helpers (ADR-135).
- `h.AriaInvalid` with the `aria-invalid:` variant, `h.AriaSort` with `aria-[sort=ascending]:` and `aria-[sort=descending]:`, and `telatest.Invalid`, `telatest.Sort`; the aria snapshot prints `[invalid]` as Playwright 1.61 does (ADR-131).
- `i18n`: `FirstDayOfWeek`, `Formatter.FirstDayOfWeek`, `Formatter.MonthName`, `Formatter.WeekdayName` (stand-alone names in four widths) and `Formatter.MonthYear` ("October 2026", "2026年10月") (ADR-131, ADR-134).
- `tela.DevMode()` reports whether dev mode is on where it is called, for component libraries that check their own props (ADR-153).
- `tela.UseDirection()` returns the direction (`"ltr"` or `"rtl"`) at a component's position, from the nearest `h.Dir`, `auto` included; only its readers rebuild when it changes (ADR-155).
- `tela.MergeProps(props...)` makes one prop of several, for fields that take one, such as `Props` of every kit component (ADR-156).

### Changed

- The app-screen examples are built on `kit`: dashboard (with a glass recipe), settings, pricing, signup, player, board, i18n and native (Windows 11, Adwaita and Breeze as three recipes), with Lucide icons generated by `tela icons gen` instead of drawn ones; their goldens changed (ADR-144 to ADR-149).
- `i18n`: the LDML pattern letters `L` and `c` use CLDR's stand-alone month and weekday names, as ICU does (a Finnish full date now says "maanantai"), and `cccccc` the short weekday names (ADR-134, ADR-152).
- `aria` imports `i18n` (for calendar names), which adds about 0.35 MB to an app that uses `aria` without `i18n` (ADR-134).
- `aria.SliderOptions` gains `PageSize` and `LiveValues` (ADR-135, ADR-146).

## [0.9.2] - 2026-10-25

### Added

- `tela new <dir>` creates an app: `go.mod`, a counter in `main.go` with a `var App`, a `telatest` test, a README and a `.gitignore`, then runs `go get` and `go mod tidy` (`-module` sets the module path, `-skip-deps` skips them). The app requires the version of the `tela` binary when it is a release, and the latest otherwise. A directory that is not empty is refused (ADR-128).

## [0.9.1] - 2026-10-22

### Added

- `tela dev` on Windows: when the build of a reload takes more than 400 ms to start, it prints once how to exclude its build directory and the Go build cache from Microsoft Defender's real-time scanning, which scans every new build on its first run (a dashboard reload went from 2.2 s to 1.1 s with them excluded). It never changes the settings itself (ADR-125).

### Changed

- `tela dev` on Windows builds into `%TEMP%\tela-dev` (one directory for every session) and keeps the go command's temporary files there, unless `GOTMPDIR` is set (ADR-125).

### Fixed

- `tela dev` on Windows: a frame an app presents at a new size right before it exits now reaches the window (`-v` reported "OpenFileMapping …: The system cannot find the file specified"), and removing a file without an extension (vim's `4913` probe, `LICENSE`) no longer rebuilds the app (ADR-125).
- `tela dev` on Windows: a package directory deleted or moved away right after `tela dev` starts, or by its 8.3 short name, now rebuilds the app; the Defender note counts only reloads (from a build's start to its connection), so an app that is just slow to start no longer gets it every session; and a `%TEMP%\tela-dev` that is a link or belongs to another user is not used (ADR-126).

## [0.9.0] - 2026-10-22

### Added

- `tela dev [pkg]`: a development loop that feels like fast refresh. It watches the module, rebuilds in the background while the app stays usable, and swaps the new build in under the same window, which never closes. Hook state (`UseState`, `UseReducer`, `UseValue`, `UseRef`), the text, selection and undo history of text fields, scroll offsets, the focus, the runtime color scheme, theme and locale survive the reload; a component whose hooks changed starts fresh, and dev mode names every slot that cannot be kept. Build errors and panics are drawn over the last good frame and printed on the terminal; the next good save clears them. Flags `--size`, `--scale`, `--dark`, `--preview NAME`, `--no-state`, `-v`; terminal keys `r` (reload), `R` (reload without state) and `q` (quit). Linux and Windows (ADR-111 to ADR-117; Windows fixes follow in patch versions).
- `App.DevState{Save, Restore}`: keeps state that lives outside the component tree across `tela dev` reloads. Assign it from a `//go:build teladev` file so release builds link none of it (ADR-114).
- Release builds are unchanged: everything of the dev loop compiles only with the `teladev` build tag, which `tela dev` passes.

### Changed

- Apps start about 20 ms sooner: the embedded fonts are parsed concurrently (the result is identical) (ADR-116).

### Fixed

- A text field reveals its caret after layout: an `AutoFocus` input no longer starts scrolled by 1 px with its caret hidden, a caret moved to the end before the first frame shows the end of the text, a field resized in the same build reveals with its new width, and typing into a `field-sizing-content` input no longer scrolls the text away, and a field focused from an effect, a handler or a posted function that also resizes it reveals its caret with the new size (ADR-118, ADR-120, ADR-122, ADR-124).
- A layout effect that moves the focus in a frame with nothing else to do now applies the newly focused element's `focus:` styles in that frame; before, they waited for the next change (ADR-124).

## [0.8.2] - 2026-10-21

### Removed

- `aria.TabsOptions.TextValue`: a tab list has no typeahead, as in React Aria. Typing a letter used to move the focus without selecting the tab, so the panel disagreed with the focused tab.

### Fixed

- An image or icon load whose cache key panicked when hashed left the asset cache's lock held, so every later `Img`, `Icon` or background-image load deadlocked; the lock is now always released, and a `tela.BgImage` image that is comparable but holds a non-comparable value in an interface field is converted without the cache instead of panicking (ADR-109).
- A floating element whose size limits keep changing no longer keeps other floating elements from getting the follow-up frames that apply their limits: the frames are counted per element (ADR-109).
- A quick tap after a touch scroll is no longer counted as the second click of a double click (a word selected in a text field, `OnDoubleClick`) (ADR-109).
- A touch that scrolls no longer fires `pointerenter`/`pointerleave` (and the mouse ones) on the elements the finger passes over: the pressed element's chain is left right after the `pointercancel`, then nothing more of the touch is dispatched until it lifts (ADR-109).

## [0.8.1] - 2026-10-21

### Fixed

- `TELA_DEBUG=layers` no longer panics on a window with a text field (`Input`, `Textarea`): the layers overlay had no border color for text-field layers since v0.5.0.

## [0.8.0] - 2026-10-21

### Added

- `examples/aria`: a "Command center" screen in the style of shadcn/ui built only from `aria` hooks, `h` elements and theme-token classes (no kit, no hand-written key handling): a project combobox (`UseCombobox`, thirty projects with icons), a tooltip with an arrow, two menus (`UseMenuTrigger`, `UsePopover`, `UseMenu`: commands with icons, sections and a disabled item; checkbox items), a modal dialog with a form (`UseOverlayTrigger`, `UseOverlay`, `UseDialog`, `UseSelect`, `UseSwitch`, `UseButton` with `Type: "submit"`), tabs and a multiple-selection list box, with `Presence` entrances and exits, light and dark. Its tests drive the menu, the combobox and the dialog with the keyboard only and assert their aria snapshots and the focus, and it has goldens at scales 1 and 2 in both schemes, with its Lucide subset in `examples/aria/icons` generated by `tela icons gen`.
- `h.AriaLabelledBy(refs ...tela.ElementRef)` takes several references (`aria-labelledby="a b"`): the name is the text of each mounted one, in the order given, joined by a space. Existing calls with one reference compile unchanged.
- `telatest` states for `App.Expect` that read what the aria snapshot does not print: `telatest.HasPopup(kind)` (aria-haspopup), `telatest.ActiveDescendant(loc)` and `telatest.NoActiveDescendant()` (aria-activedescendant points to the one element `loc` locates, or to none) and `telatest.Controls(loc)` (aria-controls). A failure names the element the reference actually points to.
- `aria.ComboboxOptions.ButtonLabel`: the accessible name of the toggle button (default "Show suggestions"), so the fixed English string can be translated. It is the only user-visible text the `aria` hooks add.
- Package `aria`, collection hooks (ADR-104): `aria.UseListBox[K]`, `aria.UseMenu[K]` and `aria.UseTabs[K]` hold a keyed list of items (`Keys []K`, `DisabledKeys`, `TextValue`) with a focused key and a selection, and return `Props` for the collection's element and `ItemProps(key)` for each item (tabs: `TabProps` and `PanelProps`), with `IsSelected`, `IsFocused`, `IsFocusVisible`, `IsDisabled`, `Focused`, `FocusKey`, `Focus`, `ClearFocus` and `Section(name)`. React Aria's keyboard and pointer rules: ArrowUp/ArrowDown (or Left/Right for `Orientation: "horizontal"` and tabs, swapped by `Direction: "rtl"`), Home, End, PageUp and PageDown by viewport, typeahead (one-second buffer on the frame clock), `ShouldFocusWrap`, disabled keys skipped, single and multiple selection with `"toggle"` and `"replace"` behavior, Shift ranges, Ctrl+click and Ctrl+A, Escape to clear, `OnAction`, a roving focus (the item's element has the focus) or a virtual one (`ShouldUseVirtualFocus` with `aria-activedescendant`; `ExternalFocus` for a combobox's input, which calls `HandleKeyDown`), scrolling the focused item into view, and keys of a `h.VirtualList` that are not rendered. `UseMenu` takes the focus strategy, `Close` and `MenuRef` of `UseMenuTrigger` (radio and checkbox items with `SelectionMode`, `OnAction`, `CloseOnSelect`); `UseTabs` has automatic and manual keyboard activation, orientation and the tab/panel links.
- Package `aria`, `aria.UseSelect[K]` and `aria.UseCombobox[K]` (ADR-105), the last collection hooks, built on the list box, the menu trigger and the popover. `UseSelect` returns `TriggerProps` (a button that opens with a press, Enter, Space, ArrowDown and ArrowUp; on the closed trigger typing selects the next matching item and ArrowLeft/ArrowRight the previous and next one), `ValueProps` and `Value` (the selected item's text or `Placeholder`), `LabelProps`, `PopoverProps` (placed next to the trigger in the first frame, as wide as it with `MatchWidth`, Escape, a press outside and Tab close it and the focus returns to the trigger), `ListBox` (`Props` and `ItemProps(key)`; the selected item has the focus when it opens) and the open state (`Open`/`DefaultOpen`/`OnOpenChange`); the trigger is named by its value and its label, as in React Aria (`button "Banana Favorite fruit"`). `UseCombobox` returns `InputProps` (role `combobox`, `aria-autocomplete`, `aria-expanded`, `aria-controls`, `aria-activedescendant`; the input keeps the focus while ArrowDown/ArrowUp highlight items, Enter and Tab choose, Escape closes and puts the text back, a blur commits the text or keeps a custom value with `AllowsCustomValue`, Home/End/Space stay with the text field, and nothing navigates while an IME composes), `ButtonProps` (a toggle button that shows every item), `LabelProps`, `PopoverProps`, `ListBox`, `Keys` (the items to render) and the text and selection as controlled or uncontrolled state (`InputValue *string`, `DefaultInputValue`, `OnInputChange`, `Selected`...). Items are `Keys` filtered by the caller or `Items` filtered by the hook with `Filter`: `aria.Contains` (the default), `aria.StartsWith` and `aria.EndsWith` ignore case and diacritics; `MenuTrigger` is `aria.MenuTriggerInput` (typing), `aria.MenuTriggerFocus` or `aria.MenuTriggerManual`. See the Aria page of the wiki.
- `aria.Selection[K]`: an immutable set of keys with `aria.All[K]()` (React Aria's "all"): `SelectionOf`, `Has`, `With`, `Without`, `Toggle`, `Len`, `Keys`, `In(order)`, `First`, `Resolve`, `Equal`. The zero value means "not given" (uncontrolled); a non-zero `Selected` is controlled, with `OnSelectionChange(Selection[K])`.
- Package `aria`, behavior hooks in React Aria's model. Every hook takes an options struct and returns a struct with a `Props` field (one `tela.Prop`: handlers, ref, role and aria props merged, so the caller's own props combine) and its state: `aria.UsePress` (one press for mouse, touch, pen and keyboard: Enter presses on the key down, Space on the key up, repeats ignored; leaving the element ends the press and coming back restarts it, or `ShouldCancelOnPointerExit` cancels it; a touch that becomes a scroll cancels it; a click that no pointer made, from an agent or a `Label`, is a virtual press; it stops propagation unless `PressEvent.ContinuePropagation()`; `OnPressStart`, `OnPressEnd`, `OnPressUp`, `OnPressChange`, `OnPress`, `Disabled`, `PreventFocusOnPress`, and a `Pressed` field), `aria.UseHover` (mouse and pen, not touch), `aria.UseFocusRing` (`Focused` and `FocusVisible`, which shows after the keyboard and not after a click; `Within`), `aria.UseFocusScope` (`Contain`, `Restore`, `AutoFocus`, and a `FocusManager` whose `FocusNext`, `FocusPrevious`, `FocusFirst` and `FocusLast` take `Wrap`, `Tabbable` and `From`), `aria.UseButton`, `aria.UseToggleButton` (`aria-pressed`), `aria.UseCheckbox` and `aria.UseSwitch` (roles `checkbox` and `switch`, `aria-checked`, Space toggles, an `ID` for `Label(For(id))`). The state of the toggles is integrated: uncontrolled with `DefaultSelected` (and told of changes by `OnChange` if given), controlled when `Selected` points to the caller's state (`Selected: &on`). Hooks used together on one element share a `Ref`. See the Aria page of the wiki and ADR-100 and ADR-101.
- Package `aria`, overlay hooks (ADR-101): `aria.UseOverlay` (the overlay stack: Escape and a press outside close the top overlay only, `Dismissable`, `KeyboardDismissDisabled`, `ShouldCloseOnBlur`, `ShouldCloseOnInteractOutside`, and `Modal`, which makes the rest of the window inert), `aria.UseDialog` (`dialog` and `alertdialog` roles, named by the element with `TitleProps` or `AriaLabel`, focus moves in when it opens, Tab contained when modal, focus restored when it closes), `aria.UsePopover` (positioned by `UseFloating` in the first frame, dismissed by Escape, a press outside or the focus leaving, never by its trigger or by what is opened from inside it, in a `Portal` or not; `ArrowProps`), `aria.UseOverlayTrigger` (the open state, uncontrolled with `DefaultOpen` or controlled with `Open: &open`, `OnOpenChange`; the trigger's press, `aria-haspopup`, `aria-expanded` and `aria-controls`), `aria.UseMenuTrigger` (press, long press, Enter, Space, ArrowDown focusing the first item and ArrowUp the last through `FocusStrategy`) and `aria.UseTooltipTrigger` (hover and keyboard focus, React Aria's 1.5 s delay, 0.5 s close delay, warm-up and cool-down shared by the tooltips of a window, Escape, a press closes it, timers on the frame clock so an idle window stays idle). Render overlays in a `Presence` with `Exit` classes to fade them out. See the Aria page of the wiki.
- `tela.ElementRef.Click()`: HTML's `element.click()` from a handler or an effect: it dispatches a click (a virtual press for the `aria` hooks) and runs the activation behavior, so a `Button` in a `Form` submits or resets it by its type and a `Label` forwards to its control. A disabled or unmounted element ignores it.
- `aria.ButtonOptions.Type` (`"button"`, `"submit"`, `"reset"`): a button made with `aria.UseButton` on any element submits or resets its `Form` when pressed.
- Press callbacks (`OnPress`, `OnPressStart`, `OnPressEnd`, `OnPressChange`, `OnPressUp`) on `aria.ToggleOptions`.
- `h.AriaDescribedBy(ref)`: the accessible description of an element from the text of another (a tooltip describes its trigger); `AriaDescription` wins over it.
- Package `aria` (first files): `aria.UseFloating(anchor, opts...)` positions a popover, tooltip, menu or select list next to its anchor with a port of Floating UI's `computePosition` and middleware, inside the frame that shows it (no flash in the wrong place, no frame of its own while an ancestor scrolls, no CPU while idle). Functional options applied in the order given: `Placement("bottom-start")` (the 12 placements; `-start` and `-end` mirror in a right-to-left element), `Offset(4)`, `Flip()`, `Shift(8)`, `Size(func(a aria.Available) { a.MaxHeight(a.Height) })` (the element is limited in the same frame and its content scrolls), `Arrow(ref)`, `Hide()`, `AutoPlacement()` and `AnchorRect(func() tela.Rect)` for virtual anchors such as a context menu at the pointer; the long tail of Floating UI's options goes through one optional options struct per function (`aria.Flip(aria.FlipOptions{Padding: 8})`). It returns `Props` for the floating element, `ArrowProps` for the arrow (positioned in the same frame), the final `Placement` after a flip, `ArrowX`/`ArrowY` and `ReferenceHidden`/`Escaped` values. A 2,400-case oracle generated with the real `@floating-ui/core` checks the port. See the Aria page of the wiki and ADR-099.
- Responsive range variants (Tailwind v4): `max-sm:` … `max-2xl:` (the window is narrower than the breakpoint), the arbitrary `min-[600px]:` and `max-[40rem]:` (px, rem or em), and `min-sm:` … `min-2xl:` (the same as `sm:` … `2xl:`); they stack with each other and with `sm:` … `2xl:` (`md:max-xl:`).
- `aria-*` variants (Tailwind v4): `aria-busy:`, `aria-checked:`, `aria-disabled:`, `aria-expanded:`, `aria-hidden:`, `aria-pressed:`, `aria-readonly:`, `aria-required:` and `aria-selected:`, plus `group-aria-*:` and `peer-aria-*:`. They match when the element's `h.Aria…` prop is true (Tailwind's `[aria-x="true"]`), not an implicit state, and only the elements whose classes test them restyle when it changes. `aria-[checked=true]:` is `aria-checked:`; other arbitrary selectors (`aria-[sort=ascending]:`) report that Tela has no prop for them.
- `h.AriaRequired(bool)`, `h.AriaReadOnly(bool)` and `h.AriaBusy(bool)`: semantics states (not printed by the aria snapshot, as in Playwright) and the matching variants.
- `h.Range(n, render)`: `render(0)` … `render(n-1)` as a list keyed by index, with no missing-key warning; `render` returns a `tela.Node` or a `tela.Component`.
- `h.VirtualList`'s `renderItem` may return a `tela.Component` as well as a `tela.Node` (struct-component rows need no wrapper); existing calls compile unchanged.
- `tela.StopPropagation(f)`: a handler for every `h.On…` prop that stops the event's propagation and then calls `f`: `Button(OnClick(tela.StopPropagation(ctrl.Remove)))`. Its type is `tela.StopHandler`.
- `tela.UseSize(ref)`: a Value with an element's border-box size as laid out, like a ResizeObserver; scrolling and transforms never change it, and it is updated before painting in every frame that lays out (paint-phase readers such as a `TranslateFn` follow in that frame).
- `h.Inert(true)`: HTML's `inert` attribute. The subtree is not hit by the pointer, cannot take the focus (a focused element in it loses it), leaves the Tab order and is hidden from assistive technologies, telatest's locators and the aria snapshot; it is still painted.
- `h.Icon(icon, props...)` and `tela.Icon{SVG: "<svg …>"}`: SVG icons drawn as vectors, 1em by 1em unless sized, colored by the text color (`text-*`, theme tokens, `TextColorFn` and transitions recolor them without parsing again), decorative (hidden from accessibility) unless they have an `AriaLabel` or `AriaLabelledBy`. `tela.ParseSVG(data)` checks a document and `tela.MustSVG(data)` panics on a bad one; icons are parsed once per text and cached.
- `Img` sources: `h.SrcPath(path)` (the file systems registered with `tela.Assets`, like `bg-[url(…)]`), `h.SrcBytes(data)` and `h.SrcFS(fsys, path)`. PNG, JPEG, GIF, WebP and SVG are recognized by their content; SVG stays vector. Sources are decoded once and cached; a missing or undecodable one is reported once in the dev log.
- `h.Tint(color)`: paints an `Img` (raster or SVG) in one color through its alpha, for monochrome icons.
- `object-contain`, `object-cover`, `object-fill`, `object-none`, `object-scale-down` and the `object-*` positions for `Img`.
- SVG paint utilities: `fill-*` and `stroke-*` (palette, tokens, `/NN`, `fill-current`, `fill-none`, arbitrary colors) and `stroke-2`, `stroke-[1.5]` (stroke width), inherited like CSS, so a class on a button reaches its icons.
- CSS masks (Tailwind v4): `mask-[url(…)]` (PNG, JPEG, GIF, WebP or SVG through `tela.Assets`) with `mask-contain`, `mask-cover`, `mask-size-[…]`, positions, repeat modes, `mask-origin-*`, `mask-clip-*`, `mask-luminance` and `mask-add`/`subtract`/`intersect`/`exclude`, and the gradient masks `mask-t-from-*` … `mask-y-to-*`, `mask-linear-*`, `mask-radial-*` and `mask-conic-*`; where two mask classes set the same value, the last in the class string wins, like every other class (Tailwind uses its stylesheet order). `Div(Class("size-5 bg-[#D97757] mask-[url(icons/claude.png)] mask-contain"))` tints an image.
- SVG files work as background images (`bg-[url(img/pattern.svg)]`), drawn as vectors.
- SVG documents (icons, SVG images): `<style>` sheets with type, class, id and universal selectors, and `<switch>`.
- ARIA props for widget patterns: `h.AriaHasPopup` (`"menu"`, `"listbox"`, `"tree"`, `"grid"`, `"dialog"`, `"true"`, `"false"`), `h.AriaControls(ref)`, `h.AriaActiveDescendant(ref)`, `h.AriaModal`, `h.AriaMultiSelectable`, `h.AriaOrientation` and `h.AriaAutoComplete`. Unknown values panic in dev mode with the closest valid one. The aria snapshot does not print them, as Playwright does not, except that `AriaControls` keeps the role of an element with `Role("presentation")`, as in Playwright.
- `tela icons gen -pkg <name> [-o dir] [-r] [-prefix text] [-suffix text] [-skip-invalid] [-minify=false] [-source text] [-license name] [-license-file file] [-deprecated file] <dir>`: generates a Go file with one exported `tela.Icon` variable per SVG file of `<dir>` (named after the file: `arrow-up.svg` is `ArrowUp`), checking each file with Tela's SVG parser, minifying it (the minified document is verified to draw the same) and keeping the output deterministic. `-deprecated file.json` (an object from icon name to the name of the icon that replaces it) adds a `Deprecated: use X.` paragraph to the listed variables, so gopls and staticcheck flag their uses. There is no table of icons by name, so the linker drops the icons a program does not use. See the Icons wiki page.
- The module `github.com/kuronosu/tela/icons/lucide` (in `icons/lucide`, with its own `go.mod`; tags `icons/lucide/vX.Y.Z` follow Lucide's releases, 1.61.0 first; a regeneration without a new Lucide release is a pre-release `vX.Y.Z-tela.N`): Lucide's 2,171 icons as `lucide.Check`, `lucide.ArrowUpRight`…, used as `h.Icon(lucide.Check, Class("size-4"))`. Lucide's 268 renamed icons (`lucide.AlertCircle`, now `lucide.CircleAlert`) are still there, marked `Deprecated: use X.`. A program that shows 50 of them grows by about 30 KiB. Compared with Chromium at 24 px and scales 1 and 2, the icons differ by 0.5 to 0.9 levels per channel on average (worst icon 3.1).

### Changed

- `aria.UseListBox`, `aria.UseMenu` and `aria.UseTabs` search the text of a key as `fmt.Sprint` prints it when `TextValue` is nil (as `UseSelect` and `UseCombobox` already did), so typeahead works with string keys; `aria.TabsOptions.TextValue` is new. A Space typed within the one-second search window is a character of the search and selects nothing (React Aria's behavior), and `Selection.Len()` of `aria.All` is 0 (use `len(sel.In(keys))`): both are documented.
- A text field with the `combobox` role (`Input(Role("combobox"))`) shows its text in the aria snapshot and `tela inspect`, as Playwright prints an `input role="combobox"`: `combobox "Fruit": App`. An element may be named by several references (`aria-labelledby="a b"`) inside the framework (`core.AriaLabelledBy`); `h.AriaLabelledBy` still takes one.
- `aria.ToggleOptions.Selected` is a `*bool` (nil: uncontrolled; `Selected: &on` with `OnChange` controls it), so `DefaultSelected` and `OnChange` can be used together. `aria` is new since v0.7.0, so this breaks no released code. An element that receives two different `h.Ref`s (for instance the props of two `aria` hooks that each made their own ref) panics in dev mode, naming both call sites and the fix; before, the last ref silently won.
- An `Img` with both a width and a height (`w-30 h-10`) is drawn at that size, its image fitted by `object-fit` (stretched by default), as in a browser; it used to take the image's aspect ratio for its height.

- Under `telatest.NoSettle()`, `AriaSnapshot`, `Count`, `Bounds`, `Stats` and `Cursor` no longer run the clock for animations: they handle only the work due, like the events of an action. Expectations still poll, but their first try handles only the work due and the clock moves only between failed tries. The wait before an action still settles fully. Tests that relied on an expectation or a query to finish an animation under `NoSettle` call `app.Advance(d)` instead.
- A single `nil` dependency list (`UseEffect(f, nil)`) panics in dev mode with the fix (`tela.Once`, `tela.UseMount` or `tela.UseOnce`); outside dev mode it keeps meaning "mount only". It was a warning in v0.7.0.

### Fixed

- `aria` collections: when the focused item goes, the focus no longer lands on an item that the same build disables; it moves like react-stately's `useListState` (the item that took its place, never a disabled one, going back at the end; several items gone at once move it back by their number), and a collection that had the focus keeps it.
- `aria.UseTooltipTrigger`: only Enter and Space on the trigger close the tooltip (a press, as in React Aria); Shift, the arrow keys and shortcuts no longer hide it.
- Enter in a text field no longer presses the first hook-made button of its `Form`: a `Button` with the props of an `aria` press hook (a select's trigger, a switch, a menu button, `UseButton`) is `type="button"` until the hook's `Type` says `"submit"` or `"reset"`, so the form's default button is the first real submit button; an explicit `h.Type` still wins. Enter used to open a select or flip a switch that came first in the form instead of submitting it (ADR-106).
- `aria.UseMenuTrigger` focuses its trigger when a mouse or a pen presses it, before the menu opens, so that closing the menu (Escape, choosing an item) gives the focus back to the trigger; it used to give it back to nothing after a mouse open.
- The `checked:` variant, and `peer-checked:` and `group-checked:`, now match an element whose `h.AriaChecked` is true (a checkbox or switch, such as one made with `aria.UseCheckbox`); they never matched anything before, since Tela has no native checkbox. A false or mixed value does not match, and only the elements whose classes test it restyle.
- A touch that becomes a scroll now sends `pointercancel` to the element the finger pressed, as a browser does, so `OnPointerCancel` handlers (and `aria.UsePress`) end the press instead of seeing a release after the scroll. Nothing more of that touch is dispatched until it lifts (no `pointermove`, `pointerup` or `mouseup`), and an overlay (`aria.UseOverlay`, `UsePopover`, a menu) is no longer dismissed as if pressed outside when the user only scrolled past it. The pressed element's `active:` style ends when the scroll starts, as in Chromium, instead of when the finger lifts.
- `telatest` no longer cuts finite animations short on a slow or busy machine: whether the app goes quiet is decided in app time, so `Mount`, actions and `Golden` wait for transitions and springs to end however long their frames take, and only an app still requesting frames after the timeout of app time is reported as endless. Goldens could be captured mid-animation before.
- `h.SrcFS` with a file system whose type is comparable but whose value holds a map (a struct wrapping an `fstest.MapFS`) no longer panics in the image cache, which also left later image loads deadlocked; such a file system loads without the cache.
- `ElementRef.Click` and the activation of an `aria` button hook, called from an overlay's callbacks (`OnInteractOutside`, `OnEscape`, `OnFocusOutside` and the interact-outside listeners) or from a `UseEffect`, no longer apply their updates and build in the middle of the event or of the effects: the event that is running, or the next step after the effects, does it, as for any handler.
- `ElementRef.Focus` and the `aria` focus manager and focus scopes, called from a handler, an overlay callback or a `UseEffect`, no longer apply the focus handlers' updates and build before the call returns: the focus events fire at once and the event that is running (or the next step after the effects) applies and builds.
- Size limits of a floating element (`aria.Size`) that still changed after the two layouts a frame allows are applied in the following frames instead of never.
- Enter in a text field submits through a submit button that an `aria` hook made from any element: the form's default button is its first submit button in tree order, a `Button` of type submit or, for example, a `Div` with the props of `aria.UseButton(aria.ButtonOptions{Type: "submit"})`, so a form with several fields submits through it as through an HTML submit button. A disabled default button still blocks the submission, as in HTML.

### Breaking

- Removed `h.Id`, `tela.UseId`, `tela.Key` and `tela.Code`, deprecated in v0.7.0: use `h.ID`, `tela.UseID`, `tela.KeyName` and `tela.KeyCode`.
- `h.VirtualList` is generic over its `renderItem` (`VirtualList[R ~func(int) tela.Node | ~func(int) tela.Component]`): a call that passed `nil` as `renderItem` no longer compiles (it panicked before).

### Migration

| Before (v0.7) | After |
|---|---|
| `Input(Id("email"))` | `Input(ID("email"))` |
| `id := tela.UseId()` | `id := tela.UseID()` |
| `var k tela.Key`, `var c tela.Code` | `var k tela.KeyName`, `var c tela.KeyCode` |
| `tela.UseEffect(f, nil)` (a dev panic now) | `tela.UseEffect(f, tela.Once)` or `tela.UseMount(f)` |
| `tela.UseMemo(f, nil)` | `tela.UseMemo(f, tela.Once)` or `tela.UseOnce(f)` |
| `OnClick(func(e tela.MouseEvent) { e.StopPropagation(); ctrl.Remove() })` | `OnClick(tela.StopPropagation(ctrl.Remove))` (optional) |
| `Map(make([]int, 5), func(int) tela.Node { … })` for a fixed count (a dev warning about keys) | `Range(5, func(i int) tela.Node { … })` |
| `app.ExpectText(…)` or `app.Count(…)` ending an animation under `NoSettle` | `app.Advance(d)` |

## [0.7.0] - 2026-10-21

### Added

- Dev mode is on by default in development builds (`go run`, `go build` in a checkout, test binaries) and off in release builds (`-trimpath` or `go install pkg@version`); `App.Dev` and `TELA_DEV=0/1` override it, and `telatest` mounts in dev mode unless given `telatest.NoDev()`. Unknown classes, roles, input types and easings are reported without setting anything.
- `tela.Main(app)` runs the app, prints the error and exits 1.
- Hooks: `UseMount`, `UseOnce`, `UseEffectDo`, `UseUpdateEffect`, `UseInterval` (on the frame clock, so `telatest.Advance` drives it) and `UseGo` (a goroutine with a `context.Context` cancelled at cleanup); `Setter.IsZero` and `Callback.IsZero`.
- Dev diagnostics: a hook called from a function that is neither the component being built nor a `UseXxx` custom hook panics with the fix (wrap it in `tela.C`/`tela.CP`); mounting a component call (`telatest.Mount(t, Counter())`) explains the missing boundary; warnings for a `UseContext` without a Provider whose default holds a zero `Setter`/nil func, a `Label` that labels no control, keyless or duplicate keys per `Map` call site, `Value.Get` in a handler while changes are queued (use `Latest()`), and `nil` dependency lists.
- Struct components: any value with a `Build() tela.Node` method (value receiver) is a component with its own state, passed as a child like an element: `Div(Card{Title: "Inbox", Children: Fragment(...)})`. Children are an ordinary `tela.Component` field; equal props skip the build like `tela.CP`, compared safely (a non-comparable value counts as changed). Dev mode panics on pointer components, on a Prop in a `tela.Component` field and on a direct `Build()` call. `App.Root` takes a component (`Root: Main{}` or `Root: tela.C(Counter)`), and `h.If`/`h.IfElse` accept struct components (`If(loading, Spinner{})`).
- `tela.Once` as a dependency means "only on mount" for any hook (`tela.UseGo(f, tela.Once)`); `tela.Initial(v)` gives `UseSpring`/`UseTween` a start value.
- `h.ID`, `tela.UseID`, `tela.KeyName` and `tela.KeyCode` (new names; see Deprecated).
- Theme tokens with shadcn/ui's names (`bg-primary`, `text-muted-foreground`, `border-border`, `ring-ring/50`, `from-chart-1`…) in every color utility, with light and dark values that follow the color scheme without `dark:` pairs: `App.Theme`, `tela.DefaultTheme()` (shadcn neutral), `tela.SetTheme`, `tela.UseTheme()`, `App.ClassAliases` (`"text-muted": "text-sm text-muted-foreground"`), `h.Scheme(tela.Dark)` for a subtree with its own scheme, `telatest.Theme`/`telatest.ClassAliases`. Matched against Chromium with shadcn's CSS (mean ≤ 0.95 levels).
- Right-to-left layout: `h.Dir("rtl"|"ltr"|"auto")`, `rtl:`/`ltr:` variants, logical utilities (`ms-`, `me-`, `ps-`, `pe-`, `start-`, `end-`, `border-s/e`, `rounded-s/e…`, plus `inset-s/e` and block-axis ones) and mirrored flex, grid, positioning, text alignment, inputs and scroll containers, matched against Chromium. `examples/i18n` switches between English, Spanish and Arabic at runtime.
- Less boilerplate in `h` and `tela`: `Class(parts...)` joins and skips empty parts; every `On…` handler takes `func()` or `func(Event)`; `tela.Toggle(set)`; `Bind` accepts a `func(string)`; `C`, `CP` and `Memo` take an optional `Key(...)`; `h.MapKeyed(items, key, render)` (render may return a struct component); `h.Nodes(slice)`; `tela.Easing` with `EaseLinear`/`EaseIn`/`EaseOut`/`EaseInOut` and `CubicBezier`; `tela.UsePresenceTween` for manual exits; `tela.MapValue` and `h.Scale` for deferred style values; `tela.Box`/`tela.WH` style packs, and a style prop is accepted directly as a child (`Div(tela.Width(10))`).
- `VirtualList`: `h.ItemKey` so state follows the item, `h.ItemHeight(px)` for fixed rows, and `list`/`listitem` roles by default.
- Previews with seeded state: `tela.Previews` entries are `tela.Preview{Root, Wrap}` (local state through struct-component fields, context state through `Wrap` with a Provider); `func Preview()` may return a struct component; a package's `var App = tela.App{...}` is read by `tela snapshot`/`inspect` (size, `RootClass`, `ColorScheme`, `Theme`, `ClassAliases`, `Dev`) and by `telatest.MountApp`/`telatest.FromApp`, so tests, snapshots and the window share one `App`; `tela snapshot`/`inspect` now print dev warnings and class errors on stderr.
- `telatest`: `MountFunc`, `GoldenScales(name, 1, 2)` (one golden per scale, same app state), `ClickAt`/`DragFromTo` in window coordinates, `PixelAt`, `Measure(func())` for build/layout/paint deltas, and `Expect(locator, Checked(true), Disabled(false), HasValue("x")…)` state assertions with the node's states in the failure message.
- `h.TestID(id)` and `telatest.ByTestID(id)`, test-only ids that never reach the aria snapshot or accessibility output.
- `tela/i18n`: JSON message catalogs with ICU MessageFormat (`plural`, `select`, `selectordinal`), CLDR plural rules, locale-aware numbers, dates, times and lists, the system locale by default, runtime switching with `SetLocale` (only components that call `UseT`/`UseLocale` rebuild), `Provider` for a subtree's locale and `Dir` for text direction. New dependency: `golang.org/x/text`.

### Deprecated

- `h.Id`, `tela.UseId`, `tela.Key` and `tela.Code`: use `h.ID`, `tela.UseID`, `tela.KeyName` and `tela.KeyCode` (so `tela` and `h` can both be dot-imported). Removed in v0.8.0.
- `nil` as a hook's dependency list (mount-only today): use `tela.Once` (`UseEffect(f, tela.Once)`), `tela.UseMount` or `tela.UseOnce`. Dev mode warns now; it will be rejected in v0.8.0.

### Breaking

- `App.Root` is a `tela.Component` instead of a `func() Node`: write `Root: tela.C(Counter)` or `Root: Main{}`.
- `h.If` and `h.IfElse` return a `tela.Child` (an absent branch renders and applies nothing): returning `If(...)` where a `tela.Node` is required needs `Fragment(If(...))`, and `[]tela.Prop{If(...)}` no longer compiles. The optional key argument of `C`/`CP`/`Memo` is a `...tela.Child`.
- `tela.Previews` is a `map[string]tela.Preview`; the CLI no longer wraps `Preview()` in `tela.C` (see Migration).
- `h.OnClick(nil)` and other untyped-nil handlers no longer compile (write `OnClick[func()](nil)` or omit the prop); `tela.StyleProp` is a struct instead of an alias; `VirtualList` rows no longer need (and should not add) `Role("listitem")`.
- `tela.UseSpring` and `tela.UseTween` take the target only; the start value is the `tela.Initial` option. Before: `tela.UseSpring(float32(0), target, opts...)`; after: `tela.UseSpring(target, tela.Initial(float32(0)), opts...)`.
- `h.Key` and `tela.WithKey` are generic over `comparable`: a slice, map or func key no longer compiles (it panicked before). `WithKey` takes a `tela.Component` (a Node or a struct component).
- `tela.Child` is no longer sealed: it is any value with `Build() tela.Node` (`Div(42)` still does not compile). `telatest.Mount`, `Render`, `AriaSnapshot` and `LayoutJSON` take a `tela.Component`.
- The logical utilities `ms-`, `me-`, `ps-`, `pe-`, `start-`, `end-`, `border-s/e` and `rounded-s/e…` follow the element's direction (unchanged in left-to-right content).
- In dev mode, calling a stateful component as a plain function from another component (its hooks landing in the caller's slots) now panics; wrap it in `tela.C`/`tela.CP`. `Preview` functions of the examples return `tela.C(X)`.
- `telatest.Dev()` is a no-op (dev mode is the default); keyless keys, anonymous `CP`/`Memo` functions and non-comparable deps are warnings logged by `telatest` instead of test failures.
- `telatest.App.Bounds` returns a `tela.Rect` (window coordinates, like `ElementRef.Bounds`) instead of four numbers.

### Migration

Every change below fails to compile or is reported by dev mode, so the compiler and `go test` find all the sites.

| Before (v0.6) | After (v0.7) |
|---|---|
| `tela.Run(app)` (error dropped) | `tela.Main(app)` |
| `tela.App{Root: Counter}` | `tela.App{Root: tela.C(Counter)}` or `Root: Main{}` |
| `return If(show, X)` in a function returning `tela.Node` | `return Fragment(If(show, X))` |
| `Class("p-4 " + extra)` | `Class("p-4", extra)` |
| `OnClick(func(tela.MouseEvent) { set.Set(!open) })` | `OnClick(tela.Toggle(set))` |
| `WithKey(tela.CP(Row, item), item.ID)` | `tela.CP(Row, item, Key(item.ID))` or `h.MapKeyed(items, keyFn, render)` |
| `func Card(p CardProps) tela.Node` + `tela.CP(Card, p)` | optionally `type Card struct{...}` + `func (c Card) Build() tela.Node`, used as `Card{...}` |
| `Card()` called directly from another component (its hooks in the caller) | dev panic: `tela.C(Card)` / `tela.CP(Card, p)`, or a struct component |
| `tela.UseEffect(f, nil)` (mount only) | `tela.UseEffect(f, tela.Once)` or `tela.UseMount(f)` |
| `tela.UseSpring(float32(0), target, opts...)` | `tela.UseSpring(target, tela.Initial(float32(0)), opts...)` (same for `UseTween`) |
| `h.Key(sliceOrMap)` | a comparable key (an ID) |
| `h.Id("x")`, `tela.UseId()`, `tela.Key`, `tela.Code` | `h.ID("x")`, `tela.UseID()`, `tela.KeyName`, `tela.KeyCode` |
| `var Previews = tela.Previews{"Login": Login}` | `var Previews = tela.Previews{"Login": {Root: tela.C(Login)}}` |
| `func Preview() tela.Node { return Counter() }` (the CLI wrapped it) | `func Preview() tela.Node { return tela.C(Counter) }` |
| `telatest.Mount(t, tela.C(Previews[name]))` | `telatest.Mount(t, Previews[name])` |
| `x, y, w, h := app.Bounds(loc)` | `r := app.Bounds(loc)` (a `tela.Rect`) |
| `Role("listitem")` on `VirtualList` rows | nothing (default roles) |
| `ms-`/`me-`/`start-`/`end-` meant left/right | they follow `h.Dir`; use `ml-`/`mr-`/`left-`/`right-` for physical sides |

## [0.6.0] - 2026-10-19

### Added

- Fractional scaling on Wayland (`wp_fractional_scale_v1` + `wp_viewporter`): windows render at the compositor's exact scale (1.25, 1.5, 1.75…) instead of a rounded-up integer one, with pixel-shifting scroll frames at fractional scales as at integer ones.
- `fixed` positioning (to the window, or to a transformed/filtered ancestor, as in browsers) and `sticky` positioning (stuck and pushed out within scroll containers, the window and `VirtualList` section headers), matched against Chromium.
- `h.Portal(...)`: content shown above the window's content (modals, menus, tooltips) while state, context and event bubbling follow the component tree.
- Color scheme: `tela.UseColorScheme()`, `tela.UseReducedMotion()`, `tela.SetColorScheme(tela.Light|tela.Dark|tela.System)`, `App.ColorScheme` and `telatest.ColorScheme(...)`; `dark:` follows the app's choice, else the system's.
- Explicit animations: `tela.UseSpring`, `tela.UseTween` and `tela.Animate` drive a `*tela.Value[T]` (`float32`, `Color`, `Point`, `Size`, `Rect`) without rebuilding, with `Stiffness`, `Damping`, `Bounce`, `Duration`, `Ease`, `Spring`, `Velocity` and `OnDone` options; new `tela.Point` and `tela.Size`.
- Enter and exit animations: the `starting:` variant (CSS `@starting-style`), `h.Presence` with `h.Exit(classes)`, and `tela.UsePresence()` for manual exits; `examples/motion`.
- `telatest.NoSettle()` captures frames mid-transition after `Advance`.
- Deferred color props `tela.BgFn` and `tela.TextColorFn`: animated colors repaint without rebuilding.
- `mix-blend-*` and `bg-blend-*`, `[clip-path:…]` with `inset()`, `circle()`, `ellipse()` and `polygon()` (clips painting and hit-testing; transitions with `transition-[clip-path]`), background images from files registered with `tela.Assets(fs.FS)` (`bg-[url(img/hero.jpg)]`, PNG, JPEG, GIF, WebP) or `Style(tela.BgImage(img))` with size, position, repeat, origin and clip, and `bg-clip-text` gradient and image text; matched against Chromium in 62 cells.
- Layout animations: `h.AnimateLayout()` animates an element from its old box to its new one (reorders, expand/collapse) with FLIP transforms, and `h.LayoutID(id)` animates between two elements with the same ID (shared element transitions); the timing comes from `duration-*`/`ease-*` or a default spring. `examples/layout`.
- `examples/dashboard` rebuilt as a phase-6 showcase: grid layout, sticky glass header and sidebar, an image backdrop with `tela.Assets`, `bg-clip-text`, springs for numbers and charts, `AnimateLayout`/`LayoutID` lists and tabs, a `Presence` dialog and toast in a `Portal`, and a Day/Night switch; it renders at 60 fps at 1080p on CPU (p95 frame 14.6 ms headless; 12–14 ms live on Wayland while scrolling).
- Scaled images draw about 4× faster (axis-aligned bilinear sampling reuses blended source rows; pixels unchanged).
- Large blurs (`blur-2xl`, `backdrop-blur-xl`…) are 2–4× faster, backdrop filters render in parallel and only around what changed: a 1080p glass frame rasterizes in about 16 ms (was 46), a small change under a glass panel in about 5 ms (was 40).
- CSS grid: `grid`/`inline-grid` with fixed, `%`, `fr`, `auto`, `min-content`, `max-content`, `minmax()`, `fit-content()` and `repeat()` tracks (incl. `auto-fill`/`auto-fit`), auto and dense placement, spans, named lines (`grid-cols-[[sidebar]_200px_[main]_1fr]`, `col-[main]`), implicit tracks, gaps and alignment; Tailwind v4's `col-N`/`row-N`. All 553 included Taffy grid fixtures match Chromium.
- CSS transitions and animations: `transition`, `duration-*`, `ease-*` and `delay-*` animate colors, opacity, transforms, shadows, filters, sizes and spacing when state, classes or the environment change (CSS Transitions semantics, matched against Chromium); `animate-spin`, `animate-ping`, `animate-pulse` and `animate-bounce`; reduced motion ends transitions at once. Transform and opacity animations repaint without rebuilding or relayout, and no frames are requested once they end.
- All CSS blend modes in the renderer (the 16 `mix-blend-mode` modes plus `plus-lighter`), mask layers and two-point (focal) radial gradients; color emoji now composite exactly (flags went from up to 3.7 to under 1.7 mean levels against Chromium).

### Fixed

- A box's opacity now fades its `backdrop-filter` too (an `opacity-0` glass panel no longer blurs what is behind it), as in Chromium.
- `drop-shadow-*` blurs with its radius as the standard deviation, as browsers do (it was half as wide).
- An absolutely positioned box inside a transformed, filtered or backdrop-filtered ancestor is now positioned against that ancestor, as in browsers.
- Color emoji in transparent or translucent text now disappear or fade like the text, as in Chromium.
- Text selection highlights and scrollbar thumbs snap to device pixels, so selected lines no longer show a light seam at fractional scales (the 1x and 2x selection edges now match Chromium).

## [0.5.2] - 2026-10-14

### Added

- Documentation of the whole public API: wiki sources in `docs/wiki/` (guides plus API reference pages generated by `internal/gen/wikidoc` from the doc comments), runnable `Example*` tests in `h` and `telatest`, and a pkg.go.dev badge in the README.

- `examples/native`: a file explorer in Windows 11 (Fluent), GNOME (Adwaita) and KDE (Breeze) looks, each in light and dark, with `-theme` and `-dark` flags. Code only: themes are values inside the example, no new API.

### Changed

- The examples' application ID is `dev.telaui.<name>` (was `dev.tela.<name>`): the Wayland `app_id` and the X11 `WM_CLASS` change, so window rules and desktop files that match it need updating.

### Fixed

- Doc comments render correctly on pkg.go.dev (reflowed paragraphs, a code block read as a list, a broken `[Value]s` link); the CLI docs no longer say the package must be inside the Tela module.

## [0.5.1] - 2026-10-14

### Fixed

- The repository checks text files out with LF on every OS (`.gitattributes`), so the tests pass on Windows checkouts, where goldens and generated files were read with CRLF.
- CI: the race job runs `-short` with a 45-minute timeout; the Wine job starts the wineserver before `go test` and runs `-short`; live keyboard and IME tests skip on runners without a keyboard layout or a composing IME.

## [0.5.0] - 2026-10-13

### Added

- `examples/hello`: a static headline screen, the hero image of the README.
- Windows backend (`win32`): windows, per-monitor DPI, mouse, wheel, cursors, keyboard (layouts, AltGr, dead keys), clipboard and system settings (dark mode, reduced motion, dark title bar); `tela.Run` picks it on Windows (`TELA_BACKEND=win32|headless`).
- Wayland clipboard (`wl_data_device`), used by the text fields.
- Inline elements in paragraphs (`Span`, `Code`, `A`, …) paint backgrounds, borders, radii and shadows per line fragment, and their horizontal padding, borders and margins take space, like CSS inline boxes; buttons, `inline-block`/`inline-flex` elements and inline images sit on the line as atomic inlines.
- Classes `align-baseline`, `align-top`, `align-middle`, `align-bottom`, `align-text-top`, `align-text-bottom`.
- `tela inspect --layout` and `telatest.LayoutJSON`: paragraphs list their inline `fragments`; atomic inline children carry `inlineBox: true`.
- `ElementRef.Bounds()` and `tela.UseBounds(ref)` (a `*Value[tela.Rect]` that follows layout, scroll and transforms), with the new `tela.Rect`.
- `h.If` accepts props as well as nodes (generic over `tela.Child`); `h.IfElse`, `h.MapIndex`, `h.TextFn` (text read in the layout phase, no rebuild).
- `Value.Latest()`: the value with every queued `Set`/`Update` applied.
- `tela inspect --layout` and `telatest.LayoutJSON` add `bounds` (transformed, scrolled box in window coordinates) when it differs from `rect`.
- Negative `-space-x-*` and `-space-y-*`.
- Text fields: `h.Input` and `h.Textarea` (controlled `Value` + `OnChange` on every edit, uncontrolled `DefaultValue`, `Bind`, `BindValue`; `Type`, `Rows`, `Placeholder`, `ReadOnly`, `MaxLength`, `Name`, `Id`, `AutoComplete`, `SpellCheck`), with selection, undo/redo, clipboard, IME composition, caret blink that stops when idle, and the events `OnBeforeInput` (`tela.InputEvent`), `OnCompositionStart/Update/End` (`tela.CompositionEvent`), `OnSelect` (`tela.SelectEvent`).
- `h.Form` with `OnSubmit` (`tela.SubmitEvent`) and implicit submission; `h.Label` with `For(id)` or a nested control; `Button` `Type("submit"|"button"|"reset")`.
- `ElementRef.Value`, `Select`, `SetSelectionRange`, `SelectionRange`.
- Classes and variants `caret-*`, `field-sizing-content|fixed`, `placeholder:`, `selection:`, `read-only:`, `placeholder-shown:`, `invalid:`.
- `telatest.Fill` and `telatest.ExpectValue`; `Type` now types into text fields.
- IME on Wayland (`text-input-v3`): Japanese and other input methods compose inline in text fields.
- IME on Windows (IMM32): inline composition in text fields, the candidate window at the caret, and the IME off in password fields.
- `examples/signup`: a "Create your account" form screen with every text field feature.
- `resize-none` is accepted (Tela draws no resize grip).
- `LICENSE`: BSD 3-Clause.

### Changed

- A `Button` or `inline-block` alone in a block container now sits on a line box, as in CSS (it gains the line's strut below it).
- Underlines snap to device pixels like Chromium (one crisp row instead of a blurred two-row line).
- `space-x-*`/`space-y-*` are margins on every child but the last in flex containers too (Tailwind v4), not gaps; a child's own margin on that side wins.
- `tela snapshot`, `inspect`, `telatest.Render` and the other headless renders run frames until the tree settles (at most 8), so values set by effects and `UseBounds` show up.
- Alt chords (Alt+letter) no longer type into text fields on Windows and Linux, as in Chromium; AltGr still types.
- With duplicate `Id`s, the first mounted element in tree order is the one `Label(For(id))` finds (HTML's `getElementById`).

### Fixed

- A `Button` takes the accessible name of its `Label`, as in Chromium.
- Borders with different side widths no longer paint one side over the opposite one.
- Windows: Alt+numpad codes (Alt+0233) type their character instead of the digits.
- An IME deletion of surrounding text fires `OnBeforeInput` before the change, like every other edit.

## [0.4.0] - 2026-10-13

### Added

- Hooks `UseReducer`, `UseEffect`, `UseLayoutEffect`, `UseMemo`,
  `UseCallback`, `UseRef`, `CreateContext`/`Provider`/`UseContext`, `UseId`,
  `UseStateSet` and `UseStateUpdate`.
- Component boundaries `tela.C`, `tela.CP` and `tela.Memo`; `CP` and `Memo`
  skip the build when the props are equal and no state or context they read
  changed.
- `tela.Post` runs a function on the UI thread.
- Dev mode (`TELA_DEV=1`): a change in hook order panics with both call
  sites; non-comparable dependencies, a changing dependency count and
  anonymous functions passed to `CP`/`Memo` are reported.
- `tela.UseValue` and `tela.Value[T]`: an observable value (`Get`, `Set`,
  `Update`, safe from any goroutine). Read inside `TranslateFn`/`OpacityFn`,
  a change repaints only; inside `WidthFn`/`HeightFn`, it lays out only that
  element; in a component's body, it rebuilds that component.
- Wayland keyboard input: key events with physical code, logical key, text
  and modifiers for any XKB layout (pure-Go keymap parser), dead keys and
  Compose sequences, and client-side key repeat. Pointer and scroll events
  now carry the keyboard modifiers.
- X11: keyboard input with the same contract as Wayland (layouts, AltGr,
  dead keys, Compose, server key repeat), smooth touchpad and
  high-resolution wheel scrolling through XInput2, and pointer modifiers
  from the real modifier mapping.
- Pointer input: `OnClick`, `OnMouseDown`, `OnMouseUp`, `OnMouseEnter` and
  `OnMouseLeave` now fire, plus the new `OnDoubleClick`, `OnContextMenu`,
  `OnMouseMove`, `OnPointerDown/Move/Up/Cancel/Enter/Leave`,
  `OnDragStart`/`OnDrag`/`OnDragEnd` and `OnLongPress`. Events bubble, with
  `StopPropagation` and `PreventDefault`. `tela.MouseEvent` gains `LocalX/Y`,
  `Buttons`, modifier fields and `ClickCount`; new `tela.PointerEvent`,
  `tela.DragEvent`, `tela.MouseButtons` and `tela.PointerKind`.
- `h.Disabled` and the `hover:`, `active:`, `disabled:`, `enabled:`,
  `group-*` and `peer-*` variants; only elements whose classes test a state
  are restyled. The window cursor follows `cursor-*` under the pointer.
- Keyboard events: `h.OnKeyDown`/`h.OnKeyUp` with `tela.KeyboardEvent`
  (`Key`, `Code`, `Location`, `Repeat`, modifiers); `tela.Key`/`tela.Code`
  constants for every W3C key and code.
- Focus: `h.TabIndex`, `h.AutoFocus`, `h.OnFocus`/`h.OnBlur` (bubbling),
  `tela.UseElementRef` + `h.Ref` with `Focus`/`Blur`/`Focused`; Tab and
  Shift+Tab navigation, Enter/Space activate buttons, a click focuses.
- `focus:`, `focus-visible:` (keyboard navigation, not clicks) and
  `focus-within:` variants, with their `group-`/`peer-` forms.
- The §1 Counter is interactive, by mouse and by keyboard.
- Scrolling: elements with `overflow-auto`/`overflow-scroll` scroll with the
  wheel, the touchpad (with kinetic flings on Wayland), touch, the keyboard
  (arrows, Page Up/Down, Home/End, Space) and their scrollbars;
  `overflow-hidden` scrolls from code. Scrolling chains to scrolling
  ancestors unless `overscroll-contain`/`overscroll-none`. The window
  scrolls like a browser page when its content is larger than the window
  (`RootClass: "overflow-hidden"` turns it off).
- `h.OnWheel` and `h.OnScroll`, with `tela.WheelEvent` and
  `tela.ScrollEvent`; `tela.ElementRef` gains `ScrollTo`, `ScrollBy`,
  `ScrollIntoView` and `ScrollOffset`; keyboard focus scrolls the focused
  element into view; `tela.UseScroll(ref)` returns Values that follow an
  element's scroll offsets, for scroll-linked effects without rebuilds.
- Tela draws the scrollbars: thin overlay bars that fade by default, or
  classic always-visible bars with `tela.App{ClassicScrollbars: true}` or
  `scrollbar-classic` (`scrollbar-overlay` per element). Wheel and keyboard
  scrolling animate; `tela.App{InstantScroll: true}` or `scroll-instant`
  turns that off, `scroll-smooth` animates programmatic scrolls, and the
  system's reduced-motion setting always disables it.
- `h.Role`, `h.Alt` and the `h.Aria…` props (label, labelledby, description,
  hidden, checked, pressed, selected, expanded, disabled, level, value
  now/min/max/text); unknown roles panic in dev mode with a suggestion. A
  semantics tree with implicit roles and accessible names.
- `telatest`, the public package to test UIs without a window: `Mount`,
  role/text/class locators with strictness and suggestions, real pointer
  and key input (`Click`, `Hover`, `Drag`, `Scroll`, `Press`, `Type`), a
  controllable clock, auto-waiting expectations (`ExpectText`,
  `ExpectRole`, `ExpectAria`…), goldens and screenshots; `telatest.Render`,
  `AriaSnapshot` and `LayoutJSON` are a public headless entry point.
- `h.VirtualList` and `h.Overscan`: lists that build only the rows in view,
  with variable heights measured on the fly and a stable scroll position;
  `ElementRef.ScrollToIndex` with `tela.ScrollAlign` (`AlignAuto`,
  `AlignStart`, `AlignCenter`, `AlignEnd`); `examples/virtuallist`, a
  100,000-row directory with jump buttons.
- Debug overlays: `TELA_DEBUG=layout,paint-flash,layers,fps,semantics` (or
  `all`) draws box models, paint flashes, layer borders, a frame meter and
  semantics bounds over the app, at no cost when off; `telatest.Debug(...)`
  turns them on in tests, which otherwise ignore `TELA_DEBUG`.
- Examples `dashboard`, `pricing`, `settings`, `player` and `board`: full
  screens in the shadcn/ui zinc style with dark mode, goldens and
  interaction tests (switches and `disabled:` states, a progress bar driven
  by `UseValue` without rebuilds, drag and drop with `OnDrag*` and
  `TranslateFn`). The notes of `counter`, `shapes` and `text` saying that
  events arrive in phase 4 are gone.

### Changed

- Scrolling a long list with many `overflow-hidden`/`truncate` boxes no
  longer walks every box each frame; unmounting many such boxes is faster.
- Windows rasterize only what changed and pass the damage rectangles to the
  platform: scrolling moves the pixels already drawn and draws only the
  newly exposed strips; a `TranslateFn` drag or a `UseValue` progress bar
  redraws only its old and new place. A 10,000-element list scrolls in
  about 0.6 ms per frame at 800×600 scale 2 (was about 6 ms).
- **Breaking:** `tela inspect` prints a Playwright-style aria snapshot
  (YAML) by default; `--layout` prints the JSON layout tree.
- `tela snapshot` and `tela inspect` work on any module that requires Tela,
  not only inside the Tela module (`Scene` packages still need it).
- **Breaking:** `tela.UseState` returns a `tela.Setter[T]` instead of
  `func(T)`. Write `setCount.Set(v)` or
  `setCount.Update(func(n int) int { return n + 1 })`, or use
  `tela.UseStateSet` for a plain function.

### Fixed

- Rendering a region of a frame with a spreading `backdrop-blur` no longer
  re-renders the whole frame.

### Removed

- The `github.com/jezek/xgb` module dependency: a patched copy of its core,
  `xproto` and `bigreq` is vendored under `internal/` (ADR-025).

## [0.3.1] - 2026-10-12

### Added

- `tela version` prints the module version, the VCS revision and the Go
  version and platform.

### Changed

- `examples/shapes` is rewritten with the public API (`tela`, `h`, Tailwind
  classes): the same 12-card page as components, with real labels; shapes
  that need arbitrary paths are replaced by CSS equivalents (listed in its
  README). The phase-1 DisplayList scene lives on as a golden test of
  `internal/gfx/raster`. Its cards keep their size and wrap, so a tiled
  window of about 700 px shows three columns instead of squeezing four.

### Fixed

- A length with both a pixel and a percentage part (`w-[calc(100%-2rem)]`,
  percentage `space-*` added to a margin) kept only its percentage; layout
  now resolves `calc()` of a length and a percentage like Chromium.

## [0.3.0] - 2026-10-12

Phase 3: tree, style, layout. The ARCHITECTURE §1 `Counter` renders like its
HTML + Tailwind twin in Chromium.

### Added

- Public packages `tela` (`App`, `Run`, `Node`, `Child`, `UseState`,
  `Previews`, colors, typed style props) and `h` (elements, `Class`, `Style`,
  `Key`, `If`, `Map`, `Fragment`, event props, stored until phase 4).
- `tela snapshot` takes `Preview()` or `Previews` packages, with `--dark` and
  `--preview`; `tela inspect` prints the layout tree as JSON.
- `examples/counter`, compared with Chromium (layout within 0.01 px, pixels
  equal except glyph antialiasing).
- Tailwind CSS v4.3.3 theme generator (`go generate ./internal/style`).
- `internal/style`: `ComputedStyle`, an interned Tailwind class parser with
  arbitrary values, `/NN` opacity, variants and suggestions for unknown
  classes; Preflight element defaults.
- `internal/layout`: block, flexbox, relative and absolute positioning,
  intrinsic sizes, caching and relayout boundaries; all 828 included Taffy
  v0.14.0 fixtures match Chromium.
- `internal/core`: Node/Element/Box trees, keyed reconciliation, `UseState`,
  a frame-on-demand scheduler, paragraphs, headless rendering and CSS box
  painting (borders, radii, shadows, rings, outlines, gradients, filters,
  backdrop filters, transforms, clipping, stacking contexts) matched against
  Chromium.
- `internal/gfx/raster`: `BackdropFilter`.

### Changed

- Colors are extended sRGB until rasterization, clipped where Chromium clips
  them (ADR-046), instead of CSS gamut mapping.
- Deterministic trigonometry and color conversions everywhere pixels are
  computed (`internal/fmath`, ADR-041).

### Fixed

- Cross-architecture differences in `gfx.Rotate`, `Skew`, `HueRotate`,
  `Point.Len`, COLR transforms and color conversions.
- Review fixes: a data race between raster bands on per-pixel backdrop
  filters, a layout cache key collision, class-cache eviction of strings in
  use, a non-atomic snapshot write, previews declared in `_test.go` files.

## [0.2.0] - 2026-10-12

Phase 2: text. Mixed-script paragraphs (Latin, Arabic, CJK, emoji) render
correctly.

### Added

- Embedded fonts: Inter, JetBrains Mono, Noto Sans Arabic and Noto Color
  Emoji (COLRv1).
- `gfx.DrawGlyphRun` and a raster glyph cache (1/4 px subpixel positions).
- `internal/text`: variable font instances, COLRv1 glyphs, CSS font matching
  and per-grapheme fallback, Parley-style paragraph layout (bidi, shaping,
  UAX #14 line breaking, white-space, justification, ellipsis, line clamp,
  inline boxes), cursors, selection, hit-testing and navigation, optional
  system fonts.
- `examples/text`.

### Fixed

- Fused multiply-adds in `gfx.Affine`.
- Review fixes: a hang on malformed cmap ranges, system font scans blocking
  registered fonts, CJK region ranking.

## [0.1.0] - 2026-10-11

Phase 1: pixels on screen.

### Added

- `internal/gfx`: geometry, colors, paths, paints and the immutable
  DisplayList.
- `internal/gfx/raster`: deterministic CPU rasterizer with analytic
  antialiasing, gradients, clips, layers, strokes and dashes, analytic
  rounded-rect shadows, Gaussian blur and parallel bands.
- `internal/platform`: the backend interface, and headless, Wayland and X11
  backends.
- `examples/shapes` and `tela snapshot`.

[Unreleased]: https://github.com/kuronosu/tela/compare/v0.15.4...HEAD
[0.15.4]: https://github.com/kuronosu/tela/compare/v0.15.3...v0.15.4
[0.15.3]: https://github.com/kuronosu/tela/compare/v0.15.2...v0.15.3
[0.15.2]: https://github.com/kuronosu/tela/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/kuronosu/tela/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/kuronosu/tela/compare/v0.14.16...v0.15.0
[0.14.16]: https://github.com/kuronosu/tela/commits/v0.14.16
[0.14.15]: https://github.com/kuronosu/tela/compare/9badcf5311a5...415af14a5c54
[0.14.14]: https://github.com/kuronosu/tela/compare/50ecf0f4e40f...9badcf5311a5
[0.14.13]: https://github.com/kuronosu/tela/compare/27d2f11f3fca...50ecf0f4e40f
[0.14.12]: https://github.com/kuronosu/tela/compare/8c28d0fd6b91...27d2f11f3fca
[0.14.11]: https://github.com/kuronosu/tela/compare/9140a8594604...8c28d0fd6b91
[0.14.10]: https://github.com/kuronosu/tela/compare/522c5df78b18...9140a8594604
[0.14.9]: https://github.com/kuronosu/tela/compare/f7d79ada4906...522c5df78b18
[0.14.8]: https://github.com/kuronosu/tela/compare/5ecb0ab8c297...f7d79ada4906
[0.14.7]: https://github.com/kuronosu/tela/compare/e233d6414e47...5ecb0ab8c297
[0.14.6]: https://github.com/kuronosu/tela/compare/9dbd637e1840...e233d6414e47
[0.14.5]: https://github.com/kuronosu/tela/compare/0a90cc8fd6d1...9dbd637e1840
[0.14.4]: https://github.com/kuronosu/tela/compare/0763f99791f6...0a90cc8fd6d1
[0.14.3]: https://github.com/kuronosu/tela/compare/94448c484a02...0763f99791f6
[0.14.2]: https://github.com/kuronosu/tela/compare/6adb3f7b5b77...94448c484a02
[0.14.1]: https://github.com/kuronosu/tela/compare/b61ab4ba7c08...6adb3f7b5b77
[0.14.0]: https://github.com/kuronosu/tela/compare/69f32afad63e...b61ab4ba7c08
[0.13.7]: https://github.com/kuronosu/tela/compare/bd13f319e6f5...69f32afad63e
[0.13.6]: https://github.com/kuronosu/tela/compare/6ca765eec581...bd13f319e6f5
[0.13.5]: https://github.com/kuronosu/tela/compare/31942eed7490...6ca765eec581
[0.13.4]: https://github.com/kuronosu/tela/compare/f83006ad72e0...31942eed7490
[0.13.3]: https://github.com/kuronosu/tela/compare/0b9079dc5607...f83006ad72e0
[0.13.2]: https://github.com/kuronosu/tela/compare/1c6fdd344ef8...0b9079dc5607
[0.13.1]: https://github.com/kuronosu/tela/compare/762599617ea9...1c6fdd344ef8
[0.13.0]: https://github.com/kuronosu/tela/compare/02a7f3451f58...762599617ea9
[0.12.6]: https://github.com/kuronosu/tela/compare/1fdb385c0866...02a7f3451f58
[0.12.5]: https://github.com/kuronosu/tela/compare/d0e4da8d6d01...1fdb385c0866
[0.12.4]: https://github.com/kuronosu/tela/compare/064c17e2607d...d0e4da8d6d01
[0.12.3]: https://github.com/kuronosu/tela/compare/8b591f6d4334...064c17e2607d
[0.12.2]: https://github.com/kuronosu/tela/compare/5cbc6f8c238e...8b591f6d4334
[0.12.1]: https://github.com/kuronosu/tela/compare/67d482501a75...5cbc6f8c238e
[0.12.0]: https://github.com/kuronosu/tela/compare/b6b81799732c...67d482501a75
[0.11.0]: https://github.com/kuronosu/tela/compare/6df200aba3bf...b6b81799732c
[0.10.4]: https://github.com/kuronosu/tela/compare/aa3d4166baf5...6df200aba3bf
[0.10.3]: https://github.com/kuronosu/tela/compare/af9d1a17fed2...aa3d4166baf5
[0.10.2]: https://github.com/kuronosu/tela/compare/deb534e2d554...af9d1a17fed2
[0.10.1]: https://github.com/kuronosu/tela/compare/c094ab48460f...deb534e2d554
[0.10.0]: https://github.com/kuronosu/tela/compare/27fc71120919...c094ab48460f
[0.9.2]: https://github.com/kuronosu/tela/compare/35a6450ea361...27fc71120919
[0.9.1]: https://github.com/kuronosu/tela/compare/3f3db9457cd6...35a6450ea361
[0.9.0]: https://github.com/kuronosu/tela/compare/f116cab5dd62...3f3db9457cd6
[0.8.2]: https://github.com/kuronosu/tela/compare/e27ad7c2df3c...f116cab5dd62
[0.8.1]: https://github.com/kuronosu/tela/compare/92afd5b34be2...e27ad7c2df3c
[0.8.0]: https://github.com/kuronosu/tela/compare/bc1f753340c7...92afd5b34be2
[0.7.0]: https://github.com/kuronosu/tela/compare/d8cd2787b3e8...bc1f753340c7
[0.6.0]: https://github.com/kuronosu/tela/compare/98b19f8a3cac...d8cd2787b3e8
[0.5.2]: https://github.com/kuronosu/tela/compare/dc43ae2e4a6c...98b19f8a3cac
[0.5.1]: https://github.com/kuronosu/tela/compare/8a4bf5d5df00...dc43ae2e4a6c
[0.5.0]: https://github.com/kuronosu/tela/compare/924310601c7e...8a4bf5d5df00
[0.4.0]: https://github.com/kuronosu/tela/compare/098ce31c59a0...924310601c7e
[0.3.1]: https://github.com/kuronosu/tela/compare/fc44fd2ce0e1...098ce31c59a0
[0.3.0]: https://github.com/kuronosu/tela/compare/2d5e5ade4e42...fc44fd2ce0e1
[0.2.0]: https://github.com/kuronosu/tela/compare/62f7226b7219...2d5e5ade4e42
[0.1.0]: https://github.com/kuronosu/tela/commit/62f7226b7219
