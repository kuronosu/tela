# Tela Architecture

> Stable document: **what** Tela is and **how** it is built. Progress lives in
> [`ROADMAP.md`](ROADMAP.md). To change a decision, add an ADR in
> [`docs/adr/`](adr/README.md) (§21) instead of rewriting the old one.

## 1. What Tela is

A desktop UI framework written **only in Go**:

- **No cgo, no webview, no native toolkits** (GTK, Qt, Cocoa widgets, Win32 controls). Tela draws every pixel, like Flutter or a browser.
- **Layout and styling as expressive as modern CSS**: the subset covered by Tailwind CSS.
- **JSX/React-like API**: function components, hooks, Tailwind-style classes.
- **Built so an agent (LLM) can create beautiful UIs** without blind trial and error.
- **Platforms**: Linux (Wayland, X11), Windows, macOS.

```go
import (
    "github.com/kuronosu/tela"
    . "github.com/kuronosu/tela/h"
)

func Counter() tela.Node {
    count, setCount := tela.UseState(0)

    return Div(Class("flex items-center justify-center h-full bg-stone-200"),
        Div(Class("flex flex-col items-center gap-6 w-80 p-10 rounded-2xl",
            "bg-stone-50 border border-stone-300 shadow-xl text-stone-800"),
            Span(Class("text-sm font-medium tracking-widest text-stone-500"), Text("COUNT")),
            H1(Class("text-8xl font-bold tracking-tight tabular-nums"), Textf("%d", count)),
            Button(Class("w-full py-3 rounded-xl bg-stone-800 text-stone-100 font-medium",
                "hover:bg-stone-700 active:scale-95 transition"),
                OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }),
                Text("Increment"),
            ),
        ),
    )
}

func main() {
    tela.Main(tela.App{Title: "Demo", Width: 800, Height: 600, Root: tela.C(Counter)})
}
```

### Non-goals

- Not a browser: no HTML, DOM, JavaScript, or full CSS cascade.
- No native look per OS; Tela has its own design system.
- No mobile/web in early versions (the platform layer does not preclude them).

## 2. Hard constraints

Contributions that break these are rejected.

1. **`CGO_ENABLED=0` always**, for every build, test and CI job.
2. **OS access only through:**
   - **Linux:** Wayland and X11 protocols directly over Unix sockets, plus syscalls (and D-Bus, below); the helpers `xdg-open` and `update-mime-database` only when installed (ADR-212).
   - **Windows:** system DLLs (`user32`, `gdi32`, `imm32`, `dwmapi`, `shcore`, `kernel32`; `shell32`, `ole32`, `comdlg32` for desktop services, ADR-178; `advapi32` for Credential Manager and the registry, ADR-209; `combase` for WinRT toasts, ADR-230; `uxtheme` for dark popup menus, ADR-239; `uiautomationcore` and `oleaut32` for UI Automation, ADR-246; `avrt` for audio threads) via `golang.org/x/sys/windows` / `syscall`.
   - **macOS:** Objective-C runtime and system frameworks (AppKit, QuartzCore, CoreGraphics, IOSurface, ADR-278; CoreAudio, MediaPlayer) via `github.com/ebitengine/purego`.
3. **Dependencies:** pure Go only, permissive licenses (MIT, BSD, Apache-2.0, OFL for fonts). Approved list below; new ones need an ADR.
4. **No webview, no Chromium, no external layout engines.**

### Approved dependencies

| Module | Use |
|---|---|
| `golang.org/x/sys` | Unix and Windows syscalls |
| `golang.org/x/image` | Image decoders, font utilities |
| `github.com/go-text/typesetting` | Shaping (HarfBuzz port), bidi, segmentation, font discovery |
| `golang.org/x/text` | `i18n`: language tags and matching, CLDR plural rules (ADR-087; numbers are formatted by `i18n` itself from CLDR data, ADR-266); the X11 backend's COMPOUND_TEXT decoding for XIM (ADR-231) |
| `github.com/ebitengine/purego` | macOS backend; the GPU backend, only with the build tag `telagpu`, since it makes a Linux binary dynamically linked (on Windows it only wraps `syscall`; ADR-281) |
| `github.com/godbus/dbus/v5` | Linux D-Bus: desktop services (portal, notifications, tray; ADR-178) and accessibility (AT-SPI) |
| `github.com/yuin/goldmark` | `kit.Markdown` (ADR-298) |
| `github.com/pion/opus` | Opus in `audio` (ADR-338) |
| `github.com/gen2brain/vpx`, `github.com/gen2brain/gav1d` | VP8 and VP9, and AV1, in `video` (ADR-341); pure-Go ports of libvpx and dav1d, with Go assembly and a `noasm` tag |
| `github.com/jezek/xgb` | X11 client; a patched copy of its core, `xproto` and `bigreq` is vendored under `internal/` (ADR-025). XInput2 and XKB are hand-written on its connection |

**Porting code** from projects in §20 is allowed when the license is compatible (MIT, BSD, Apache-2.0, Unlicense). Keep the original copyright notice in the ported file and list it in `THIRD_PARTY.md`.

## 3. Design principles

1. **Known vocabulary over new vocabulary.** Names copy React (`UseState`, `UseEffect`, `Key`, `OnClick`); classes copy Tailwind v4 verbatim. If an LLM would write it that way in React + Tailwind, it must work in Tela.
2. **Beautiful by default.** Tokens, typography, shadows and components come polished. The easy path is the beautiful path.
3. **Errors that teach.** Unknown classes, misused hooks and impossible layouts yield the cause plus a suggestion (`unknown class "rounded-xxl"; did you mean "rounded-2xl"?`).
4. **Deterministic and observable.** Same tree, same pixels on every platform in tests and snapshots (embedded fonts, own rasterizer). Everything renders without a window and can be inspected as text.
5. **0% CPU when idle.** No change, no frame.
6. **One-way layered dependencies.** Each layer is tested without the layers above it.
7. **Flutter inside, CSS semantics outside.** Layout protocol, trees and pipeline come from Flutter; what users see (flex, grid, classes) behaves like the browser.

## 4. Glossary

| Term | Meaning |
|---|---|
| **Node** | Immutable, cheap UI description returned by `Div(...)` or a component; recreated every build. The interface `Build() tela.Node`, which every struct component implements (ADR-205). ≈ Flutter *Widget*, React *ReactElement*. |
| **Element** | Persistent instance of a Node in the tree. Holds hook state, key, children; performs reconciliation. ≈ Flutter *Element*, React *Fiber*. |
| **Box** | Render object: `ComputedStyle`, layout geometry, knows how to paint itself. ≈ Flutter *RenderObject*. |
| **ComputedStyle** | Typed struct with all style properties resolved (no strings). |
| **DisplayList** | Immutable list of draw commands produced by the paint phase. |
| **Layer** | Subtree painted into its own DisplayList (repaint boundary); the framebuffer is the only raster cache (ADR-061). |
| **Frame** | One full pipeline pass, from events to present. |
| **Semantics** | Parallel tree of roles, labels, states, actions. Used by accessibility, tests and agents. |
| **Backend** | Platform layer implementation for one OS, or `headless`. |

## 5. Layers and packages

```
┌───────────────────────────────────────────────────────────────┐
│ cmd/tela        snapshot, inspect, icons, lint, dev, mcp, new │
│ telatest        Mount without window, simulate input, goldens │
├───────────────────────────────────────────────────────────────┤
│ kit             Styled components (shadcn model; recipes for  │
│                 customization, ADR-129)                       │
├───────────────────────────────────────────────────────────────┤
│ i18n            Message catalogs (ICU), plurals, locale       │
│                 formatting, runtime locale switching          │
├───────────────────────────────────────────────────────────────┤
│ aria            Unstyled behavior hooks (React Aria model) +  │
│                 floating positioning (Floating UI model)      │
├───────────────────────────────────────────────────────────────┤
│ desktop         Dialogs, tray, notifications, app paths,      │
│                 settings store (ADR-178); clipboard, global   │
│                 shortcuts, single instance, registration,     │
│                 secrets, native menus (ADR-213); trash        │
│                 (ADR-216); the app menu bar, roles (ADR-226)  │
│                 printing (ADR-327, ADR-328)                   │
│ audio           Player, streams, now playing (ADR-338)        │
│ video           Player, frames, containers (ADR-341)          │
├───────────────────────────────────────────────────────────────┤
│ tela   +   h    Public API: Run, App, Window, hooks │ elements│
├───────────────────────────────────────────────────────────────┤
│ internal/core   Element tree, reconciler, hooks, scheduler,   │
│                 Box tree, event dispatch, focus               │
├──────────────┬───────────────┬───────────────┬────────────────┤
│ internal/    │ internal/     │ internal/     │ internal/      │
│ gesture      │ anim          │ semantics     │ layout         │
├──────────────┴───────────────┴───────────────┴────────────────┤
│ internal/style   ComputedStyle, Tailwind parser, theme/tokens │
├───────────────────────────────────────────────────────────────┤
│ internal/canvas  Canvas drawing API (ADR-319)                 │
├───────────────────────────────────────────────────────────────┤
│ internal/svg     SVG documents → DisplayList commands         │
├───────────────────────────────────────────────────────────────┤
│ internal/text    Fonts, shaping, paragraphs, glyph cache      │
├───────────────────────────────────────────────────────────────┤
│ internal/gfx     Geometry, color, paths, DisplayList          │
│ internal/gfx/raster   CPU rasterizer, tiles, layers           │
├───────────────────────────────────────────────────────────────┤
│ internal/platform  Backend interface + events                 │
│   ├ wayland ├ x11 ├ win32 ├ cocoa ├ headless └ remote (dev)   │
└───────────────────────────────────────────────────────────────┘
```

### Dependency rules

A package may only import lower layers. Order, bottom to top:

```
platform → gfx → text → svg → canvas → style → layout → {anim, gesture, semantics} → core → tela/h → desktop → audio → video → update → router → oauth → i18n → aria → kit → telatest → cmd/tela
```

- `platform` does not know `gfx`; it receives an `*image.RGBA` framebuffer and damage rects.
- Leaf packages that import nothing from Tela (`internal/fmath`, `internal/utf16x`, `internal/editdist`, `internal/plist` for macOS bundles (ADR-227), `internal/appver` (ADR-294), `internal/darwin`, the macOS bindings over purego (ADR-222), `internal/vk`, the Vulkan bindings (ADR-281), and `internal/watch`, the file watcher of stores and `tela dev` (ADR-253, ADR-259)) may be imported by every layer, `platform` included (ADR-189).
- `layout` does not know `core`; it works on a layout-node interface that `core` implements.
- **Public API:** `tela`, `h`, `desktop`, `audio` (ADR-338), `video` (ADR-341), `update`, `router`, `oauth` (ADR-298), `i18n`, `aria`, `kit`, `telatest`, `cmd/tela`.
- `internal/audio/…` (ADR-338) imports only leaf packages; `audio` and `telatest` import it. `internal/video/…` (ADR-341) imports only leaf packages and `internal/audio/…`; `video` and `telatest` import it.
- `internal/icongen` (`tela icons gen`) imports only `internal/svg` and `internal/gfx`; only `cmd/tela` uses it. `internal/lint` (`tela lint`, ADR-173) imports `internal/style` and `internal/core` (whose role check reads `internal/semantics`) for their validation functions, type-checks with the standard library, and is used only by `cmd/tela` and by the test that checks `docs/llms.txt` (`internal/gen/llmsdoc`, ADR-177). `internal/gate` (the repository's verification gate, ADR-290) is a `main` package run with `go run`: it imports nothing from Tela and runs the go tool and `cmd/tela`. The `fonts/…` packages (ADR-244) import only `tela` and their font files in `internal/assets/fonts`; `telatest` imports them, nothing below it does; `internal/stdfonts` (the deterministic set over `internal/assets/fonts/…`) is imported only by test files, `telatest` and `cmd/tela`. The `hyphen/…` packages (ADR-270) likewise, over `internal/assets/hyphen`; only tests import them. `icons/lucide` is a separate module (ADR-102) that imports only the public packages; nothing in the core module imports it.
- **Everything else lives in `internal/`** until its API stabilizes. Making a package public needs an ADR.

### Repository layout

```
tela/
├── tela.go, app.go, hooks.go, node.go, events.go   # package tela
├── h/                    # elements and props (designed for dot-import)
├── desktop/              # OS services: dialogs, tray, notifications, paths, settings store (ADR-178); clipboard, shortcuts, launches, registration, secrets, menus (ADR-213), trash (ADR-216), the app menu bar and roles (ADR-226)
├── audio/                # sound (ADR-338)
├── video/                # video (ADR-341)
├── router/, oauth/       # navigation, sign-in (ADR-298)
├── i18n/                 # message catalogs, plurals, locale formatting (ADR-087)
│   └── internal/gen/     # go:generate: date and list patterns, week data, number formats and currencies from vendored CLDR JSON
├── aria/                 # behavior hooks, floating positioning
├── kit/                  # styled components (the source of the deferred `tela add`, ADR-129)
├── telatest/
├── internal/
│   ├── platform/{wayland,x11,win32,cocoa,headless,remote,assoc}/
│   │   └── wayland/protocols/   # generated from protocol XML (§15)
│   ├── darwin/           # macOS bindings over purego (Objective-C runtime, CoreFoundation, CoreGraphics; ADR-222)
│   ├── gfx/  gfx/raster/  gfx/pdf/  svg/
│   ├── gfx/gpu/  vk/     # GPU renderer and its Vulkan bindings, only with the build tag telagpu (ADR-281)
│   ├── audio/            # codecs, device drivers
│   ├── video/            # containers, frame clock (ADR-341)
│   ├── icongen/          # SVG directory -> Go file of tela.Icon variables, behind `tela icons gen` (ADR-102)
│   ├── text/  canvas/  style/  layout/  anim/  gesture/  semantics/  core/
│   ├── style/gen/        # go:generate from Tailwind v4 theme (§10)
│   ├── assets/fonts/     # font files, one package per family (go:embed)
│   ├── assets/hyphen/    # TeX hyphenation patterns, compiled by go:generate into one package per language, imported only by hyphen/ and tests (ADR-270)
│   └── stdfonts/         # the deterministic font set of tests, telatest and cmd/tela (ADR-244)
├── cmd/tela/
├── fonts/                # opt-in embedded fonts: inter, jetbrainsmono, notoemoji, notoarabic, a serif, standard (ADR-244)
├── hyphen/               # opt-in hyphenation dictionaries: en, es, fr (ADR-270)
├── icons/lucide/         # separate module (own go.mod): Lucide as tela.Icon variables (ADR-102)
├── looks/               # separate module (own go.mod): platform looks for kit, Windows 11, GNOME, KDE (ADR-197)
├── examples/             # full screens: dashboard, login, settings, chat…
├── site/                 # project website, telaui.dev: Astro + Starlight, own go.mod, built from docs/wiki (ADR-206)
└── docs/
```

## 6. The three trees

```
 Component (Build / func) ──build──▶ Node (ephemeral)
                                │ reconcile by type + key
                                ▼
                             Element (persistent: hooks, key, children)
                                │ creates / updates
                                ▼
                             Box (ComputedStyle, layout, paint)
                                │ parallel
                                ▼
                             Semantics node
```

- **Reconciliation:** a new child with the same type and key as the old one at that position reuses the Element (and its state); otherwise unmount and mount anew. Lists match by key, falling back to position. Dev mode warns on multi-child lists without keys.
- **Primitives vs components:** primitives (`Div`, `Text`, `Img`…) create a Box; components (struct values with a `Build` method, or functions) only produce other Nodes. A struct component is a Node itself, turned into a component node where it is consumed, and its type is its type for reconciliation (ADR-088, ADR-205).
- **Ownership:** an Element owns its Box. The Box tree may contain anonymous Boxes with no Element (scroll layers, portals).
- **Windows:** each window (the main one, and each mounted `tela.Window`) has its own `core.Tree`: box tree, pipeline, input, focus, overlays and semantics. The Trees of an app form one element tree: a child window's root hangs below its `Window` element for context, and Value reads are tracked app-wide (ADR-180).

## 7. Component and state model

- **A component is a struct value with a `Build() tela.Node` method** (value receiver; a `tela.Node` itself, so functions and `Build` return it as is; its fields are its props and its children a field of type `tela.Node`, or `tela.Component`, an alias of it: ADR-205), **or a function**: `func() tela.Node` or `func(P) tela.Node` (ADR-088).
- **Component boundary:** hook state belongs to the component Element being built.
  - Every `Component` value given to an element, and `tela.C(Counter)` and `tela.CP(Card, CardProps{...})`, create their own boundary with their own state.
  - Calling `Counter()` or `Card{}.Build()` directly inside another component runs it in the parent's build: its hooks would take the parent's slots. Dev mode panics with the fix when a hook is called from a function that is neither the component being built (its `Build`, its function, or a function literal inside them) nor a *custom hook* named `UseXxx`/`useXxx`, and detects hook-order changes between builds (ADR-085, ADR-088).
- **Automatic skipping (from Jetpack Compose):** a struct component, and `tela.CP[P comparable]`, compare the new value or props to the old with `==` and skip the build if equal and no state/context it read changed. Free memoization. Non-comparable values always rebuild (for struct components the comparison never panics, ADR-088); `tela.Memo` covers custom equality.
- **Hooks:** `UseState`, `UseReducer`, `UseEffect`, `UseLayoutEffect`, `UseMemo`, `UseCallback`, `UseRef`, `UseTexture` (ADR-315), `UseContext`, `UseID`, `UseValue` (below), `UseSpring`/`UseTween`/`UsePresence`/`UsePresenceTween` (§12; the owner chose these over a `UseAnimation` controller, ADR-080, ADR-091), and `UseMount`, `UseOnce`, `UseEffectDo`, `UseUpdateEffect`, `UseInterval`, `UseTimeout` (the one-shot sibling of `UseInterval`, ADR-171), `UseGo` (ADR-085), `UseAsync` and `UseDebounced` (ADR-298), and `UseDirection`, the direction at the component's position (ADR-155). `tela.Toggle(setOpen)` is a `func()` that flips a bool state with `Update`, and `C`, `CP` and `Memo` take an optional last `Key(id)` (ADR-091). Generic: `count, setCount := tela.UseState(0)`, where `setCount` is a comparable `tela.Setter[int]` with `Set(v)` and `Update(fn)`; `UseStateSet`/`UseStateUpdate` return one of them as a plain func (ADR-051). Same rules as React: same order every build, never inside conditionals or loops.
- **Phase-deferred reads (from Compose):** `tela.UseValue[T]` returns an observable value. Read during build, it schedules a rebuild like state. Read inside a style closure evaluated in a later phase (`Style(tela.TranslateFn(func() (x, y float32) { return pos.Get() }))`), a change only invalidates that phase: layout or paint, no rebuild. This is how drags, scroll-linked effects and progress bars stay smooth.
- **Context:** `tela.CreateContext[T](def)`, `ctx.Provider(value, children...)`, `tela.UseContext(ctx)`. Only Elements that read a context rebuild when it changes (dependency tracking, like `InheritedWidget`).
- **Concurrency:**
  - The whole tree lives on the **UI thread**.
  - State setters and `UseValue.Set` are safe from any goroutine: they enqueue the update and request a frame.
  - `tela.Post(func())` runs arbitrary code on the UI thread; with several apps in a process (parallel tests), on the one whose UI thread or `UseGo` goroutine posts (ADR-292).
- **Effects:** `UseEffect` runs after the frame is presented; `UseLayoutEffect` after layout, before paint. Cleanups run on unmount or before the effect re-runs.
- **Reloads:** under `tela dev`, a hook slot is the same slot in the next build when its component's path from the root and its whole hook signature (kind and value type of every hook) are unchanged; then serializable state is kept (ADR-113), with what Tela's own hooks hold, a component renamed in place and an IME composition (ADR-309).

## 8. Frame pipeline and scheduler

```
event/vsync
  │
  ├─1 Input       platform events → hit-test → gestures → handlers
  ├─2 Animate     tickers advance with the frame clock
  ├─3 Build       Elements marked needsBuild, tree order
  ├─4 Style       resolve ComputedStyle for dirty Boxes
  ├─5 Layout      Boxes with needsLayout (honoring relayout boundaries)
  ├─6 Paint       layers with needsPaint → one DisplayList per layer;
  │               floating elements placed first (float pass, ADR-096)
  ├─7 Semantics   built on demand for consumers (ADR-058)
  ├─8 Raster      rasterize in parallel (goroutines per tile)
  └─9 Present     composite layers → framebuffer → backend.Present(damage)
       │
       └─ after present: UseEffect and pending cleanups
```

- **Dirty flags:** `needsBuild`, `needsStyle`, `needsLayout`, `needsPaint`, `needsSemantics`. Marking a node dirty requests a frame; each phase processes only marked nodes. A leaf whose content changed lays out its ancestors only if its results changed, and the paint phase places only the boxes whose place can have changed (ADR-280).
- **Scheduler:**
  - Nothing dirty and no active animations → no vsync request (0% idle CPU).
  - Frames align to the backend's vsync/frame callback: `wl_surface.frame`, `DwmFlush` or a timer on Windows, a display link on macOS (`NSView.displayLink`, `CVDisplayLink` on macOS 13; ADR-222).
  - A window without frames (hidden, minimized) still commits: phases 1–7 and its effects run without raster or present, paced like frames; it rasterizes in full when shown (ADR-185).
- **Threads:**
  - **UI thread:** the OS main thread, locked with `runtime.LockOSThread` in `tela.Run`. It runs the platform event loop, phases 1–7 and present, since Win32 and AppKit require thread affinity.
  - **Raster workers:** a goroutine pool (≈ `GOMAXPROCS`) for phase 8, working from immutable DisplayLists with no shared mutable state.
  - **Pipelining:** while frame *N* rasterizes, the UI thread may process input for frame *N+1*. DisplayLists are immutable, so no races.

## 9. Layout

### Internal protocol (Flutter style)

**Constraints go down, sizes go up, parent sets position.**

```go
type Constraints struct{ MinW, MaxW, MinH, MaxH float32 } // MaxW may be +Inf
// Box.Layout(c Constraints) Size  → parent then assigns Offset
```

- Single pass, O(n), in the common case.
- **Intrinsic sizes** (min-content, max-content) are computed separately, only when an algorithm needs them (e.g. flex-basis `auto`, grid `auto` tracks). Cached per `(Box, Constraints)` and invalidated by `needsLayout`.
- **Relayout boundary:** a Box with an explicit px width and height and `overflow` other than visible/clip in both axes does not propagate relayout to its ancestors unless its size or baseline changes (ADR-043; tight constraints alone are not a boundary, since a flex item's are derived from its content).

### Algorithms (CSS semantics outside)

**Taffy** (Rust) is the implementation reference; its test fixtures (derived from Web Platform Tests) are the conformance suite.

| Algorithm | Scope |
|---|---|
| **Flex** | Complete: direction, wrap, grow, shrink, basis, `gap`, `justify-*`, `align-*`, `order`, `margin: auto` |
| **Grid** | Tracks with `px`, `%`, `fr`, `auto`, `min-content`, `max-content`, `minmax()`, `fit-content()`, `repeat()` with `auto-fill`/`auto-fit`; explicit and auto placement (dense too); `span`; named lines and areas; `gap`; self and content alignment; absolutely positioned items in grid areas (ADR-073) |
| **Block** | Simple vertical stacking, **no margin collapsing** |
| **Positioning** | `relative`, `absolute` (to nearest positioned ancestor), `fixed` (to window), `sticky`; a transformed or filtered ancestor contains both (ADR-077) |
| **Overflow** | `visible`, `hidden`, `clip`, `scroll`, `auto`. A scroller is a Box with its own layer and smooth scrolling |

- **Box model:** always `box-sizing: border-box`.
- **Direction:** `h.Dir` (HTML's `dir`: `rtl`, `ltr`, `auto`) sets the inline base direction, inherited like CSS `direction`. Under `rtl`, flex rows, grid columns, block auto margins, absolute static positions and scroll origins mirror as in Chromium, and logical utilities resolve against it (ADR-090). Components read it with `tela.UseDirection()` (ADR-155).
- **Defaults:** `display` is `block`. Inline elements (`Span`, `A`) only exist inside a text context (§11); `absolute` and `fixed` ones are blockified like any positioned box, and out-of-flow boxes do not split the inline content around them (ADR-176): their static position is their place on the line (Blink's out-of-flow inline item: the box's left or right edge there, by the bidi direction), and a `relative` inline element moves with its content and is the containing block of its absolute children (ADR-268).
- **Virtualization (from TanStack Virtual / Flutter slivers):** `h.VirtualList(count, estimateSize, renderItem)` (`renderItem` is a `func(int) tela.Node`, which may return a struct component; ADR-097, ADR-205) builds only visible items plus overscan. It supports variable item sizes measured on the fly, keeps scroll position stable when measurements correct estimates, and provides `ScrollToIndex`.

## 10. Style system

### Style sources and precedence

Resolved in this order; on conflict, **last wins**:

1. Primitive defaults (e.g. `Button` has no background but has `cursor-pointer`; an `A` with `Href` has `cursor-pointer`, as the browser's `a:any-link`, ADR-271).
2. Classes in `Class("...")`, in order of appearance. `Class` may repeat; values concatenate.
3. Typed props in `Style(...)` for dynamic values: `Style(tela.Width(w), tela.Bg(c))`.

There is **no cascade, specificity or selectors**. Inheritance applies only to the properties CSS inherits: text properties (`color`, `font-*`, `line-height`, `letter-spacing`, `text-align`, `text-transform`, `white-space`, `text-decoration`…) plus `cursor`, `visibility`, `pointer-events`, `user-select` (ADR-042), `direction` (set with `h.Dir`, ADR-090), the language (`lang`, set with `h.Lang`; at the root the app's default language, ADR-269) and the SVG paints `fill`, `stroke` and `stroke-width` (ADR-098).

### Classes (Tailwind v4 vocabulary)

- **Reference:** Tailwind CSS v4: palette, spacing, radius, shadow and type scales. Unambiguous v3 aliases are accepted (e.g. `bg-gradient-to-br` → `bg-linear-to-br`).
- **Variants:**
  - State: `hover:`, `active:`, `focus:`, `focus-visible:`, `focus-within:`, `disabled:`, `checked:` (an element whose `h.AriaChecked` is true: Tela has no native checkbox; ADR-100), and the `aria-*` variants `aria-busy:`, `aria-checked:`, `aria-disabled:`, `aria-expanded:`, `aria-hidden:`, `aria-invalid:`, `aria-pressed:`, `aria-readonly:`, `aria-required:`, `aria-selected:` (also `group-aria-*:`, `peer-aria-*:`), which match when the element's `h.Aria…` prop is true (ADR-097, ADR-131), and `aria-[sort=ascending|descending|other|none]:` for `h.AriaSort` (ADR-131, ADR-248) and `aria-[current=page]:` (also `step`, `location`, `date`, `time`, `true`) for `h.AriaCurrent` (ADR-171).
  - Structural: `first:`, `last:`, `odd:`, `even:`, `group-hover:`/`group-*` (ancestor has class `group`), `peer-*` (preceding siblings only).
  - Environment: `dark:`, `motion-reduce:`, `contrast-more:` (the system's high contrast, ADR-209), `print:` (on pages, ADR-328), breakpoints `sm: md: lg: xl: 2xl:` (window width at least), their `max-sm:` … `max-2xl:` (window width below the breakpoint), the arbitrary `min-[600px]:` and `max-[40rem]:`, all stackable (`md:max-xl:`; ADR-097), `starting:` (CSS `@starting-style`, §12), `rtl:`/`ltr:` (the element's direction, ADR-090).
- **Arbitrary values:** `w-[320px]`, `bg-[#1e1e2e]`, `grid-cols-[200px_1fr]`. The only arbitrary properties are `[clip-path:…]` (ADR-079), the animation longhands `[animation-delay:…]`, `[animation-duration:…]`, `[animation-timing-function:…]`, `[animation-iteration-count:…]`, `[animation-direction:…]`, `[animation-fill-mode:…]` and `[animation-play-state:…]` (ADR-248, ADR-256, ADR-263), and the grid's `[grid-template-areas:…]` and `[grid-area:…]` (ADR-268). **Color opacity:** `bg-white/15`.
- **Parsing:**
  - Each class string is parsed once and interned (cache: `string` → slice of ops on `ComputedStyle`).
  - Variants produce conditional styles evaluated against Element state (hover, focus…).
- **Unknown classes:** a visible error in dev mode (log and inspector) with the closest class by edit distance. `tela lint` catches them statically in literals.

### Theme and tokens

- The theme is a Go struct: colors, spacing, radii, shadows, fonts, breakpoints, easing curves.
- **Generated, not hand-copied:** `go generate` in `internal/style/gen` reads the Tailwind v4 theme source (CSS, vendored) and emits the Go default theme. The class vocabulary used for suggestions is the parser's supported utilities expanded with the theme keys (ADR-037). OKLCH colors are converted to extended sRGB at generation time, without gamut mapping (ADR-046).
- Semantic color tokens with shadcn/ui's names (`bg-primary`, `text-muted-foreground`, `border-border`) work in every color utility and resolve when a style is computed, for the color scheme of the element: the app's, or a subtree's `h.Scheme`. `App.Theme` (colors, radius, fonts) can be swapped at runtime (`tela.SetTheme`); `App.ClassAliases` names class combinations; `UseTheme` reads the tokens in Go (ADR-089).

### CSS subset

**Fully implemented:**
- **Layout:** flex, grid, positioning (including `sticky`), overflow and scrolling.
- **Sizing and spacing:** `width`, `height`, `min-*`/`max-*`, `aspect-ratio`, padding, margin (no collapsing), `gap`.
- **Backgrounds and borders:** colors; linear, radial and conic gradients; multiple background layers; background images (`bg-[url(…)]` from the file systems registered with `tela.Assets`, SVG files included, or `tela.BgImage`; size, position, repeat, origin, clip, `bg-clip-text`, `bg-blend-*`; ADR-079, ADR-098); per-side borders; per-corner `border-radius`; `outline` with offset.
- **Effects:** multiple and `inset` `box-shadow`, `opacity`, `filter` (`blur`, `brightness`, `contrast`, `grayscale`, `saturate`, `drop-shadow`…), `backdrop-filter`, `mix-blend-mode`, `clip-path` basic shapes (written as the arbitrary property `[clip-path:circle(50%)]`, ADR-079), masks (`mask-[url(…)]` and Tailwind v4's gradient masks with their size, position, repeat, origin, clip, mode and composite utilities; ADR-098).
- **Images and icons:** `Img` from decoded images, `tela.Assets` paths, bytes or any `fs.FS` (PNG, JPEG, GIF, WebP and vector SVG); `h.Texture`, an external texture's last frame (ADR-315); `h.Canvas`, a paint-phase draw function (ADR-319); `object-fit` and `object-position`, `h.Tint`; `h.Icon` with `tela.Icon` SVG documents; the SVG paint utilities `fill-*`, `stroke-*` and `stroke-<n>` (ADR-098).
- **Motion:** 2D `transform` (`translate`, `scale`, `rotate`, `skew`, `origin`), `transition` on any animatable property.
- **Interaction:** `cursor`, `pointer-events`, `user-select`, `visibility`, `z-index` within parent.
- **Text:** see §11.

**Limited:**
- **`calc()`:** `+ - * /` of lengths and numbers, nested, with percentages; `min()`, `max()` and `clamp()` without percentages.
- **Keyframes:** only the predefined classes (`animate-spin`, `animate-pulse`, `animate-ping`, `animate-bounce`); other motion uses the Go animation API (§12).
- **Inline:** rich text with decorated inline boxes and atomic inlines (§11); no `vertical-align` on spans.
- **`z-index` / stacking contexts:** simplified model (§13).
- **`divide-*`:** Tailwind v4's rule (every child but the last), applied before the child's own classes (ADR-203).

**Not implemented (use instead):**

| Feature | Use instead |
|---|---|
| `float`, `clear` | flex or grid |
| Margin collapsing | `gap`, or `space-y-*` (a margin on every child but the last, as in Tailwind v4: ADR-070) |
| `display: table` | `kit` Table built on grid; `table-header-group`, `table-footer-group` are `contents` repeated on pages (ADR-330) |
| Cascade, specificity, selectors, `!important`, `@layer` | Explicit styles and variants |
| `::before` / `::after` / `content` / counters | Regular nodes |
| CSS variables / `var()` (an app's own) | Theme tokens and arbitrary values; the theme's own variables (`var(--color-*)`, `var(--radius)`, `var(--spacing)`) work in arbitrary values (ADR-202) |
| `box-sizing: content-box` | Nothing: always `border-box` |
| `@import`, `@supports`, vendor prefixes, quirks | Nothing |
| `@page`, other `@media print` rules | `print:`, `break-*` and `tela.PDFOptions` (ADR-328, ADR-330) |
| SVG `url()` filters, `clip-path` with `url()`, `path()` or reference boxes | Native filters and basic shapes `[clip-path:inset()/circle()/ellipse()/polygon()]` |
| Units `cm`, `in`, `pt`, `pc`, `ex` | Supported units (below) |
| Vertical `writing-mode`, ruby, multi-column, `shape-outside` | Nothing |

**Supported units:** `px` (logical pixels, multiplied by display scale), `rem` (16px default, theme-configurable, times the system's text scale unless the app turns it off: ADR-209), `em`, `%`, `vw`, `vh`, `fr`, `ch` (approximate). Border and outline widths and outline offsets snap to whole device pixels (at least one) at the display scale, in layout as in paint, as Blink computes them (ADR-273).

## 11. Text

- **Shaping, bidi, segmentation:** `go-text/typesetting`. A paragraph's bidi base level is its block's direction (`h.Dir`, ADR-090); `text-start`/`text-end` and the default alignment follow it; `Paragraph.Bidi` adds embeds, isolates and overrides, and an inline with `h.Dir` is an isolate (ADR-332).
- **Text layout (modeled on Linebender's Parley):** the layer above shaping that `go-text` does not provide:
  - styled runs → shaped lines;
  - line breaking per UAX #14 (word wrap, `break-words`, soft hyphens, hyphenation);
  - cursor positions, selection rectangles, hit-testing (point → character index);
  - word/line navigation.
- **Fonts:**
  - **System fonts by default** (discovery via `go-text` fontscan); the generic families (`system-ui`, `sans-serif`, `serif`, `monospace`, `emoji`…) resolve per OS, and no font is in the binary unless the app imports one (ADR-244).
  - **Opt-in embedded fonts** (`go:embed`, OFL): `tela.App.Fonts`, from the app's own files (`tela.FontData`, `tela.FontFS`) or Tela's packages `fonts/inter`, `fonts/jetbrainsmono`, `fonts/notoemoji`, `fonts/notoarabic`, a serif and `fonts/standard` (all of them). A file is parsed when text first needs it.
  - **Snapshots and tests use the app's fonts and `fonts/standard` only**, never system fonts, so they are deterministic across machines (ADR-008).
  - **Fallback:** the requested families, a per-script family list, the app's fonts, then the system's. CJK lists put the families of the text's language region first; installed families rank by design, weight distance and region, and a paragraph keeps one installed family per script (ADR-269).
- **Paragraphs:** a text node contains styled runs (`Text`, `Span`, `Strong`, `Em`, `Code`, `A`) and atomic inline-level boxes (`inline-block`, `inline-flex`, buttons, inline images: laid out like any box and placed on the line by `vertical-align`). Inline elements are CSS inline boxes: their horizontal margins, borders and padding take space on the line, and their backgrounds, borders and radii are painted per line fragment (ADR-066); a positioned one's relative offset moves its fragments, painted after the paragraph (ADR-268).
- **Line boxes:** CSS 2.1 §10.8, quantized like Blink's in device pixels at the display scale: font ascent, descent and line gap rounded to whole device pixels, half-leadings rounded down to whole device pixels; layout results stay in logical px, so they depend on the scale as Chromium's do (ADR-159).
- **Properties:** `font-family`, `font-size`, `font-weight` (incl. variable fonts), `font-style` (a weight or style no face has is synthesized as in Chromium: emboldened outlines, a -1/4 skew; ADR-269), `lang` (`h.Lang`: shaping picks the language's glyph forms, ADR-269), `line-height`, `letter-spacing`, `text-align`, `text-transform`, `text-decoration` (underlines and overlines skip the glyphs' ink, as Chromium's default `text-decoration-skip-ink: auto`; Tailwind has no utility for it: ADR-273), `white-space`, `text-wrap` (`text-balance` and `text-pretty` break lines as Blink does, ADR-166), `hyphens` (soft hyphens break with a hyphen; `hyphens-auto` hyphenates as Chromium with the app's dictionaries, `tela.App.Hyphenation`, opt-in packages `hyphen/en`, `hyphen/es`, `hyphen/fr`; ADR-270), `text-overflow: ellipsis`, `line-clamp-*`, `tabular-nums`.
- **Glyph raster:**
  - Same path machinery as the rasterizer.
  - Glyph cache keyed by (font, size, quantized subpixel offset), respecting display scale. Under scale/translate transforms the pen x snaps to 1/4 device pixel and the baseline y to whole device pixels, halves up like box edges (a float32 hair below a half counts as the half, ADR-273); other transforms and large glyphs fill the outline directly (ADR-029).
  - Grayscale antialiasing (no RGB subpixel) so output is identical across platforms.
- **Text editing (`Input`, `Textarea`):** cursor, mouse/keyboard selection, undo/redo, clipboard. **IME** composition arrives from the backend as `IMEEvent` batches (delete surrounding text, commit, new preedit; an empty preedit ends the composition) and `IMESessionEvent`s; the field reports its caret area, purpose and surrounding text with `Window.SetTextInput` (ADR-068).
- **Static text** is selectable unless `select-none`, as on the web: one range of paragraphs per root (the window's content, or a portal), made with the mouse as in Chromium, painted with the fields' selection colors, copied with Ctrl/Cmd+C; Buttons, draggables and aria presses start none (ADR-271).

## 12. Animation

- **Clock:** a `Ticker` bound to the scheduler's frame clock; frames are requested while any ticker is active. With `motion-reduce` on (system or theme preference), transitions take 0 time. The pieces (easing, springs, interpolation, keyframes, the ticker) live in `internal/anim`, which `core` drives (ADR-076).
- **Implicit transitions:** `transition`, `duration-*`, `ease-*` and `delay-*` interpolate animatable `ComputedStyle` properties on change, following CSS Transitions Level 1 (retargeting, reversing; a theme, color scheme or text scale change applies at once unless `App.ThemeTransitions` is set, ADR-276), and `animate-spin`, `animate-ping`, `animate-pulse` and `animate-bounce` run Tailwind's keyframes (same mechanism as Flutter's `AnimatedContainer`; ADR-076).
- **Explicit animation:**
  - No `UseAnimation` controller object: the owner chose declarative hooks plus an imperative `Animate` (ADR-080); repeating motions use `animate-*` classes or a loop of `Animate` with `OnDone`.
  - `UseSpring(target, opts...)` and `UseTween`: follow a target that changes between builds, interruptible, keeping velocity, starting at the target or at the `Initial(v)` option (ADR-088); `Animate(v, target, opts...)` animates any `UseValue` from handlers, effects or goroutines. Typed over `float32`, `Color`, `Point`, `Size`, `Rect` (ADR-080); `OnDone` and `Velocity` options, and the paint-phase color props `BgFn` and `TextColorFn` (ADR-082) and `BackgroundGradientFn` (ADR-250).
  - All of these feed `UseValue` (§7), so they animate without rebuilds.
- **Enter/exit:** `Presence` keeps a removed child mounted, inert, until its exit ends (like `AnimatePresence`): its `Exit` classes transition and its `UsePresence` components call `done`. Entrances use the `starting:` variant (CSS `@starting-style`) on any box that starts being rendered, once per showing (ADR-080, ADR-272).
- **Layout animations (from Motion):**
  - `AnimateLayout()` on a Box animates any change in its laid-out position/size (reorder, expand) from old box to new box, FLIP style, using transforms: layout runs once per change, and the box is drawn through a translation and scale (radii and shadows corrected, nested animated boxes counter-scaled) that goes to the identity; its frames only composite (ADR-081).
  - `LayoutID("x")` animates an element between two places in the tree (shared element transition): a box that mounts starts from the box of the element with its ID that unmounted in the same commit or is exiting.
  - Trivial for Tela because it owns layout and knows both boxes.
- **Performance:** animating `transform` and `opacity` only touches layer compositing. Animating layout properties is possible but costlier.

## 13. Graphics and rendering

### DisplayList

- The paint phase emits commands into one DisplayList per layer:
  - Shapes: `FillRect`, `FillRRect`, `FillPath`, `StrokePath`.
  - Content: `DrawGlyphRun`, `DrawImage`.
  - Shadows: `DrawShadow` (incl. inset).
  - State: `PushClip(RRect|Path)`/`PopClip`, `PushTransform`/`PopTransform`, `PushLayer(opacity, blend, filter, mask)`/`PopLayer`, `BackdropFilter`. A mask is painted content (a display list) used as alpha or luminance coverage of the layer (ADR-074). A layer's filter may be an SVG filter graph, evaluated by the rasterizer (ADR-322).
- **Paints:** solid color or gradient (linear, radial, two-point focal, conic; with stops and an interpolation color space, Oklab by default like Tailwind v4's named utilities, sRGB for gradients written as CSS text unless they say `in oklab`; ADR-023, ADR-158). Linear, radial and focal gradients pad, reflect or repeat (ADR-095). Images tile (ADR-319); display lists tile as SVG patterns (ADR-323).
- **Coordinates:** float32 in logical pixels; display scale is applied at raster time.

### CPU rasterizer (initial and reference backend)

- **Antialiasing:** analytic per-cell coverage; overlapping contours of one path cover their union (ADR-325, ADR-337). Axis-aligned rects and rounded rects have fast paths.
- **Stroking:** path stroking (joins, caps, dashes) and curve flattening follow kurbo's algorithms; curves are flattened before offsetting (ADR-026).
- **Color:** premultiplied RGBA8 in sRGB. **Blending happens in sRGB space, like browsers**, so colors and gradients match Tailwind on the web; blend modes follow W3C Compositing and Blending on those values (ADR-074). Colors are extended sRGB until rasterization: solid paints clip per channel, gradients interpolate unclipped stops and clip each pixel, as Chromium does (ADR-046).
- **Determinism:** float code in `gfx`, `raster` and every layer that feeds them is fusion-safe (ADR-041) (explicit rounding conversions; transcendental functions from `internal/fmath`), so pixels are bit-identical across CPU architectures (ADR-027).
- **Parallelism:** tiles on parallel goroutines.
- **Shadows:**
  - Rounded-rect shadows (the common case, all Tailwind `shadow-*`) use **Evan Wallace's closed-form analytic Gaussian** (erf-based): no blur pass.
  - Arbitrary-shape shadows (`drop-shadow`), `filter: blur` and `backdrop-blur` use a separable Gaussian approximation (three box-blur passes; an exact kernel for small radii; large radii blurred at a reduced resolution, and backdrop filters computing only the pixels they draw, in parallel bands, ADR-078). A backdrop filter's output is cached while its input is unchanged, or when an earlier input returns (ADR-200, ADR-275); the rasterizer's scratch buffers and the cache's spares are released when recent frames do not use them and after a second at rest (ADR-241); other blur results are not cached: the persistent framebuffer is the only raster cache (ADR-028, ADR-061). Stroke outlines (icons, dashes) are cached per path, style and tolerance, as geometry, and aged like the scratch.
- **Layers and caching:**
  - Layers are display lists (ADR-061): the root; a chunk for each scroll container whose content can move; a deferred layer for each stacking context with paint-phase deferred props (`TranslateFn`, `OpacityFn`, animated transforms and opacity); the scrollbars; and a text field's content.
  - Unchanged layers are only composited again. The persistent framebuffer is the main raster cache, so incremental frames stay bit-identical to full ones; a damaged rectangle whose pixels differ only from a list position on is rendered from there over the framebuffer or a snapshot of the previous frame (ADR-275). A paint records again only the layers whose lists read a box that changed (ADR-204); a box that paints enough is a group, a list of its own inside the list that paints it, so a small change records a small list (ADR-274).
- **Damage tracking:** the union of changed rects is computed; only that region is rasterized and presented. The backend receives the damage list.
- **z-index and stacking contexts:**
  - Paint in tree order; `z-*` reorders among siblings.
  - A positioned Box or flex item with `z-*`, or a Box with `opacity` < 1, `transform`, `filter`, `backdrop-filter`, a blend mode, a `clip-path`, a mask or `isolate`, creates a stacking context (ADR-045, ADR-079, ADR-098).
  - Overlays mount into a **portal layer** above the root via `h.Portal(...)` (ADR-077).

### GPU backend (future)

- Consumes the **same DisplayList**; nothing above `gfx` changes.
- **Fixed set of precompiled shaders** (rounded rect with border and analytic shadow as one primitive, like GPUI's quads; gradient; blur; glyph atlas; image; composite).
- **Design** (ADR-282): an encoder without build tags turns a list into passes and instance batches, and a device (Vulkan first) executes them. One instanced quad pipeline (with a plain one for the insides of shapes, ADR-287) draws rectangles, rounded rectangles, analytic shadows, images and coverage masks, with solid paints or gradient ramps baked by the rasterizer's code; glyphs, path clips and the paths and strokes the shader cannot cover are coverage rasterized on the CPU into an atlas, the others covered by the shader from their edges, or from the boundary of their union where contours cross or nest (ADR-326, ADR-333). Layers and backdrop filters use blur, color matrix, blend and composite passes on pooled targets.
- Vulkan (Linux, Windows), Metal (macOS), optional D3D11 (Windows), via purego/syscall.
- **Opt-in** (ADR-281): compiled only with the tag `telagpu`, chosen at run time with `TELA_RENDERER=cpu|gpu` (the GPU by default under the tag, the CPU rasterizer when no device initializes). Without the tag a Linux binary stays static.
- **Presenting** (ADR-281): the renderer (`internal/gfx/gpu`, over the Vulkan bindings of the leaf `internal/vk`) draws into images it owns. It reads the damage back into the framebuffer for `Window.Present`, or, on Linux, exports the images as dmabufs for an optional window capability (`zwp_linux_dmabuf_v1`, DRI3 with Present), since Vulkan's own Wayland and XCB surfaces need libwayland and libxcb. Windows presents through a `VK_KHR_win32_surface` swapchain on the HWND (ADR-289), macOS will through a `CAMetalLayer`.
- **In core** (ADR-284): the Host owns one device and renderer, with a target per window; a frame renders its damage on the GPU and reads it back into the framebuffer. Dmabufs imported into textures are drawn by that device (ADR-316). Any GPU error draws the frame with the CPU rasterizer and leaves the window on it. The GPU is the default on every hardware device, integrated ones included; a software device only with `TELA_RENDERER=gpu` (ADR-288). A window that presents dmabufs gets its frames without a copy, from a swapchain of exported images that receive the damage from the target (ADR-285); a Win32 window is presented through a swapchain on it, whose images receive the damage the same way (ADR-289); the others, transparent windows included, are read back. The GPU keeps filtered backdrops between frames and skips hidden and repeated work (ADR-286).
- The CPU rasterizer stays the reference for goldens and headless; GPU output is compared with it within a tolerance kept in the comparison test (ADR-282).

## 14. Input, events and focus

- **Events:**
  - Pointer: `MouseEvent`, `PointerEvent` (mouse, touchpad, pen).
  - Scroll: `WheelEvent` with precise deltas.
  - Keyboard: `KeyboardEvent` (ADR-056) following winit's model: **physical key** (scancode-based position), **logical key** (layout-dependent meaning) and **text** (produced characters) as three separate fields, plus modifiers and repeat flag. Events with modifiers have `CmdOrCtrl()`: Meta (Command) under the Mac flavor, Ctrl elsewhere; the flavor (key bindings, word rules, primary modifier) is the Tree's `Config.Flavor`, the host's by default (ADR-221).
  - Text fields and forms: `InputEvent` (beforeinput), `ChangeEvent` (React's onChange), `CompositionEvent`, `SelectEvent`, `SubmitEvent` (ADR-069).
  - Focus: `FocusEvent`.
  - Drag and drop, HTML's model through the OS (ADR-209, ADR-211): `DragEvent` with a `DataTransfer`; an `h.Draggable` element's drag gesture fills it in `OnDragStart`, and targets get `OnDragEnter`, `OnDragOver` (whose `PreventDefault` accepts), `OnDragLeave` and `OnDrop`, which bubble; editable text fields take text drops by default (ADR-253); a drag near the edges of a scroll container, or of a field whose text overflows, scrolls it as in Chromium (ADR-265, ADR-272).
- **Propagation:**
  - Hit-testing over the Box tree honors clips, transforms and `pointer-events`.
  - Events bubble from target to root, with `e.StopPropagation()` and `e.PreventDefault()`.
  - No capture phase (can be added by ADR if needed).
- **Gestures:** a Flutter-style **gesture arena**: tap, double-tap, long-press, drag and pan recognizers compete for a pointer sequence; one wins. High-level handlers (`OnClick`, `OnDrag`…) are built on it.
- **Focus:** a focus tree with tab order following tree order plus `TabIndex`; focus traps for modals (a containing focus scope keeps the focus inside against Tab, presses and scripts, and takes it back when the focused element unmounts; ADR-160, ADR-168); `focus-visible` only activates on keyboard navigation (text fields match it on mouse focus too, as in Chromium; ADR-069). A modal overlay makes everything outside it inert, and `h.Inert` (HTML's `inert`) a subtree: not hit, not focusable, hidden from the semantics tree (ADR-096).
- **Cursors:** declared by style (`cursor-*`), resolved by the backend; `cursor: auto` is the text cursor over selectable text, the arrow elsewhere (ADR-271).

### Behavior hooks (`aria` package, React Aria model)

Component *behavior* is separate from *styling*. `aria` provides unstyled hooks that implement interaction and accessibility correctly; `kit` adds the look.

- `UsePress`: a consistent "press" across mouse, touch, pen and keyboard; cancels when the pointer leaves.
- `UseHover`: ignores touch-emulated hover.
- `UseFocusRing`, `UseFocusScope` (trap and restore focus; a `FocusManager` moves it).
- `UseButton`, `UseToggleButton`, `UseCheckbox`, `UseSwitch`: a press plus role, aria state, tab stop and an integrated, controlled or uncontrolled, toggle state.
- Every hook takes an options struct and returns a struct whose `Props` field is one `tela.Prop` (several merged with `core.MergeProps`); see ADR-100.
- Collections: `UseListBox`, `UseMenu`, `UseTabs` (ADR-104), `UseSelect`, `UseCombobox` (ADR-105), with arrow-key navigation and typeahead.
- Choices and ranges: `UseRadioGroup`, `UseToggleGroup`, `UseSlider`, `UseProgressBar`, `UseMeter` (ADR-132).
- Menus beyond the menu button: `UseMenuBar` and `UseContextMenuTrigger` (ADR-133); submenus through `UseMenu`'s `SubmenuKeys` and `SubmenuTrigger`, and a right or Control click selects an unselected list box option before its context menu (ADR-247).
- Dates: `UseCalendar` and `UseRangeCalendar` over the comparable `aria.Date` type, with the names, headings and first weekday of `i18n` (ADR-134).
- Colors: `UseColorState` (the color a picker shares), `UseColorArea`, `UseColorSlider`, `UseColorField`, with the `HSB` and `HSL` types and hex parsing (ADR-135).
- `UseOverlay` (dismiss on outside press or Esc, modality), `UseDialog`, `UsePopover`, `UseOverlayTrigger`, `UseMenuTrigger`, `UseTooltipTrigger` (ADR-101).
- **Floating positioning (port of Floating UI, ADR-099):** `UseFloating(anchor, opts...)` with `Placement`, `AnchorRect` (virtual anchors), `Offset`, `Flip`, `Shift`, `Size`, `Arrow`, `Hide` and `AutoPlacement` as functional options applied in the order given, and a result with `Props`, `ArrowProps` and the final `Placement`. Every popover, tooltip, menu and select uses it.
- **Engine (ADR-096):** `aria` imports `internal/core` for what hooks cannot do alone: anchored positioning in the same frame (a float pass in the paint phase runs the ported `computePosition` on the painted rectangles; autoUpdate without frames of its own), `UseSize`, the overlay stack (Escape and outside presses reach the top overlay only; ADR-191), modality, focus scopes with auto-focus and the focus manager.

## 15. Platform layer

### Interface

Defined in `internal/platform`; its `doc.go` holds the full contract. The backend calls the app (ADR-024):

```go
type Backend interface {
    Name() string
    NewWindow(WindowOptions) (Window, error) // shown at its first Present
    Run(Handler) error              // blocks on the main thread until Quit or connection failure
    Quit()                          // safe from any goroutine
    Wake()                          // safe from any goroutine; coalesces into one WakeEvent
    Now() time.Duration             // frame clock: time base of FrameEvent and input events
    Clipboard() Clipboard           // async ReadText, WriteText; Data by MIME type (ADR-210)
    Settings() SystemSettings       // dark mode, reduced motion…; changes arrive as SettingsEvent
    Desktop() Desktop               // OS services (Desktop below); never nil, ErrUnsupported when missing
}

type Window interface {
    Metrics() Metrics               // logical size + scale from the last delivered ConfigureEvent
    RequestFrame()                  // coalesces; a FrameEvent follows at vsync / frame callback
    Present(fb *image.RGBA, damage []image.Rectangle) error // physical px; copied before return
    SetTitle(string); SetCursor(Cursor); SetSize(Size)
    SetTextInput(*TextInputState); ResetTextInput() // IME: focused field's caret area, purpose, surrounding text
    Close()
}

type Handler interface{ HandleEvent(w Window, e Event) } // never called re-entrantly
```

- **Events** (sealed set): `ConfigureEvent` (size and/or scale; implies a frame), `FrameEvent`, `CloseRequestedEvent`, `FocusEvent`, `WakeEvent`, `SettingsEvent`, `PointerEvent` (DOM-style `Action`: move, enter, leave, down, up, cancel), `ScrollEvent` (precise `Delta`, discrete `Steps`, gesture `Phase`; ADR-057), `KeyEvent` (ADR-050), `IMEEvent` and `IMESessionEvent` (ADR-068), `WindowStateEvent`, `DragEvent`, `DragDoneEvent` and `MenuEvent` (ADR-210), and the app-scoped `NotificationEvent` and `TrayEvent` (ADR-179), `ShortcutEvent`, `ShortcutStatusEvent` and `LaunchEvent` (ADR-210), and `QuitRequestedEvent` and `AppMenuEvent` (ADR-225), and `AccessibilityEvent` and `AccessActionEvent` (contract v5, ADR-246), and `CaptionClickEvent` (contract v7, ADR-252).
- **Sizing rule:** `PhysicalSize(logical, scale)` rounds logical × scale half away from zero (the `wp_fractional_scale_v1` rule). Every backend sizes framebuffers with it.
- `Run` does not return when the last window closes; quitting is app policy (`core`/`tela`).
- Backends share the OS-independent half of the loop (`internal/platform/internal/loop`: queue, wake/quit, frame pacing; ADR-050) and keep only their OS I/O.
- **Desktop (phase 12, ADR-178):** windows also take state (minimize, maximize, fullscreen, visibility, always-on-top, min/max size, position where the OS allows it), a parent and modality, hit regions for custom title bars, and on Windows 11 title bar colors and a system backdrop (Mica, Acrylic; ADR-187); backends expose OS services (open URI, file dialogs, message boxes, notifications, tray icons; phase 13 adds drag and drop, clipboard formats, native menus, global shortcuts, single instance, scheme and file-type registration and secrets, ADR-209; contract v3, ADR-210: registration lives in `internal/platform/assoc` and works without a running app, and secrets and registration block and are safe from any goroutine; `MoveToTrash` too, which never deletes, ADR-216; `Desktop.SetAppID` gives the services the app's ID, and `RegisterApp` writes the app's own desktop entry, which the Linux GlobalShortcuts portal needs, ADR-217). The Linux services are shared by Wayland and X11 over D-Bus. `Backend.Desktop()` returns them; window control methods are requests whose outcome arrives as `WindowStateEvent`/`ConfigureEvent` (ADR-179). The exact contract is in `doc.go`.
- **Later contracts** (the full list in `doc.go`): v6 transparent windows, input passing through pixels under alpha 64 (ADR-249); v7 caption clicks (ADR-252); v8 built-in strings in the app's language (ADR-251); v9 launch sources (ADR-253); v10 resize handles (ADR-257); v11 `LaunchEvent.AtStart`, menu access keys, roles (ADR-259); v12 resize floors and blur behind transparent windows (ADR-261); v13–v14 the GPU's `DmabufPresenter` and `Win32SurfacePresenter` (ADR-283, ADR-289); v15 `NotificationEvent.Earlier` (ADR-297); v16 start at login, tasks, recent documents (ADR-298); v17 `SystemSettings.LightMode` (ADR-304); v18 `FrameEvent.Refresh` (ADR-317); v19 `Desktop.Print` (ADR-327); v20 `Desktop.SetMediaSession` (ADR-340).
- The IME is driven by `Window.SetTextInput` (cursor area, purpose, surrounding text; nil = no text field) and `ResetTextInput` (ADR-068).

### Backends

| Backend | Transport | Notes |
|---|---|---|
| `wayland` (primary on Linux) | Protocol over `$XDG_RUNTIME_DIR/$WAYLAND_DISPLAY` | `xdg_shell`, `wl_shm` (memfd buffers), `wp_viewporter` + `wp_fractional_scale_v1`, `xdg-decoration` (if absent, the window reports `ClientSideDecorations` and core draws a fallback title bar unless the app has a `WindowDrag` area of its own, ADR-238), `wp_cursor_shape_v1`, `wl_data_device` (clipboard), `zwp_text_input_v3` (IME), `zwp_linux_dmabuf_v1` (GPU frames without a copy, ADR-283). **Protocol bindings are generated from the official XML** (a Go `wayland-scanner`, see `rajveermalviya/go-wayland`), so adding a protocol is trivial. The keyboard's XKB keymap is read by a **minimal pure-Go XKB subset** (`internal/platform/internal/xkb`, ADR-052; reference: `kbvm`, a pure-Rust XKB implementation) |
| `x11` (Linux fallback) | X11 protocol over socket, via a patched copy of `jezek/xgb` vendored under `internal/` (ADR-025) | `PutImage` (MIT-SHM later), DRI3 1.2 with Present for GPU frames without a copy (file descriptors passed by a patch to the vendored xgb; ADR-283), XInput2 for smooth scrolling, XKB or core keyboard mapping, `_NET_WM_*`, selections for clipboard, XIM for the IME (ADR-231) |
| `win32` | `x/sys/windows` + `syscall.NewCallback` | `CreateWindowExW`, `GetMessageW` loop, `SetDIBitsToDevice`/`StretchDIBits` (GPU frames through a Vulkan swapchain on the HWND, ADR-289), per-monitor DPI v2, IMM32, Win32 clipboard, `DwmFlush` for pacing. |
| `cocoa` | `purego` + ObjC runtime | `NSApplication`, `NSWindow`, layer-hosting `NSView`, present via `CALayer.contents` (an IOSurface swap chain written only where damaged, ADR-278; a `CGImage` as fallback), `NSTextInputClient` (IME), a display link (`NSView.displayLink`, `CVDisplayLink` on macOS 13). Main thread only. |
| `headless` | Memory | Tests, snapshots, CLI. Configurable size and scale, controllable clock |
| `remote` (dev loop only) | AF_UNIX socket to a host process; pixels in shared memory (memfd, named file mapping) | The child backend of `tela dev`: windows, events, clock, clipboard, IME and settings are forwarded to a `remote.Host` that owns the real windows on another backend and swaps children under them (ADR-111, ADR-112); later protocols add window control and keyed child windows (3–4, ADR-184, ADR-187), phase 13's services held by the host (5, ADR-214, ADR-216), the quit request and app menu bar (6, ADR-225), tray templates and title bar layout (7, ADR-237, ADR-238), desktop fonts (8, ADR-244), accessibility (9, ADR-246), contracts v6 to v17 (10–18), desktop services kept across reloads (19, ADR-310) and contracts v18–v20 (20–22) |

- **Linux backend selection:** `WAYLAND_DISPLAY` set → Wayland; else `DISPLAY` → X11. Override with `TELA_BACKEND=wayland|x11|headless`.
- **HiDPI:** everything works in logical pixels. The framebuffer is allocated in physical pixels (`PhysicalSize(logical, scale)`); fractional scales (Wayland `wp_fractional_scale_v1` + `wp_viewporter`, Windows per-monitor DPI) render on the device pixel grid like integer ones (ADR-075).
- **Platform quirks:** before implementing a backend feature (DPI, IME, keyboard, decorations), check how winit handles it; its code and issues document most OS quirks.

## 16. Semantics, accessibility and agents

- Any Box may contribute a semantics node. Primitives have implicit roles (`Button` → `button`, `Input` → `textbox`, `H1` → `heading` level 1), overridable with `Role(...)`, `AriaLabel(...)`, `AriaChecked(...)` and the other `Aria…` props of `h` (ADR-058).
- **A semantics node holds:** role, label, value, description; states (focused, disabled, checked, expanded, selected, invalid…; sort for headers); actions (click, focus, setValue, scroll); bounds in window coordinates.
- **Consumers:**
  1. **OS accessibility** (ADR-246): AT-SPI over D-Bus (Linux), UI Automation over COM (Windows), NSAccessibility (macOS). Each bridge holds its own copy of the tree and answers queries from it; while an AT is active core sends the changed nodes and live-region announcements after each commit, and the AT's actions return as events.
  2. **`telatest`:** queries like `ByRole("button", "Save")`, `ByText("Hello")`.
  3. **Agents:** a Playwright-style **aria snapshot**, a compact YAML LLMs already know (below), and an MCP server (§17).

```yaml
- heading "Settings" [level=1]
- textbox "Email": ana@example.com
- checkbox "Notifications" [checked]
- button "Save"
```

## 17. Tooling

### CLI `cmd/tela`

| Command | Does |
|---|---|
| `tela snapshot <pkg> [--size WxH] [--scale 2] [--dark] [--film SPAN [--click LOC]] [-o out.png \| --pdf out.pdf]` | Headless render to PNG, or pages as a PDF (ADR-328) |
| `tela inspect <pkg> [--aria\|--layout]` | Aria snapshot (YAML, default) or layout tree as JSON (geometry and computed style) |
| `tela lint [-json] [-tests] [packages]` | Static form of the dev-mode checks on constant strings: unknown classes (aliases and theme colors of the linted packages known), roles, aria tokens, duplicate or missing keys, hook misuse; `file:line:col: rule: message`, exit 1 on findings, `//tela:ignore rule` (ADR-173); `tela lsp` serves its checks, completion and hover to editors, keeping the module between lints (ADR-301) |
| `tela dev [pkg] [--size WxH] [--scale N] [--dark] [--preview NAME] [--no-state] [--debug] [-v]` | Watch, rebuild in the background, swap the app process under a window that never closes, keeping hook and engine state; errors as an overlay over the last good frame. Go can't swap code in a process, so the restart is made invisible (ADR-111); state outside the tree: `App.DevState` (ADR-114); `--debug` keeps DWARF for `dlv attach` (ADR-310) |
| `tela build [-o path] [-id ID] [-name NAME] [-version V] [-icon f] [-console] [go flags] [pkg]` | Build the program of a package main for the environment's `GOOS`/`GOARCH` (cross-compiles). For darwin it writes `<Name>.app` (`Info.plist` with the `AppID` read statically from the package's `tela.App` or `-id`, executable in `Contents/MacOS`), rewriting only what changed; for windows a GUI program with icon and version info; elsewhere the plain executable. Nothing is signed beyond the linker's ad-hoc signature (ADR-227, ADR-294) |
| `tela package [pkg]`, `tela update keygen\|sign\|manifest` | Packages for every target from one machine, metadata from `tela.App`; signed manifests for `update` (ADR-294 to ADR-296) |
| `tela run [flags] [pkg [args...]]` | Build and run it with the terminal attached and the exit status forwarded; on macOS as that bundle in `<user cache>/tela/run/<AppID>/<Name>.app`, executable run directly (ADR-227) |
| `tela new [-module path] [-template counter\|notes\|settings\|dashboard] [-skip-deps] <dir>` | Create an app: `go.mod` (tela at this binary's release version, or the latest), a counter in `main.go` with `var App` (or an example's template, ADR-298), a `telatest` test, README and `.gitignore`, from templates embedded in the binary; runs `go get` and `go mod tidy` (ADR-128) |
| `tela icons gen -pkg <name> [-o dir] <dir>` | Generate a Go file with one `tela.Icon` variable per SVG file: validated, minified, deterministic (ADR-102) |
| `tela devtools` | DevTools for `tela dev` sessions (ADR-299) |
| `tela check [pkg]`, `tela verify [pkg]` | Audit screens with `telatest`'s rules (contrast, cut-off or overlapping text, small targets, focus): `check` the default preview in light and dark, `verify` every preview at several widths, large text, RTL and another language; also `tela mcp` tools (ADR-312) |
| `tela add <component>...` | Deferred (ADR-129): copy `kit` component source into the user's project (shadcn model), rewriting the package name |
| `tela version` | Print the module version, VCS revision, Go version and platform of the binary |
| `tela mcp [pkg] [--size WxH] [--scale N] [--dark] [--preview NAME] [-v]` | MCP server over stdio driving a headless instance of the screen that stays up between calls: `snapshot` (aria YAML with `[ref=eN]`), `screenshot` (PNG), `click`, `hover`, `fill`, `press`, `scroll`, `drag`, `resize`, `open`, `wait`, `inspect`, `lint`, `state`, `logs`, `perf`, `prefer`, `film`, `test`; remounts on source changes (ADR-174, ADR-302, ADR-303) |

### Contract for `snapshot`, `inspect`, `mcp`

The package exposes `func Preview() tela.Node` (mounted as `tela.C(Preview)`, so it may use hooks and return a struct component: ADR-175, ADR-205), or a `tela.Previews` variable with several named screens (`tela.Preview{Root, Wrap, Theme, ColorScheme}`: ADR-092; a preview's theme and scheme win over the App's and `--dark`, ADR-250). A package-level `var App = tela.App{...}` gives the window of the render (size, root class, color scheme, theme, class aliases; ADR-092), and alone its `Root` (a `tela.Component`: `tela.C(Screen)` or a struct component, ADR-094) is the screen. The CLI adds generated code through a build overlay, so the directory is not touched: a test file that mounts it headlessly with `telatest` for `snapshot`, `inspect` and `mcp` (ADR-059), a `main` on the real backend for `dev`.

### `telatest`

```go
func TestCounter(t *testing.T) {
    app := telatest.Mount(t, tela.C(Counter), telatest.Size(400, 300))
    app.Click(telatest.ByRole("button", "Increment"))
    app.ExpectText("Count: 1")
    app.Golden("counter.png") // compare with testdata/counter.png within tolerance
}
```

- Regenerate goldens with `TELA_UPDATE=1 go test ./...` (ADR-022). On failure, `*_actual.png` and `*_diff.png` are written.
- Controllable clock (`app.Advance(300*time.Millisecond)`) for animations; `NoSettle()` captures their frames: with it, actions, screenshots and the queries (`AriaSnapshot`, `Count`, `Bounds`, `Stats`, `Cursor`) handle only the work due, and only the wait before an action settles fully (ADR-080, ADR-097).
- **Auto-wait (from Playwright):** actions and expectations wait for pending frames, running animations and `UseAsync` runs to settle (ADR-307) (with a timeout) before acting or asserting; under `NoSettle` an expectation's first try handles only the work due and the clock moves only between failed tries.
- `app.AriaSnapshot()` returns `tela inspect`'s YAML. `SubmitTexture`, `StepTexture` and `FakeTextureDevice` drive textures (ADR-318); `GoldenPages` and `AnswerPrintDialog` printing (ADR-328); `Audio` sound (ADR-339).
- State assertions without strings (ADR-086): `app.Expect(loc, telatest.Checked(true), telatest.Disabled(false))` (also `Pressed`, `Selected`, `Expanded`, `Focused`, `Invalid`, `Sort`, `Current`, `HasName`, `HasValue`, `HasRange`); `app.ExpectAccessible()` runs axe-like rules (ADR-306); `ByTestID` finds elements by `h.TestID`; `Bounds` returns a `tela.Rect`; `ClickAt`, `DragFromTo`, `PixelAt`, `Measure`, `GoldenScales` and `MountFunc` shorten the rest.
- `PlatformKeys(goos)` gives one app another platform's key conventions (text field bindings, `CmdOrCtrl`, what `ControlOrMeta` presses), so Mac behavior is tested on any OS (ADR-221).
- Several windows (ADR-183): `app.Windows()`, `app.Window(title)` and `app.WaitForWindow(f)` return an `*App` scoped to one window; `ExpectWindowState`, `RequestClose`, `HitRegions` and `ExpectQuit` cover window-level behavior through the headless window manager; `RequestQuit`, `SetTitleBarControls`, `AppMenuBar` and `ChooseAppMenuItem` the macOS integration, and `WithUnsupported` plays platforms without a service (ADR-226).
- Idle check (ADR-291): `app.ExpectIdle()` fails, naming what is pending (`app.Pending()`: a frame request, an animation, a sound, a `UseInterval` or `UseTimeout`, a caret blink, queued updates), unless the settled app would sleep; the clock does not move.

### Debug overlays (from Chrome DevTools / Flutter DevTools)

`TELA_DEBUG=layout,paint-flash,layers,fps,semantics`, drawn by Tela's own renderer:

| Flag | Shows |
|---|---|
| `layout` | Box model: margin, border and padding colored |
| `paint-flash` | Flashes repainted regions |
| `layers` | Layer borders |
| `fps` | Frame timing |
| `semantics` | Semantics bounds and labels |

### For agents (LLMs)

- `docs/llms.txt`: a short core with an index of recipes in `docs/llms/`, type-checked (ADR-313).
- `examples/`: full, beautiful screens to imitate.
- Errors with suggestions (§3).
- `kit` components as editable source (`tela add` is deferred, ADR-129).
- **Agent loop:** write UI → `tela snapshot` → look at the PNG → `tela inspect` if something is off → fix → `tela check`. Or drive the same loop interactively through `tela mcp`.

## 18. Quality and CI

- **Build matrix** with `CGO_ENABLED=0`: `linux/amd64`, `linux/arm64`, `windows/amd64`, `windows/arm64`, `darwin/amd64`, `darwin/arm64`.
- **Checks:** `go vet`, `staticcheck`, tests and goldens (headless, on Linux).
- **Gate** (ADR-290): `go run ./internal/gate` runs every check but the full suite (`go test -short` through the test cache) and reports every failure, known flakes, changed goldens and added apparatus; CI's lint job runs it. Budget: 200 s warm after an edit of `internal/core` on the owner's machine (ADR-314).
- **Windows:**
  - Locally: `GOOS=windows go test -exec wine ./...`, `wine` to run examples (CI runs the tests under Wine with a null graphics driver and no display, not `xvfb-run`).
  - Wine is not real Windows (DPI, DWM, IME and accessibility differ), so CI also runs the tests on `windows-latest` on every push and pull request, and weekly.
- **macOS:** with the macOS backend, `macos-latest` runners, with `cocoa` backend snapshots to validate presentation (today CI only cross-compiles for darwin).
- **Benchmarks:** typical-scene raster (dashboard, long scrolling list, heavy blur), 10k-node layout, paragraph shaping. Regressions are tracked.
- **Timed budgets** (ADR-290): medians of 2026-11-17 on the owner's i5-10400 (12 threads), RTX 3060 Ti, UHD 630, Hyprland 0.56.2. A regression is a roadmap task; a raise needs an ADR.

| Budget | Measured | Rerun |
|---|---|---|
| Release start to window shown: hello ≤ 40 ms, kit ≤ 55 | Wayland 35, 49; X11 32, 49 | `TELA_LIVE=1 go test -run TestLiveColdStart -v ./examples/hello` |
| `gpu.Open` ≤ 110 ms | RTX 95, UHD 76 | its `telagpu` rows minus `cpu` |
| `tela dev` swap ≤ 0.7 s | 0.65 s | `-run TestDevEndToEnd -v ./cmd/tela` |
| `VirtualList` 100k p95 ≤ 2.5 ms | 2.15 | `-bench 'ScrollP95Virtual100k$' -benchtime 1200x ./internal/core` |
| Dashboard 2880x1800 x2, frames > 16.7 ms of 704: CPU ≤ 110, RTX ≤ 4, UHD ≤ 32 | 104, 2, 27; p50/p95 4.4/26.4, 1.2/4.5, 5.1/15.7 ms | `TELA_PERF=1 go test -tags telagpu -run TestSessionPerfGPU -v ./examples/dashboard` |

## 19. Conventions

- **Language:** everything in English: code, identifiers, comments, commits and docs.
- **Public API:**
  - React/Tailwind names when an equivalent exists.
  - Functional options for configuration.
  - No `interface{}` in public API where a closed type works.
  - Children and props share the interface `tela.Child` (a `Build() tela.Node` method, implemented by the elements, `Prop` and every struct component; no longer sealed, ADR-088), so `Div("x")` is still a compile error. `tela.Node` is an interface with the same method set and `nil` is the hole (ADR-205).
- **Package `h`:** designed for dot-import (`. "github.com/kuronosu/tela/h"`). It holds only elements, props and helpers (`If`, `Map`, `Range`, `Fragment`, `VirtualList`) to minimize collisions. `If` and `IfElse` take and return a `tela.Child` (ADR-094), which a function returning a `tela.Node` may return (ADR-205).
 Every `On…` handler takes a `func()` or a `func` of its event, or the `tela.StopPropagation(f)` wrapper (ADR-097); `Class` takes several strings and a `tela.StyleProp` is a child (ADR-091).
- **Errors:** programmer errors detectable in dev mode panic with an actionable message; likely mistakes that work as written are dev warnings; platform/resource errors are returned as `error`. Dev mode is on unless the binary is a release build (ADR-085).
- **Tests:** each `internal/` package is tested without upper layers. Layout is checked against fixtures ported from Taffy.
- **Third-party code:** see §2 and §20.

## 20. References by layer

Implementation references, not dependencies.

| Layer | Reference | What to take |
|---|---|---|
| Architecture | **Flutter** | Three trees, constraints protocol, relayout/repaint boundaries, phase pipeline, gesture arena, semantics tree, goldens |
| Architecture | **Blitz** (Dioxus) | Near-identical stack (Taffy + Parley + Vello) mapping CSS to layout/render |
| State | **React** | Hooks, reconciliation with keys, context |
| State | **Jetpack Compose** | Skipping on equal props, phase-deferred state reads (§7) |
| Raster | **tiny-skia** (BSD) | CPU port of Skia: AA fill, gradients, blending, pipelines |
| Raster | **vello_cpu** (MIT/Apache) | Sparse-strip rasterization designed for parallelism |
| Geometry | **kurbo** (MIT/Apache) | Stroking (joins, caps, dashes), curve flattening, arc/ellipse math |
| SVG | **resvg / usvg** (MIT/Apache) | Normalization rules of static SVG (`internal/svg`, ADR-095): `use`/`symbol` instancing, gradient `href` chains and bad stops, units, invalid geometry and references |
| Shadows | **Evan Wallace, "Fast Rounded Rectangle Shadows"** (madebyevan.com) | Closed-form erf shadow for rounded rects (§13) |
| Rendering | **GPUI** (Zed) | Tailwind-like styling outside the web; quad primitive (bg + border + radius + shadow); text layout caching |
| Text | **Parley** (MIT/Apache) | Rich text layout, cursor, selection, hit-testing, navigation (§11) |
| Layout | **Taffy** (MIT) | Flex, grid and block algorithms + WPT-derived fixtures |
| Layout | **TanStack Virtual**, Flutter slivers | List virtualization with measured variable sizes (§9) |
| Platform | **winit** (Apache) | Keyboard event model, DPI/IME/decoration quirks per OS (§14, §15) |
| Platform | **Ebitengine** (Apache) | Working no-cgo Win32 (syscall) and Cocoa (purego) code |
| Platform | **go-wayland** (`rajveermalviya/go-wayland`, BSD) | Pure-Go Wayland client and XML code generator |
| Platform | **kbvm** | Pure (non-libxkbcommon) XKB keymap implementation |
| Platform | **Gio** (MIT/Unlicense) | Go Wayland/X11 handling, IME and text editor design |
| Components | **React Aria** (Apache) | Behavior hooks, press/hover/focus semantics, collections (§14) |
| Components | **Floating UI** (MIT) | Popover positioning middleware (§14) |
| Components | **shadcn/ui** | Components as copied source (`tela add`), semantic tokens, look |
| Animation | **Motion** (formerly framer-motion) | Layout animations (FLIP), `layoutId`, `AnimatePresence`, springs (§12) |
| Styling | **Tailwind CSS v4 source** | Theme and class vocabulary, generated into Go (§10) |
| Accessibility | **AccessKit** (MIT/Apache), W3C Core-AAM 1.2 and HTML-AAM, at-spi2-core's XML | Push-model tree and the AT-SPI, UIA and macOS adapters; role and state mappings (ADR-246) |
| Tooling | **Playwright** | Role locators, auto-wait, aria snapshot YAML, MCP agent loop (§16, §17) |
| Tooling | **Chrome / Flutter DevTools** | Debug overlays (§17) |

**Deliberately not used:** SwiftUI (its layout model is Flutter's, already covered), Qt/QML and WPF/XAML (heavy property/binding systems), Elm/Redux (app-level concern; `UseReducer` + context suffice), pure signals (Svelte/Solid; §7 deferred reads give the benefit without changing the model), Lottie/Rive (external format; separate package if ever).

## 21. Decision log (ADR)

The decisions live in [`docs/adr/`](adr/README.md), one file per ADR, with an index of one line each (ADR-165). They are append-only: a changed decision gets a new ADR ("Supersedes ADR-NNN" or "Amends ADR-NNN") and a minimal edit of the section above that it changes. Read the index, then only the ADRs a task touches.
