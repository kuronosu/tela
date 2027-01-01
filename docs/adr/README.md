# Architecture decision records

Decisions that shape Tela, one file per ADR (`NNN-title.md`). [`ARCHITECTURE.md`](../ARCHITECTURE.md) is the current design and cites ADRs by number: search this index for what your task touches and open only those.

**Adding one:** append `NNN-short-title.md` with the next number, and a row of one line below: what it decides, with the names one would search for. Keep the file short: the decision, why, and what it changes (about 1 KB; details belong in doc comments and tests). A changed decision gets a new ADR that says "Supersedes ADR-NNN" or "Amends ADR-NNN"; ADRs are never deleted, and a superseded one's status line says by which.

**Status:** empty means accepted. "amends 031" names the ADRs that this one changes, extends or completes, so searching for `031` finds everything that changed it. "proposed" waits for the owner's review. Numbers 083, 331, 361, 430, 431 and 436 were never used; 390 to 399 belong to the branches `experimental-mobile*`. The numbers are taken here: what a mobile branch repeats (its 420) gets another one when it is merged.

| ADR | Date | Decision | Status |
|---|---|---|---|
| [001](001-pure-go-cgo-enabled-0-no-webview-or-native-toolk.md) | 2026-10-11 | Pure Go, `CGO_ENABLED=0`, no webview or native toolkits |  |
| [002](002-cpu-rendering-as-initial-and-reference-backend.md) | 2026-10-11 | CPU rendering as initial and reference backend |  |
| [003](003-react-like-api.md) | 2026-10-11 | React-like API |  |
| [004](004-internally-three-trees.md) | 2026-10-11 | Internally three trees |  |
| [005](005-constraint-based-layout-protocol.md) | 2026-10-11 | Constraint-based layout protocol |  |
| [006](006-css-subset-of-10.md) | 2026-10-11 | CSS subset of §10 |  |
| [007](007-color-blending-in-srgb-like-browsers.md) | 2026-10-11 | Color blending in sRGB, like browsers |  |
| [008](008-embedded-fonts-for-tests-and-snapshots.md) | 2026-10-11 | Embedded fonts for tests and snapshots |  |
| [009](009-wayland-primary-and-x11-fallback-on-linux.md) | 2026-10-11 | Wayland primary and X11 fallback on Linux |  |
| [010](010-semantics-tree-from-the-start-exportable.md) | 2026-10-11 | Semantics tree from the start, exportable |  |
| [011](011-everything-in-internal-except-tela-h-kit-telates.md) | 2026-10-11 | Everything in `internal/` except the public packages |  |
| [012](012-all-project-docs-in-english.md) | 2026-10-11 | All project docs in English |  |
| [013](013-public-aria-package-of-unstyled-behavior-hooks-f.md) | 2026-10-11 | Public `aria` package of unstyled behavior hooks + floating positioning |  |
| [014](014-kit-components-distributed-as-source-via-tela-ad.md) | 2026-10-11 | `kit` components distributed as source via `tela add` (deferred by ADR-129) |  |
| [015](015-automatic-build-skipping-for-comparable-props-an.md) | 2026-10-11 | Automatic build skipping for comparable props, and phase-deferred reads via `UseValue` |  |
| [016](016-layout-animations.md) | 2026-10-11 | Layout animations |  |
| [017](017-analytic-erf-shadows-for-rounded-rects.md) | 2026-10-11 | Analytic erf shadows for rounded rects |  |
| [018](018-default-theme-and-class-vocabulary-generated-fro.md) | 2026-10-11 | Default theme and class vocabulary generated from Tailwind v4 source via `go generate` |  |
| [019](019-wayland-protocol-bindings-generated-from-officia.md) | 2026-10-11 | Wayland protocol bindings generated from official XML |  |
| [020](020-agent-interfaces.md) | 2026-10-11 | Agent interfaces |  |
| [021](021-keyboard-events-split-into-physical-key-logical.md) | 2026-10-11 | Keyboard events split into physical key, logical key and text |  |
| [022](022-goldens-are-regenerated-with-tela-update-1-go-te.md) | 2026-10-11 | Goldens are regenerated with `TELA_UPDATE=1 go test ./...`, not an `-update` flag |  |
| [023](023-each-gradient-carries-its-interpolation-color-sp.md) | 2026-10-11 | Each gradient carries its interpolation color space |  |
| [024](024-callback-driven-platform-loop.md) | 2026-10-11 | Callback-driven platform loop |  |
| [025](025-in-phase-4-vendor-a-patched-copy-of-jezek-xgb.md) | 2026-10-11 | Vendor a patched copy of `jezek/xgb` |  |
| [026](026-stroking-flattens-curves-and-offsets-the-polylin.md) | 2026-10-11 | Stroking flattens curves and offsets the polyline |  |
| [027](027-floating-point-code-in-gfx-and-raster-is-fusion.md) | 2026-10-11 | Floating-point code in `gfx` and `raster` is fusion-safe |  |
| [028](028-shadows-and-filters-follow-css.md) | 2026-10-11 | Shadows and filters follow CSS |  |
| [029](029-glyph-raster.md) | 2026-10-11 | Glyph raster |  |
| [030](030-internal-text-loads-truetype-outlines.md) | 2026-10-11 | `internal/text` loads TrueType outlines |  |
| [031](031-font-selection.md) | 2026-10-11 | Font selection |  |
| [032](032-colrv1-glyphs-are-converted-to-displaylists.md) | 2026-10-11 | COLRv1 glyphs are converted to DisplayLists |  |
| [033](033-pin-go-text-typesetting-to-commit-e49e2bd.md) | 2026-10-12 | Pin `go-text/typesetting` to a commit |  |
| [034](034-paragraph-layout-follows-parley.md) | 2026-10-12 | Paragraph layout follows Parley |  |
| [035](035-system-fonts-are-opt-in-per-collection.md) | 2026-10-12 | System fonts are opt-in per `Collection` | amends 031 |
| [036](036-text-editing-model.md) | 2026-10-12 | Cursors, selection and word movement on a laid-out paragraph |  |
| [037](037-tailwind-v4-3-3-theme-css-and-preflight-css-are.md) | 2026-10-12 | Tailwind v4.3.3 `theme.css` and `preflight.css` vendored in `internal/style/gen/tailwind` |  |
| [038](038-primitive-defaults-follow-tailwind-s-preflight.md) | 2026-10-12 | Primitive defaults follow Tailwind's Preflight |  |
| [039](039-internal-layout-defines-its-own-style.md) | 2026-10-12 | `internal/layout` defines its own `Style` |  |
| [040](040-a-minimal-usestate.md) | 2026-10-12 | A minimal `UseState` | superseded by [051](051-phase-4-hooks.md) |
| [041](041-fusion-safety.md) | 2026-10-12 | Fusion safety covers every layer whose results reach pixels; `internal/fmath` |  |
| [042](042-inherited-style-properties-follow-css-which-is-w.md) | 2026-10-12 | Inherited style properties follow CSS, which is wider than §10's list |  |
| [043](043-internal-layout-implements-9-s-protocol-with-taf.md) | 2026-10-12 | `internal/layout` implements §9's protocol with Taffy's request model |  |
| [044](044-internal-core-reconciliation-and-box-generation.md) | 2026-10-12 | `internal/core` reconciliation and box generation |  |
| [045](045-box-painting-follows-blink-where-css-leaves-room.md) | 2026-10-12 | Box painting follows Blink where CSS leaves room |  |
| [046](046-colors-are-extended-srgb.md) | 2026-10-12 | Colors are extended sRGB |  |
| [047](047-public-api-of-phase-3.md) | 2026-10-12 | Public API of phase 3 |  |
| [048](048-accepted-deviation-of-adr-034.md) | 2026-10-12 | Line boxes quantized in logical pixels at scale 2 | superseded by [159](159-line-boxes-in-device-pixels-and-an-input-s-inner.md) |
| [049](049-versioning.md) | 2026-10-12 | Versioning |  |
| [050](050-platform-loop-and-keyboard-events.md) | 2026-10-12 | Platform loop and keyboard events |  |
| [051](051-phase-4-hooks.md) | 2026-10-12 | Hooks: comparable `Setter`, `UseReducer`, effects and `UseMemo` with deps, `Post` | supersedes 040 |
| [052](052-linux-key-translation-is-a-pure-go-xkb-subset-in.md) | 2026-10-12 | Linux key translation is a pure-Go XKB subset in `internal/platform/internal/xkb` |  |
| [053](053-usevalue-t-returns-a-comparable-value-t.md) | 2026-10-12 | `UseValue[T]` returns a comparable `*Value[T]` |  |
| [054](054-x11-input.md) | 2026-10-12 | X11 input |  |
| [055](055-pointer-input-follows-the-dom-for-targets-and-pr.md) | 2026-10-12 | Pointer input follows the DOM for targets and propagation |  |
| [056](056-keyboard-dispatch-and-focus-follow-the-dom-and-h.md) | 2026-10-12 | Keyboard dispatch and focus follow the DOM and HTML |  |
| [057](057-scrolling.md) | 2026-10-12 | Scrolling | amends 043 |
| [058](058-semantics-tree-and-aria-snapshots.md) | 2026-10-12 | Semantics tree and aria snapshots | amends 047 |
| [059](059-telatest-and-a-public-headless-entry-point.md) | 2026-10-13 | `telatest` and a public headless entry point | amends 047 |
| [060](060-virtualization.md) | 2026-10-13 | Virtualization |  |
| [061](061-layers-and-damage.md) | 2026-10-13 | Layers and damage |  |
| [062](062-debug-overlays.md) | 2026-10-13 | Debug overlays |  |
| [063](063-win32-backend-base.md) | 2026-10-13 | Win32 backend base |  |
| [064](064-wayland-clipboard-over-wl-data-device.md) | 2026-10-13 | Wayland clipboard over `wl_data_device` |  |
| [065](065-text-editing-model.md) | 2026-10-13 | `internal/text/edit`: the editor of text fields, planned commands, undo, composition |  |
| [066](066-inline-layout.md) | 2026-10-13 | Inline layout |  |
| [067](067-win32-keyboard-clipboard-and-settings.md) | 2026-10-13 | Win32 keyboard, clipboard and settings | amends 050, 063 |
| [068](068-platform-text-input-and-ime.md) | 2026-10-13 | Platform text input and IME |  |
| [069](069-text-fields-and-forms.md) | 2026-10-13 | Text fields and forms |  |
| [070](070-phase-4-api-gaps.md) | 2026-10-13 | `ElementRef.Bounds`, `UseBounds`, `tela.Rect` and other API gaps |  |
| [071](071-win32-ime-through-imm32.md) | 2026-10-13 | Win32 IME through IMM32 | amends 068 |
| [072](072-phase-5-review-fixes.md) | 2026-10-13 | Review fixes: Alt chords and Windows Alt codes, IME deletions, the editor | amends 050, 067, 069 |
| [073](073-css-grid.md) | 2026-10-18 | CSS grid |  |
| [074](074-blend-modes-mask-layers-and-focal-gradients.md) | 2026-10-18 | Blend modes, mask layers and focal gradients | amends 032 |
| [075](075-fractional-scaling.md) | 2026-10-18 | Fractional scaling |  |
| [076](076-animation-layer-and-implicit-transitions.md) | 2026-10-18 | Animation layer and implicit transitions | amends 061 |
| [077](077-fixed-and-sticky-positioning-portals-and-the-col.md) | 2026-10-18 | Fixed and sticky positioning, portals and the color scheme | amends 043, 061 |
| [078](078-fast-large-blurs.md) | 2026-10-18 | Fast large blurs | amends 028, 045, 061 |
| [079](079-css-effects-in-core-painting.md) | 2026-10-18 | CSS effects in `core` painting |  |
| [080](080-explicit-animations-enter-and-exit.md) | 2026-10-18 | Explicit animations, enter and exit | amends 076 |
| [081](081-layout-animations.md) | 2026-10-18 | Layout animations | amends 070, 076 |
| [082](082-animation-completion-initial-velocity-and-deferr.md) | 2026-10-18 | Animation completion, initial velocity and deferred colors | amends 053, 080 |
| [084](084-a-box-s-opacity-fades-its-backdrop-filter.md) | 2026-10-19 | A box's opacity fades its backdrop filter | amends 045 |
| [085](085-safety-net.md) | 2026-10-20 | Safety net: dev-mode checks for hooks, keys and unknown classes | amends 051, 053, 059 |
| [086](086-telatest-ergonomics.md) | 2026-10-20 | `telatest` ergonomics | amends 059, 070 |
| [087](087-internationalization.md) | 2026-10-20 | Internationalization | amends 011 |
| [088](088-source-breaking-api-decisions.md) | 2026-10-21 | Source-breaking API decisions: struct components, `Child`, hook rules | amends 047, 051, 059, 080, 085 |
| [089](089-theme-tokens-scoped-color-schemes-and-class-alia.md) | 2026-10-21 | Theme tokens, scoped color schemes and class aliases | amends 042, 077 |
| [090](090-right-to-left-layout.md) | 2026-10-21 | Right-to-left layout |  |
| [091](091-ergonomics.md) | 2026-10-21 | Ergonomics: handler forms, `Class` lists, keys on `C` and `CP`, `Toggle`, style props | amends 051, 053, 060, 069, 076, 080, 088 |
| [092](092-previews-seeded-state-and-one-app.md) | 2026-10-21 | Previews, seeded state and one `App` | amends 047, 059, 085 |
| [093](093-phase-7-review-fixes.md) | 2026-10-21 | Phase-7 review fixes | amends 085, 087, 088, 090, 091, 092 |
| [094](094-app-root-is-a-component-and-h-if-h-ifelse-return.md) | 2026-10-21 | `App.Root` is a `Component` and `h.If`/`h.IfElse` return a `Child` | amends 070, 088, 092 |
| [095](095-svg-documents.md) | 2026-10-21 | SVG documents |  |
| [096](096-engine-hooks-for-package-aria.md) | 2026-10-21 | Engine hooks for package `aria` | amends 056, 058, 061, 070, 080 |
| [097](097-api-gaps-class-variants-and-the-phase-7-removals.md) | 2026-10-21 | Width and `aria-*` variants, `h.Range`, `tela.StopPropagation`, `NoSettle` queries, removals | amends 055, 058, 059, 080, 085, 088, 091 |
| [098](098-images-icons-and-masks.md) | 2026-10-21 | Images, icons and masks | amends 079, 089, 095 |
| [099](099-aria-usefloating.md) | 2026-10-21 | `aria.UseFloating` | amends 096 |
| [100](100-behavior-hooks-of-package-aria.md) | 2026-10-21 | Behavior hooks of package `aria` | amends 055, 056, 096, 097 |
| [101](101-overlay-hooks-of-package-aria-and-the-follow-ups.md) | 2026-10-21 | Overlay hooks of package `aria`, and the follow-ups to ADR-100 | amends 069, 096, 100 |
| [102](102-icon-generator-and-the-lucide-module.md) | 2026-10-21 | Icon generator and the Lucide module | amends 098 |
| [103](103-gradient-mask-classes-follow-the-class-order.md) | 2026-10-21 | Gradient-mask classes follow the class order | amends 098 |
| [104](104-collection-hooks-of-package-aria.md) | 2026-10-21 | Collection hooks of package `aria` | amends 100, 101 |
| [105](105-aria-useselect-and-aria-usecombobox.md) | 2026-10-21 | `aria.UseSelect` and `aria.UseCombobox` | amends 096, 101, 104 |
| [106](106-examples-aria-and-its-follow-ups.md) | 2026-10-21 | `examples/aria` and its follow-ups | amends 100, 101, 105 |
| [107](107-phase-8-review-fixes-core-and-two-owner-approved.md) | 2026-10-21 | Review fixes in core: implicit submission, touch pan, nested flushes, float limits | amends 069, 086, 096, 098, 100, 101, 106 |
| [108](108-phase-8-review-fixes-in-aria.md) | 2026-10-21 | Review fixes in `aria`: collections, tooltips | amends 101, 104, 105 |
| [109](109-second-phase-8-review-core.md) | 2026-10-21 | Second review in core: float retry frames, the asset cache's lock, touch pan | amends 096, 098, 107 |
| [110](110-second-phase-8-review-in-aria.md) | 2026-10-21 | Second review in `aria`: tabs have no typeahead | amends 104, 108 |
| [111](111-dev-loop-tela-dev.md) | 2026-10-22 | Dev loop, `tela dev` |  |
| [112](112-remote-backend-internal-platform-remote.md) | 2026-10-22 | Remote backend, `internal/platform/remote` | amends 111 |
| [113](113-dev-loop-state.md) | 2026-10-22 | Dev-loop state | amends 111 |
| [114](114-the-tela-dev-child-runtime-and-app-devstate.md) | 2026-10-22 | The `tela dev` child runtime and `App.DevState` | amends 111, 112, 113 |
| [115](115-the-tela-dev-supervisor.md) | 2026-10-22 | The `tela dev` supervisor | amends 111, 112 |
| [116](116-fast-tela-dev-reloads.md) | 2026-10-22 | Fast `tela dev` reloads | amends 111, 115 |
| [117](117-the-error-overlay-of-tela-dev.md) | 2026-10-22 | The error overlay of `tela dev` | amends 111, 112, 115 |
| [118](118-a-text-field-reveals-its-caret-after-layout.md) | 2026-10-22 | A text field reveals its caret after layout | amends 069 |
| [119](119-tela-dev-children-s-output-and-build-tags.md) | 2026-10-22 | `tela dev` children's output and build tags | amends 115, 116 |
| [120](120-phase-9-review-fixes-in-internal-core-and-intern.md) | 2026-10-22 | Phase-9 review fixes in `internal/core` and `internal/text/edit` | amends 113, 114, 118 |
| [121](121-second-phase-9-review-of-tela-dev.md) | 2026-10-22 | Second phase-9 review of `tela dev` | amends 115, 116, 119 |
| [122](122-caret-reveals-held-by-passive-effects-run-when-t.md) | 2026-10-22 | Caret reveals held by passive effects run when the effects end | amends 118, 120 |
| [123](123-third-phase-9-review-of-tela-dev.md) | 2026-10-22 | Third phase-9 review of `tela dev` | amends 121 |
| [124](124-caret-reveals-outside-a-frame-wait-for-queued-up.md) | 2026-10-22 | Caret reveals outside a frame wait for queued updates | amends 118, 122 |
| [125](125-windows-fixes-of-tela-dev.md) | 2026-10-22 | Windows fixes of `tela dev` | amends 112, 115 |
| [126](126-review-of-the-v0-9-1-windows-fixes.md) | 2026-10-22 | Review of the v0.9.1 Windows fixes | amends 125 |
| [127](127-windows-console-window.md) | 2026-10-22 | Windows console window |  |
| [128](128-tela-new-dir-creates-an-app.md) | 2026-10-25 | `tela new <dir>` creates an app |  |
| [129](129-kit-design.md) | 2026-10-25 | `kit` design |  |
| [130](130-kit-foundation-and-the-simple-components.md) | 2026-10-25 | `kit` foundation and the simple components |  |
| [131](131-engine-additions-for-kit.md) | 2026-10-25 | Engine additions for `kit` | amends 058, 087, 097 |
| [132](132-radio-toggle-group-slider-progress-and-meter-hoo.md) | 2026-10-25 | Radio, toggle group, slider, progress and meter hooks of package `aria` | amends 100, 101, 104 |
| [133](133-menu-bar-and-context-menu-hooks-of-package-aria.md) | 2026-10-25 | Menu bar and context menu hooks of package `aria` | amends 101, 104 |
| [134](134-calendar-hooks-of-package-aria-and-formatter-mon.md) | 2026-10-25 | Calendar hooks of package `aria` and `Formatter.MonthYear` | amends 087, 101, 131 |
| [135](135-color-hooks-of-package-aria.md) | 2026-10-25 | Color hooks of package `aria` | amends 101, 132 |
| [136](136-kit-choice-controls.md) | 2026-10-25 | `kit` choice controls |  |
| [137](137-kit-overlays.md) | 2026-10-25 | `kit` overlays |  |
| [138](138-kit-select-tabs-and-toaster.md) | 2026-10-25 | `kit` Select, Tabs and Toaster |  |
| [139](139-kit-table-t.md) | 2026-10-25 | `kit.Table[T]` | amends 129 |
| [140](140-kit-class-order-follows-tailwind-s-stylesheet.md) | 2026-10-25 | Kit class order follows Tailwind's stylesheet | amends 130 |
| [141](141-kit-menus.md) | 2026-10-25 | `kit` menus |  |
| [142](142-kit-calendar-rangecalendar-datepicker-and-datera.md) | 2026-10-25 | `kit` Calendar, RangeCalendar, DatePicker and DateRangePicker |  |
| [143](143-kit-color-picker.md) | 2026-10-25 | `kit` color picker |  |
| [144](144-examples-dashboard-rebuilt-on-kit-with-a-glass-s.md) | 2026-10-25 | `examples/dashboard` rebuilt on `kit` with a glass style |  |
| [145](145-examples-settings-and-pricing-on-kit.md) | 2026-10-25 | Examples `settings` and `pricing` on `kit` | amends 129 |
| [146](146-examples-signup-and-player-on-kit.md) | 2026-10-25 | Examples `signup` and `player` on `kit` | amends 129 |
| [147](147-example-board-on-kit.md) | 2026-10-25 | Example `board` on `kit` | amends 129, 141, 145 |
| [148](148-example-i18n-on-kit.md) | 2026-10-25 | Example `i18n` on `kit` | amends 129 |
| [149](149-example-native-rebuilt-on-kit-one-recipe-per-loo.md) | 2026-10-25 | Example `native` rebuilt on `kit`, one recipe per look |  |
| [150](150-the-examples-kit-gallery-and-the-kit-documentati.md) | 2026-10-25 | The `examples/kit` gallery and the kit documentation | amends 129 |
| [151](151-right-to-left-sweep-of-kit.md) | 2026-10-25 | Right-to-left sweep of `kit` | superseded by [155](155-tela-usedirection.md); amends 090, 148 |
| [152](152-phase-10-review-fixes.md) | 2026-10-25 | Phase-10 review fixes |  |
| [153](153-tela-devmode.md) | 2026-10-25 | `tela.DevMode()` | amends 152 |
| [154](154-the-owner-s-api-review-before-v0-10-0.md) | 2026-10-25 | The owner's API review before `v0.10.0` | amends 151 |
| [155](155-tela-usedirection.md) | 2026-10-25 | `tela.UseDirection()` | supersedes 151; amends 090, 154 |
| [156](156-the-owner-s-api-review-applied.md) | 2026-10-25 | The owner's API review applied |  |
| [157](157-three-flex-fixes-for-v0-10-1-engine-only-no-publ.md) | 2026-10-25 | Three flex fixes: zero percentages, items with an aspect ratio, keyword cross sizes | amends 039, 043, 142 |
| [158](158-gradient-color-space-of-arbitrary-gradients.md) | 2026-10-25 | Gradient color space of arbitrary gradients | amends 023, 098 |
| [159](159-line-boxes-in-device-pixels-and-an-input-s-inner.md) | 2026-10-25 | Line boxes in device pixels, and an Input's inner-editor line height | supersedes 048; amends 034, 069 |
| [160](160-focus-containment-beyond-tab.md) | 2026-10-25 | Focus containment beyond Tab | amends 056, 096, 101, 137 |
| [161](161-fast-calendars.md) | 2026-10-25 | Fast calendars: skipped day cells, recolored text, damage of scrolls | amends 061, 134, 142 |
| [162](162-the-code-on-a-colorinput-s-button-and-the-picker.md) | 2026-10-25 | The code on a `ColorInput`'s button and the picker's hex field follow a drag | amends 143 |
| [163](163-a-menu-scrolls-only-when-the-window-has-no-room.md) | 2026-10-25 | A menu scrolls only when the window has no room for it | amends 099, 101, 133, 141 |
| [164](164-what-a-floating-element-s-place-publishes-is-rea.md) | 2026-10-25 | What a floating element's place publishes is read in the same frame | amends 096, 099, 133, 141 |
| [165](165-adrs-in-their-own-files-a-short-roadmap.md) | 2026-10-25 | ADRs in their own files, a short roadmap, reading on demand |  |
| [166](166-text-wrap-balance-and-pretty-follow-blink.md) | 2026-10-25 | `text-wrap: balance` and `pretty` follow Blink |  |
| [167](167-any-mouse-button-dismisses-an-overlay.md) | 2026-10-25 | Any mouse button dismisses an overlay; a context menu's long press is touch and pen only | amends 096, 101 |
| [168](168-focus-after-the-focused-element-of-a-containing-scope-unmounts.md) | 2026-10-25 | Focus after the focused element of a containing scope unmounts | amends 056, 160 |
| [169](169-invalid-skips-fields-barred-from-constraint-validation.md) | 2026-10-25 | `invalid:` skips fields barred from constraint validation | amends 069, 131 |
| [170](170-telatest-right-click-tap-and-long-press.md) | 2026-10-26 | `telatest` right click, tap and long press | amends 086 |
| [171](171-tela-usetimeout-and-h-ariacurrent.md) | 2026-10-26 | `tela.UseTimeout` and `h.AriaCurrent` | amends 085, 131 |
| [172](172-kit-field-control-after-and-fieldset.md) | 2026-10-26 | `kit.Field` ControlAfter and `kit.FieldSet` | amends 130, 145 |
| [173](173-tela-lint.md) | 2026-10-26 | `tela lint` |  |
| [174](174-tela-mcp.md) | 2026-10-26 | `tela mcp` |  |
| [175](175-a-func-preview-is-a-component.md) | 2026-10-26 | A `func() tela.Node` Preview is a component | amends 092 |
| [176](176-layout-effect-scrolls-and-absolute-inline-boxes.md) | 2026-10-26 | Layout-effect scrolls and absolute inline boxes | amends 066 |
| [177](177-llms-txt.md) | 2026-10-26 | `docs/llms.txt` and how it is kept true |  |
| [178](178-desktop-essentials-design.md) | 2026-10-27 | Desktop essentials design: declarative windows, package `desktop`, D-Bus through godbus |  |
| [179](179-platform-contract-v2.md) | 2026-10-27 | Platform contract v2: window control, hit regions, restore tokens, desktop services |  |
| [180](180-multi-window-core-and-api.md) | 2026-10-27 | Multiple windows: a Tree per window, one element tree; `tela.Window`, `UseWindow`, `Quit`, `OpenURL` | amends 178, 179 |
| [181](181-package-desktop.md) | 2026-10-27 | Package `desktop`: dialogs, message box, notifications, `Tray`, app folders, settings store, saved window placement |  |
| [182](182-kit-titlebar-and-windowcontrols.md) | 2026-10-27 | `kit.TitleBar` and `kit.WindowControls` in Windows, GNOME and macOS looks | amends 129 |
| [183](183-telatest-for-several-windows.md) | 2026-10-27 | `telatest` for several windows: an `*App` per window | amends 059, 086, 174, 180 |
| [184](184-tela-dev-windows-and-services.md) | 2026-10-27 | `tela dev` with several windows, the tray and notifications across reloads | amends 112, 115 |
| [185](185-windows-without-frames-commit.md) | 2026-10-27 | Hidden and minimized windows still build and run their effects | amends 180, 183 |
| [186](186-wayland-hide-destroys-the-role.md) | 2026-10-27 | Wayland hides a window by destroying its `xdg_toplevel` | amends 179 |
| [187](187-windows-11-title-bar-and-backdrop.md) | 2026-10-27 | Windows 11 title bar colors (`TitleBar`) and system backdrop (`Backdrop`: Mica, Acrylic) | amends 179 |
| [188](188-a-textarea-that-does-not-wrap-scrolls-horizontally.md) | 2026-10-28 | A Textarea that does not wrap scrolls horizontally | amends 069, 118 |
| [189](189-leaf-packages-below-every-layer.md) | 2026-10-28 | Leaf packages under `internal/` may be imported by every layer |  |
| [190](190-event-forwarders-in-the-switch.md) | 2026-10-29 | `UseCallback` event forwarders are cases of core's type switch; no registry | amends 051 |
| [191](191-the-plain-outside-press-listener-is-removed.md) | 2026-10-29 | The plain outside-press listener (`core.InteractOutside`) is removed | amends 096 |
| [192](192-one-double-click-rule.md) | 2026-10-29 | One double-click rule for mice, pens and drawn title bars | amends 055 |
| [193](193-one-css-color-function-grammar.md) | 2026-10-29 | One CSS color function grammar (`gfx.ParseRGBFunc` and siblings) for `svg` and `style` |  |
| [194](194-layoutjsonof-the-layout-subtree-of-one-element.md) | 2026-10-29 | `telatest.App.LayoutJSONOf`: the layout subtree of one element | amends 174 |
| [195](195-nine-examples.md) | 2026-10-30 | `examples/` keeps nine screens; feature demos become tests and godoc examples |  |
| [196](196-tela-snapshot-drops-the-scene-contract.md) | 2026-10-30 | `tela snapshot` drops the `Scene` contract |  |
| [197](197-looks-nested-module.md) | 2026-10-30 | Platform looks for kit in the nested module `looks/`; `detect.Look()` |  |
| [198](198-combobox-escape-propagates-and-autofocusfirst.md) | 2026-10-30 | `UseCombobox`: when Escape propagates, and `AutoFocusFirst` | amends 105 |
| [199](199-virtual-kit-table-rowheight.md) | 2026-10-30 | Virtual `kit.Table` (`RowHeight`); `h.AriaRowCount`, `h.AriaRowIndex` |  |
| [200](200-cached-backdrop-filters.md) | 2026-10-30 | Backdrop filters cached between frames (`raster.BackdropCache`) | amends 028, 078 |
| [201](201-kit-plain-titlebar.md) | 2026-10-30 | `kit.Plain` variant of `TitleBar` and `WindowControls` | amends 182 |
| [202](202-theme-variables-in-arbitrary-values.md) | 2026-10-30 | The theme's own CSS variables inside arbitrary values |  |
| [203](203-divide-utilities.md) | 2026-10-30 | `divide-*` utilities |  |
| [204](204-partial-recording-of-layers.md) | 2026-10-30 | A paint records again only the layers whose lists read a box that changed; `TELA_CHECK_LAYERS` | amends 061, 161 |
| [205](205-node-is-the-one-interface.md) | 2026-10-30 | `tela.Node` is the interface `Build() Node`; struct components are Nodes, `nil` is the hole | amends 047, 088 |
| [206](206-project-website.md) | 2026-10-31 | The website lives in `site/` (Astro and Starlight), built from `docs/wiki` |  |
| [207](207-landing-page-and-logo.md) | 2026-10-31 | The landing page and the logo |  |
| [208](208-releases-follow-breaking-changes.md) | 2026-10-31 | While v0, a breaking release raises the minor version, any other the patch | amends 049 |
| [209](209-desktop-integration-design.md) | 2026-11-01 | Desktop integration design: drag and drop, native menus, shortcuts, single instance, associations, secrets, text scale |  |
| [210](210-platform-contract-v3.md) | 2026-11-01 | Platform contract v3: `Data`, drag and drop, native menus, shortcuts, secrets, single instance, `assoc` |  |
| [211](211-drag-and-drop-and-settings-v2-in-core.md) | 2026-11-01 | Drag and drop in core (`DataTransfer`, `h.Draggable`, `OnDrop`); `contrast-more:`, `UseTextScale`, `UseAccentColor` | amends 209, 210 |
| [212](212-freedesktop-helper-programs.md) | 2026-11-01 | Linux helper programs Tela may run: `xdg-open`, `update-mime-database` |  |
| [213](213-package-desktop-phase-13.md) | 2026-11-01 | Package `desktop`: clipboard data, `GlobalShortcut`, `SingleInstance`, `UseLaunch`, registration, secrets, `PopupMenu`, `MenuBar` | amends 181 |
| [214](214-remote-protocol-5.md) | 2026-11-01 | `tela dev` with drags, menus, shortcuts and single instance (remote protocol 5) | amends 184, 210 |
| [215](215-kit-native-menus.md) | 2026-11-01 | Native menus in kit: `App.NativeMenus`, `kit.NativeMode` | amends 209, 213 |
| [216](216-move-to-trash.md) | 2026-11-01 | `desktop.MoveToTrash` never deletes | amends 210, 213, 214 |
| [217](217-app-id-and-register-app.md) | 2026-11-01 | `SetAppID` and `RegisterApp`: the app's ID and its own desktop entry on Linux | amends 210, 213, 214 |
| [218](218-unnumbered-phases-and-live-checks.md) | 2026-11-01 | Future phases have no number; checks that need missing hardware are non-blocking live checks | amends 165 |
| [219](219-agents-read-architecture-by-section.md) | 2026-11-01 | Subagents read ARCHITECTURE §1–§5, §19 and the sections their brief names | amends 165 |
| [220](220-pushing-to-a-work-branch.md) | 2026-11-02 | The main session may push a work branch for CI when the owner allows it | amends 208 |
| [221](221-platform-flavor.md) | 2026-11-02 | `platform.Flavor` and `CmdOrCtrl()`: key conventions of Mac or not; `telatest.PlatformKeys` | amends 065, 069, 086, 104 |
| [222](222-cocoa-backend-base.md) | 2026-11-02 | Cocoa backend base: purego in `internal/darwin`, macOS 13 minimum, display link, layer-hosting view |  |
| [223](223-looks-aqua.md) | 2026-11-02 | `looks/aqua` in two designs, Tahoe and Sequoia | amends 197 |
| [224](224-macos-desktop-integration-design.md) | 2026-11-02 | macOS desktop integration design: development `.app`, `TitleBarOverlay`, app menu bar, `OnQuit` | amends 178, 209, 213 |
| [225](225-platform-contract-v4.md) | 2026-11-02 | Platform contract v4: `QuitRequestedEvent`, `SetAppMenu`, menu roles, `TitleBarOverlay` | amends 210, 214 |
| [226](226-app-menu-bar-and-roles.md) | 2026-11-02 | `desktop.AppMenuBar`, `desktop.Role`, `kit.Menubar.AppMenu` | amends 182, 213, 215 |
| [227](227-tela-build-and-run.md) | 2026-11-02 | `tela build` and `tela run`; the macOS bundle and its `Info.plist` | amends 224 |
| [228](228-registration-on-macos.md) | 2026-11-02 | Scheme and file-type registration on macOS | amends 209, 224 |
| [229](229-site-deploys-from-tags.md) | 2026-11-02 | Only tags deploy telaui.dev (`v*`, `site-YYYY-MM-DD`) | amends 206, 208 |
| [230](230-platform-parity-design.md) | 2026-11-07 | Platform parity design: `combase.dll` for toasts, an automatic fallback title bar |  |
| [231](231-x11-ime-through-xim.md) | 2026-11-07 | X11 IME through a pure-Go XIM client | amends 068 |
| [232](232-x11-fling-and-drag-image.md) | 2026-11-07 | X11 touchpad fling, drag image and `XdndActionAsk` | amends 054, 057 |
| [233](233-wayland-portal-parents-tokens-and-suspended.md) | 2026-11-07 | Wayland portal parents, activation tokens and the suspended state | amends 179, 185 |
| [234](234-win32-menu-bar-keyboard-drop-timeout.md) | 2026-11-07 | Win32 menu bar by keyboard and in dark mode, drop timeout, icons redrawn on DPI changes | amends 179, 210, 213 |
| [235](235-windows-toast-notifications.md) | 2026-11-07 | Windows notifications are WinRT toasts, balloons as the fallback | amends 179, 217 |
| [236](236-title-bar-overlay-on-windows.md) | 2026-11-07 | `TitleBarOverlay` on Windows 11 keeps DWM's caption buttons | amends 225 |
| [237](237-macos-parity-drags-trays-boxes-hot-keys.md) | 2026-11-07 | macOS drags and file promises, template tray icons, message boxes, hot keys on layout changes | amends 210, 213, 214, 224 |
| [238](238-fallback-title-bar.md) | 2026-11-07 | The fallback title bar of windows without server-side decorations | amends 230 |
| [239](239-uxtheme-for-dark-menus.md) | 2026-11-07 | `uxtheme.dll` allowed for dark popup menus | amends 234 |
| [240](240-memory-measurement.md) | 2026-11-07 | Memory measurement: `internal/testutil/memreport`, `TELA_MEM` |  |
| [241](241-raster-memory.md) | 2026-11-07 | The rasterizer's scratch memory follows recent frames and is released at rest | amends 078, 200 |
| [242](242-core-memory.md) | 2026-11-07 | Decoded images released when nothing shows them; framebuffers trimmed | amends 079, 098 |
| [243](243-font-loading-memory.md) | 2026-11-07 | Font outlines loaded on demand from the file bytes | amends 030 |
| [244](244-font-system.md) | 2026-11-08 | System fonts by default; opt-in `App.Fonts` and the `fonts/…` packages | amends 008, 031, 035 |
| [245](245-system-font-memory.md) | 2026-11-08 | System font files mapped read-only; bitmap strikes read lazily | amends 243, 244 |
| [246](246-accessibility-design.md) | 2026-11-08 | Accessibility design: AccessKit's push model, contract v5, bridges for AT-SPI, UI Automation and NSAccessibility | amends 058 |
| [247](247-submenus-and-trigger-gaps.md) | 2026-11-08 | Submenus in `aria` and `kit`, triggers, keyboard context menus | amends 101, 104, 133, 141, 215, 221 |
| [248](248-kit-pieces-and-field-table-gaps.md) | 2026-11-08 | `kit.Alert`, tones, `Button.Loading`, `Input.Icon`, `AvatarGroup`; `aria-[sort=…]:`, animation delay | amends 076, 129, 131 |
| [249](249-transparent-windows.md) | 2026-11-08 | Transparent windows: `Transparent`, clicks through pixels under alpha 64 (contract v6) | amends 179, 187, 246 |
| [250](250-deferred-gradient-progress-toggle-group-preview-theme.md) | 2026-11-08 | `BackgroundGradientFn`, `AriaValueNowFn`, `Progress.ValueFn`; `Preview.Theme` and `ColorScheme` | amends 082, 092, 136, 246 |
| [251](251-built-in-strings-and-native-digits.md) | 2026-11-08 | Tela's own texts are labels (`tela.Label`, `SetLabelSource`); native digits (contract v8) | amends 087, 148, 178, 181, 225, 226, 238 |
| [252](252-title-bar-direction-outside-press-and-caption-glyphs.md) | 2026-11-08 | Title bar direction, a caption click is an outside press (`CaptionClickEvent`, contract v7), access keys | amends 234, 236, 238 |
| [253](253-app-and-desktop-gaps.md) | 2026-11-08 | `UseCloseRequest`, `UseQuitRequest`, saved positions on present monitors, stores watch files, `Launch.Source` (contract v9) | amends 181, 209, 210, 211, 213, 225, 226, 228 |
| [254](254-toggle-icon-variants-and-aqua-fidelity.md) | 2026-11-08 | `ToggleStyle.IconVariants`, `Regions.SearchField`, Aqua's fidelity | amends 129, 197, 223 |
| [255](255-menu-and-trigger-follow-ups.md) | 2026-11-08 | Menu and trigger follow-ups: `FocusedBefore`, `ActivationKeys`, `kit.LoadingTrigger`, `telatest.App.MoveWindow` | amends 133, 141, 183, 247, 251 |
| [256](256-kit-and-deferred-follow-ups.md) | 2026-11-08 | `Input.EndContent`, `Alert.Action`, `Field.ErrorContent`, animation longhand classes | amends 136, 248, 250 |
| [257](257-window-resize-regions-and-transparent-follow-ups.md) | 2026-11-08 | `h.WindowResize`: resize handles of frameless and transparent windows (contract v10) | amends 179, 187, 249, 252 |
| [258](258-i18n-gallery-and-aqua-follow-ups.md) | 2026-11-08 | `ar` digits, `i18n.Replace` and `Unload`, `SelectStyle.DefaultIcon`, Aqua's contrast | amends 087, 148, 251, 254 |
| [259](259-app-and-desktop-follow-ups.md) | 2026-11-08 | `MenuItem.AccessKey`, draggable field selections, stores merge, `WindowHandle.Destroy`, `Launch.AtStart` (contract v11) | amends 087, 209, 210, 234, 251, 252, 253 |
| [260](260-drawn-menu-keys-and-placement.md) | 2026-11-09 | Drawn menus: lone Alt, access keys, typeahead, placement | amends 133, 247, 255, 259 |
| [261](261-resize-handle-input-floors-and-linux-backdrops.md) | 2026-11-09 | Resize handles take input over transparent pixels, size floors, blur behind on Linux (contract v12) | amends 187, 249, 257 |
| [262](262-stores-watcher-and-platform-gaps.md) | 2026-11-09 | Stores replace files by an atomic exchange; kqueue limits; X11 frame extents | amends 253, 259 |
| [263](263-kit-animation-and-telatest-follow-ups.md) | 2026-11-09 | `Input` padding from `EndContent`, `animation-play-state`, what `App.Root` and `telatest.Click` check | amends 136, 248, 250, 256 |
| [264](264-gallery-login-and-aqua-follow-ups.md) | 2026-11-09 | The gallery's demo window, `examples/login`, Aqua's accent contrast | amends 197, 255, 257, 258 |
| [265](265-text-drags-and-fallback-baselines.md) | 2026-11-09 | Text drags autoscroll fields; baselines of fallback fonts in an `Input` | amends 069, 159, 259 |
| [266](266-number-formats.md) | 2026-11-09 | Number formats in Intl.NumberFormat's style from CLDR 48; ICU skeletons | amends 087, 251, 259 |
| [267](267-known-limitations-list.md) | 2026-11-09 | Small limitations go to a list, not to a new phase; only the owner opens a phase | amends 218 |
| [268](268-layout-fidelity-ratios-grid-areas.md) | 2026-11-11 | Layout fidelity: ratios, grid percentages, static positions on a line, `[grid-template-areas:…]`, `[grid-area:…]` | amends 073, 157, 176 |
| [269](269-content-language-and-synthetic-faces.md) | 2026-11-11 | `h.Lang`, CJK fallback by region, synthetic bold and oblique | amends 031, 087, 244 |
| [270](270-hyphenation.md) | 2026-11-11 | Hyphenation: `hyphens-*`, opt-in dictionaries `hyphen/en`, `es`, `fr` | amends 166, 244 |
| [271](271-static-text-selection.md) | 2026-11-11 | Static text is selectable by default | amends 042, 069, 260, 265 |
| [272](272-layout-effect-reads-entrances-and-drag-autoscroll.md) | 2026-11-11 | Scroll reads in layout effects, entrances of flipped popovers, drag autoscroll of containers | amends 081, 164, 176, 265 |
| [273](273-device-pixel-borders-baselines-skip-ink.md) | 2026-11-11 | Borders and baselines snapped to device pixels as Blink does; underlines skip ink | amends 029, 045, 066, 159 |
| [274](274-recording-groups.md) | 2026-11-11 | Recording groups: a small change records a small display list | amends 081, 082, 204, 250 |
| [275](275-damage-from-bases-and-revived-backdrops.md) | 2026-11-11 | Damage rendered from a list position over a base or snapshot; revived backdrops | amends 061, 200, 241 |
| [276](276-theme-change-without-transitions.md) | 2026-11-11 | A theme or color scheme change starts no transitions (`App.ThemeTransitions`) | amends 076 |
| [277](277-incremental-semantics.md) | 2026-11-11 | Incremental semantics tree; `TELA_CHECK_SEMANTICS` | amends 058, 246 |
| [278](278-cocoa-iosurface-present.md) | 2026-11-11 | macOS presents through a swap chain of IOSurfaces | amends 222 |
| [279](279-go-text-outline-stubs.md) | 2026-11-11 | go-text gets stubs of the outline tables (memory and parse time) | amends 243 |
| [280](280-incremental-layout-and-place.md) | 2026-11-11 | Incremental layout and place; `TELA_CHECK_LAYOUT` | amends 043, 061, 204 |
| [281](281-gpu-presentation-and-linking.md) | 2026-11-15 | The GPU backend is opt-in (`telagpu`), over Vulkan loaded at run time; how it presents; `TELA_RENDERER` |  |
| [282](282-gpu-renderer.md) | 2026-11-15 | GPU renderer: encoder and device, fixed shaders, coverage atlas, tolerance against the CPU |  |
| [283](283-dmabuf-presenter.md) | 2026-11-15 | `DmabufPresenter`: Wayland and X11 windows take dmabufs (contract v13) | amends 179, 281 |
| [284](284-core-draws-through-the-gpu.md) | 2026-11-15 | Core draws through the GPU: one device per Host, a target per window, fallback to the CPU | amends 281, 282 |
| [285](285-gpu-swapchain-of-dmabufs.md) | 2026-11-16 | A swapchain of exported dmabufs, without a copy; `TELA_PRESENT` | amends 281, 284 |
| [286](286-gpu-work-not-done.md) | 2026-11-16 | GPU work not done: backdrop cache, occlusion culling, layers without a target | amends 200, 241, 282, 284 |
| [287](287-gpu-plain-pipeline-no-bases.md) | 2026-11-16 | A plain GPU pipeline for the insides of shapes; no damage bases on the GPU | amends 275, 282 |
| [288](288-gpu-default-on-hardware-devices.md) | 2026-11-16 | The GPU is the default on every hardware device | amends 284, 285 |
| [289](289-win32-swapchain-and-contract-v14.md) | 2026-11-16 | `Win32SurfacePresenter`: a Vulkan swapchain on the HWND (contract v14) | amends 281, 284, 285 |
| [290](290-gate-attempts-apparatus-budgets.md) | 2026-11-16 | The gate (`internal/gate`), three attempts per failure, apparatus by approval, budgets, `LIMITATIONS.md` | amends 219, 267 |
| [291](291-telatest-idle-check.md) | 2026-11-17 | `telatest.App.Pending` and `ExpectIdle` | amends 290 |
| [292](292-post-goes-to-the-posting-app.md) | 2026-11-17 | `tela.Post` goes to the app that posts, with several apps in a process | amends 051, 059, 180 |
| [293](293-lint-dependencies-from-export-data.md) | 2026-11-17 | `tela lint` reads dependencies from export data | amends 173 |
| [294](294-app-declaration.md) | 2026-11-17 | `tela.App` is the app's one declaration: `Publisher`, `Schemes`, `FileTypes`, `Services`, icon, version | amends 227 |
| [295](295-tela-package.md) | 2026-11-17 | `tela package`: AppImage, `deb`, flatpak, MSIX, `zip`, macOS `.app` and `dmg` | amends 127, 227 |
| [296](296-update-package.md) | 2026-11-17 | Package `update` and `tela update`: signed manifests, self-update with rollback |  |
| [297](297-logs-crashes-toast-activator.md) | 2026-11-17 | `desktop.Logger`, crash reports (`OnCrash`), the Windows toast activator | amends 127, 235 |
| [298](298-app-building-blocks.md) | 2026-11-19 | App building blocks: `UseAsync`, `router`, `oauth`, `kit.Markdown`, SQLite recipe, start at login, tasks, `tela new -template` (contract v16) | amends 128 |
| [299](299-devtools-over-tela-dev.md) | 2026-11-20 | DevTools over `tela dev`: tools socket, `tela devtools`, `tela mcp --attach` | amends 111, 112, 174 |
| [300](300-telatest-node-identity.md) | 2026-11-20 | Node identity in `telatest` and `tela mcp` refs | amends 174 |
| [301](301-tela-lsp.md) | 2026-11-20 | `tela lsp`: diagnostics, completion and hover for classes | amends 173 |
| [302](302-telatest-instrument-and-mcp-devtools.md) | 2026-11-20 | `telatest.Instrument`, `[src=…]`, `tela mcp` tools `state`, `logs`, `perf`, `prefer` | amends 174, 299 |
| [303](303-film-and-session-tests.md) | 2026-11-20 | `telatest.App.Film`, `snapshot --film`, `tela mcp` writes the session as a test | amends 174, 302 |
| [304](304-devtools-window-and-no-preference-scheme.md) | 2026-11-20 | DevTools window: protocol 2, `SystemSettings.LightMode` (contract v17) | amends 112, 299 |
| [305](305-breaking-changes-ship-a-fix.md) | 2026-11-20 | Every breaking change ships a `tela lint -fix` rule; `migrate:` in the changelog | amends 173, 208 |
| [306](306-telatest-accessibility-audit.md) | 2026-11-20 | `telatest`'s accessibility audit: `ExpectAccessible`, `Audit`, rules by ID | amends 246 |
| [307](307-telatest-gaps.md) | 2026-11-20 | `telatest` gaps: `Modifiers`, `HasRange`, waits settle for `UseAsync` | amends 086, 221, 237, 259, 291, 298 |
| [308](308-pending-kinds-and-mcp-gaps.md) | 2026-11-20 | Kinds of `telatest` pending work; `tela mcp` waits and scrolls better | amends 174, 291, 299, 300, 303, 307 |
| [309](309-tela-dev-keeps-hook-internals-renames-and-compositions.md) | 2026-11-20 | `tela dev` keeps the state of `aria` and `kit` hooks, renamed components and IME compositions | amends 112, 113, 114 |
| [310](310-tela-dev-debug-builds-and-desktop-services.md) | 2026-11-20 | `tela dev --debug` for `dlv`; desktop services across reloads | amends 116, 184, 187, 214 |
| [311](311-waits-move-the-clock-only-for-the-clock.md) | 2026-11-20 | A `telatest` wait moves the clock only for what is on the clock | amends 307 |
| [312](312-tela-check-and-verify.md) | 2026-11-22 | `tela check` and `tela verify` | amends 174, 306 |
| [313](313-llms-core-and-recipes.md) | 2026-11-22 | `docs/llms.txt` is a short core with recipes in `docs/llms/` | amends 177 |
| [314](314-gate-budget-after-a-core-edit.md) | 2026-11-22 | The gate's time budget after an edit of `internal/core` is 200 s | amends 290 |
| [315](315-external-textures.md) | 2026-11-23 | External textures: `tela.UseTexture`, `h.Texture`, `SubmitImage`, `Import`, fences and releases |  |
| [316](316-gpu-imports-dmabufs.md) | 2026-11-23 | The GPU renderer imports dmabufs on Linux | amends 315 |
| [317](317-refresh-rate-of-a-window.md) | 2026-11-23 | `FrameEvent.Refresh`: the refresh interval of a window's output (contract v18) |  |
| [318](318-telatest-textures.md) | 2026-11-23 | `telatest` drives external textures; `FakeTextureDevice` | amends 315 |
| [319](319-canvas.md) | 2026-11-24 | `h.Canvas`: a paint-phase draw function with Canvas 2D's names |  |
| [320](320-hello-size-budget-after-canvas.md) | 2026-11-24 | Size budget of `examples/hello` after the canvas: 22.1 MB | amends 290 |
| [321](321-svg-text.md) | 2026-12-13 | SVG text as usvg lays it out | amends 095 |
| [322](322-svg-filters.md) | 2026-12-13 | SVG filters: `gfx.FilterGraph` |  |
| [323](323-svg-images-patterns-markers.md) | 2026-12-14 | SVG images, patterns, markers, `paint-order` | amends 095 |
| [324](324-pdf-writer.md) | 2026-12-13 | `internal/gfx/pdf`: display lists as vector PDF |  |
| [325](325-union-coverage-of-overlapping-contours.md) | 2026-12-13 | Overlapping contours of a path cover their union |  |
| [326](326-paths-covered-from-their-edges.md) | 2026-12-13 | Monotone paths covered in the shader from their edges, not the atlas | amends 282 |
| [327](327-print-dialogs.md) | 2026-12-13 | `Desktop.Print`: the native print dialogs (contract v19) |  |
| [328](328-pages-and-pdf-export.md) | 2026-12-13 | Pages and PDF: `tela.Paginate`, `ExportPDF`, `desktop.Print`, `print:`, `break-*` |  |
| [329](329-svg-gaps.md) | 2026-12-14 | SVG gaps of the resvg suite; Chromium wins where they differ | amends 095 |
| [330](330-print-headers-numbers-live.md) | 2026-12-14 | Printing: repeated table headers, page headers and footers, `tela.Snapshot(ref)` | amends 328 |
| [332](332-text-bidi-override-and-svg-text-gaps.md) | 2026-12-14 | `text.Paragraph.Bidi`; an inline `h.Dir` isolates its text; SVG text gaps | amends 090, 321 |
| [333](333-paths-covered-from-the-boundary-of-their-union.md) | 2026-12-14 | Any path covered in the shader from the boundary of its union | amends 326 |
| [334](334-parallel-flows-on-pages.md) | 2026-12-14 | Printing: items of a flex or grid row break in parallel | amends 328, 330 |
| [335](335-outlines-after-in-flow-content.md) | 2026-12-14 | Outlines painted after their outline root's in-flow content | amends 045 |
| [336](336-hello-size-budget-after-svg-and-pdf.md) | 2026-12-15 | Size budget of `examples/hello` after SVG and PDF: 23.2 MB | amends 290, 320 |
| [337](337-the-union-is-defined-pixel-by-pixel.md) | 2026-12-15 | The union coverage is defined pixel by pixel | amends 325 |
| [338](338-audio.md) | 2026-12-16 | Package `audio`: API, codecs, `pion/opus`, sound servers |  |
| [339](339-audio-package.md) | 2026-12-16 | How `audio`'s player works; fake devices in tests |  |
| [340](340-media-session.md) | 2026-12-16 | Media session: MPRIS, Windows and macOS media controls (contract v20) |  |
| [341](341-video.md) | 2026-12-19 | Package `video`: VP8, VP9 and AV1 by `gen2brain/vpx` and `gav1d`; `kit.Video` | amends 315 |
| [342](342-yuv-textures.md) | 2026-12-19 | YUV textures: `Texture.SubmitYUV` | amends 315, 341 |
| [343](343-x11-paces-at-the-refresh.md) | 2026-12-19 | X11 paces at the monitor's refresh rate | amends 317 |
| [344](344-video-player-clock.md) | 2026-12-19 | The video player's clock: the sound is the master |  |
| [345](345-windows-shared-textures.md) | 2026-12-19 | Textures import Direct3D shared textures on Windows: `tela.D3DTexture` | accepted; amends 315, 316 |
| [346](346-goldens-flushed-per-row.md) | 2026-12-22 | Goldens are PNGs flushed after every row | amends 022 |
| [347](347-x2-goldens-where-scale-matters.md) | 2026-12-22 | `_x2` goldens only where the scale matters | amends 022 |
| [348](348-testdata-out-of-module-zip.md) | 2026-12-22 | Test data stays out of the module zip |  |
| [349](349-rewritten-history.md) | 2026-12-22 | The repository's history rewritten without old goldens; the original in `refs/archive/*` |  |
| [350](350-web-platform.md) | 2026-12-23 | The web as a platform (`js/wasm`): canvas, hidden text field, ARIA tree |  |
| [351](351-package-web.md) | 2026-12-23 | Package `web`: typed functions declared once, `UseQuery`, `UseMutation`, `Sessions` | amends 350 |
| [352](352-pages-as-html.md) | 2026-12-23 | Screens as HTML pages without a program; `telatest.SiteJSON` | amends 350 |
| [353](353-web-files-and-fonts.md) | 2026-12-23 | Files, fonts and size of a web app; `tela.FontURL` | amends 244, 253, 350 |
| [354](354-webgpu-device.md) | 2026-12-23 | The GPU renderer in a browser: a WebGPU device | amends 281, 282, 350 |
| [355](355-pages-on-the-server.md) | 2026-12-23 | Pages made on the server: `web.Pages`, `web.Head`, `web.Main`, `router.Navigate` | amends 351, 352 |
| [356](356-wasm-vectors.md) | 2026-12-23 | The rasterizer's inner loops with WebAssembly vectors | amends 350 |
| [357](357-web-socket.md) | 2026-12-23 | `web.Socket`: a function that talks both ways over a WebSocket | amends 351 |
| [358](358-pinches-and-touch-action.md) | 2026-12-23 | A pinch is the wheel with Ctrl; Tailwind's `touch-*` classes (contract v21) | amends 350 |
| [359](359-pictures-of-what-moves.md) | 2026-12-23 | `tela.ScaleFn` and `will-change-transform`: a kept picture while the transform changes | amends 028, 061, 275 |
| [360](360-links-in-tabs-and-suspended.md) | 2026-12-23 | Links in another tab; `WindowState.Suspended` | amends 233, 350 |
| [362](362-web-server-options.md) | 2026-12-23 | Servers behind a proxy (`web.TrustProxies`), `Accept-Language`, `Route.Prerender` | amends 351, 352, 355 |
| [363](363-web-client-and-server-gaps.md) | 2026-12-23 | `web`: cookies of a desktop client, `ParseFlags`, `OnSettled`, `Sessions.SignedIn` | amends 351, 355 |
| [364](364-forms-without-a-program.md) | 2026-12-23 | Forms without a program: `web.SubmitTo` | amends 351, 355 |
| [365](365-web-offline.md) | 2026-12-23 | `tela build -web -offline`: a service worker; `tela package -web` | amends 350, 355 |
| [366](366-audio-in-a-browser.md) | 2026-12-23 | Audio in a browser: Web Audio, the microphone, the media session | amends 338, 340 |
| [367](367-browser-codecs.md) | 2026-12-23 | `video` decodes with the browser's codecs (WebCodecs) | amends 341 |
| [368](368-labels-for-arias-and-kits-texts.md) | 2026-12-23 | Labels for every text that `aria` and `kit` say | amends 251 |
| [369](369-aac-in-a-browser.md) | 2026-12-23 | AAC in a browser | amends 338, 366, 367 |
| [370](370-browser-services.md) | 2026-12-23 | Browser services: `UseUnsavedChanges`, `Share`, `UseKeepAwake`, `UseOnline`, `SetBadge` (contract v22) | amends 178, 350 |
| [371](371-location.md) | 2026-12-23 | The device's location: `desktop.CurrentLocation`, `UseLocation` | |
| [372](372-camera.md) | 2026-12-23 | Package `camera`, in a browser | |
| [373](373-size-budget-24-mb.md) | 2026-12-23 | The size budget of `examples/hello` is 24 MB | amends 290, 336 |
| [374](374-images-decoded-by-the-browser.md) | 2026-12-24 | In a browser, the browser decodes large images | amends 098, 350 |
| [375](375-browser-services-on-desktops.md) | 2026-12-24 | The browser services and location on desktops | amends 370, 371 |
| [376](376-access-tree-for-bridges.md) | 2026-12-24 | What the accessibility tree gives the bridges: settable numbers, relations, text geometry (contract v23) | amends 246, 277 |
| [377](377-web-functions-are-funcs.md) | 2026-12-24 | A function that `web.Query` declares is called as a function: `ListNotes(ctx, req)` | amends 351 |
| [378](378-kit-texts-are-strings.md) | 2026-12-24 | The texts of `kit` are strings: `Title: "Settings"`, `Text: "Save"`; `TitleContent` takes a component | amends 129 |
| [379](379-bind-and-value-field.md) | 2026-12-24 | `Bind` on the controls of `kit`; `Value.Field` binds one field of a struct; a value that nothing stores warns | amends 130, 136 |
| [380](380-forms-that-check-themselves.md) | 2026-12-24 | `kit.UseForm`: when an error shows, and the rules of a type in package `form`, for the screen and the server | amends 379 |
| [381](381-a-structure-for-apps.md) | 2026-12-24 | The structure that the guide recommends: by who owns the data |  |
| [382](382-kit-app.md) | 2026-12-24 | `kit.App`: the theme and the base colors of a window that uses `kit` | amends 130 |
| [383](383-bind-open.md) | 2026-12-24 | `BindOpen` on what opens in `kit`; `BindChecked` and `Bind` on the items of a menu | amends 379 |
| [384](384-web-usestream.md) | 2026-12-24 | `web.UseStream`: a component listens to a stream while it is mounted | amends 351 |
| [385](385-form-lists.md) | 2026-12-24 | `Form.List`: the rows of a slice, at any depth, are fields of a form, with their errors and keys; `form.Errors` takes the address of an element | amends 380 |
| [386](386-github-wiki-retires.md) | 2026-12-24 | The GitHub wiki retires; CI runs the browser tests, the codec vectors and the site on branches | amends 206 |
| [387](387-access-bridge-inputs.md) | 2026-12-24 | The rest of what the accessibility bridges need: scroll offsets, the cells of a table, the clipboard, selecting in lists; `tela dev` keeps a screen reader's place | extends 376 |
| [388](388-number-input.md) | 2026-12-24 | `kit.NumberInput`: a field for a number, pointers for its limits, three places for its buttons |  |
| [389](389-positioned-spans-in-the-stacking-context.md) | 2026-12-24 | Positioned spans are painted and hit among the boxes of their stacking context | amends 268 |
| [390](390-files-notifications-secrets-on-phones.md) | 2026-12-24 | Files, notifications and secrets on phones: copies to open, documents that get what the app writes, permission at the first notification, Keychain and AndroidKeyStore | proposed; extends 353, 393 |
| [391](391-camera-and-location-on-phones.md) | 2026-12-25 | The camera and the location on phones: pictures upright, off in the background and back with the app, the location only on the screen, the texts of the questions in the build | proposed; extends 371, 375, 393 |
| [392](392-each-finger-clicks.md) | 2026-12-25 | Each finger clicks what it taps while others are down, one finger at a time for an element; mouse events stay with the first one | accepted |
| [393](393-android-and-ios-experimental.md) | 2026-12-24 | Android and iOS, experimental in every release: no C instead of no cgo, on Go 1.28 | accepted; amends 001 |
| [394](394-vulkan-on-android.md) | 2026-12-24 | The GPU on Android: the Vulkan device, a swapchain on the Activity's surface | proposed; amends 281, 289, 393 |
| [395](395-metal-device.md) | 2026-12-24 | A Metal device, for iOS first | proposed; would extend 281, 282, 288 |
| [396](396-safe-area.md) | 2026-12-24 | The window of a phone is the whole screen: `Metrics.Safe` and `Keyboard`, content in the safe area, backgrounds under the bars, `App.EdgeToEdge`, `pt-safe` | proposed; amends 393, extends 238 |
| [397](397-audio-on-phones.md) | 2026-12-24 | Audio on iOS (RemoteIO) and Android (AAudio): the Mac's engine, and who has the phone's sound | proposed; extends 338, 393 |
| [398](398-system-codecs-on-phones.md) | 2026-12-24 | H.264, HEVC and AAC on iOS (VideoToolbox, AudioConverter) and Android (AMediaCodec), VP9 and AV1 of an iPhone's chip, and VP8, VP9 and AV1 of Android | proposed; extends 367, 369, 393, 422 |
| [399](399-screen-readers-on-phones.md) | 2026-12-24 | VoiceOver and TalkBack: the stops of a phone's reader (`internal/platform/internal/reader`), the labels `tela.access.*` (contract v36) | proposed; extends 246, 393 |
| [400](400-notification-links.md) | 2026-12-24 | `Notification.Open`: a link that `UseLaunch` gets when a notification is clicked after its process ended, or without an `OnClick` | extends 297 |
| [401](401-app-building-blocks-rest.md) | 2026-12-24 | The router's history keeps 50 entries; `kit.Markdown` has footnotes, heading anchors and in-document links; `oauth` checks `iss`, retries a 401 and tells of a token not stored | amends 298 |
| [402](402-mcp-attach-test-and-pending.md) | 2026-12-24 | `tela mcp --attach` tests replay other windows, resizes and dark mode; a `UseGo` goroutine parked in `NextFrame` is pending once | amends 308 |
| [403](403-drags-svg-print-and-menu-cues.md) | 2026-12-24 | A resting drag follows what scrolls under it; CSS geometry and `calc()` in SVG; ink crosses pages; drawn menus follow Windows' access key setting | amends 260, 272, 329, 330, 334 |
| [404](404-pointer-lock-and-game-input.md) | 2026-12-24 | Pointer lock with the web's names, and `tela.UseGameInput`: the mouse and the keys of a view, read once a frame | extends 315 |
| [405](405-only-the-tests-a-change-needs.md) | 2026-12-24 | Agents run only the tests a change needs; the full suite only when a phase or a version closes | amends 290 |
| [406](406-text-selection-and-fonts-as-chromium.md) | 2026-12-24 | Selection by span and the Linux primary selection; `space-x-*` as margins; hyphens by parts; variable and regional installed fonts; CFF without a copy | amends 70, 269, 270, 271, 279 |
| [407](407-gamepads-and-mouse-buttons.md) | 2026-12-24 | Gamepads (`f.Pad(0)`: sticks, buttons by place, rumble) and the mouse's buttons in `tela.UseGameInput`, a frame by device; `internal/gamepad` with a driver per system | extends 404 |
| [408](408-media-sessions-live-sources-and-tags.md) | 2026-12-25 | A media session for videos, with the player as an argument; shuffle and repeat; `audio.Live` and `video.Live`; tags in encoders | amends 340, 344; extends 339 |
| [409](409-camera-on-linux.md) | 2026-12-25 | `camera` on Linux with V4L2, without the portal and PipeWire; `device/convert`, from a system's picture to a frame | extends 372 |
| [410](410-touch-on-the-desktop.md) | 2026-12-25 | Fingers on Wayland, X11 and Windows as pointers of their own; text selected with a finger; a long press opens the context menu | extends 265, 267, 358 |
| [411](411-camera-on-windows.md) | 2026-12-25 | `camera` on Windows with Media Foundation: an asynchronous source reader, its MJPEG decoder; `internal/mfapi`, for the decoders too | extends 372, 409 |
| [412](412-small-apis.md) | 2026-12-25 | `NumberInput.BindOptional`, `Form.Validate` of some fields, `kit.UseMarkdown`, `oauth.Config.Issuer`, the ARIA props of columns and spans, `h.ID` in the accessibility trees, `telatest` additions, the caret of a prefilled `Input` at its end, `hyphen/de` | amends 270, 380, 387 |
| [413](413-camera-on-macos.md) | 2026-12-25 | `camera` on macOS with AVFoundation, never run on a Mac; `internal/darwin/privacy`, the question for the microphone and the camera | extends 372, 409, 411 |
| [414](414-coarse-pointer.md) | 2026-12-25 | `pointer-coarse:` and its family, `tela.UseCoarsePointer`, `SystemSettings.Pointers` by Chromium's rules (contract v30); the larger buttons of `NumberInput` go by it | amends 388, extends 209, 410 |
| [415](415-the-system-decoders.md) | 2026-12-25 | H.264, HEVC and AAC with the system's decoders: Media Foundation on Windows, VideoToolbox and AudioToolbox on macOS, ffmpeg on Linux (416); `internal/video/sysdec`, what their drivers share | amends 338, 341; extends 367, 369 |
| [416](416-ffmpeg-on-linux.md) | 2026-12-25 | H.264, HEVC and AAC on Linux with the `ffmpeg` program that is installed, a process over pipes for each track; `internal/video/ffmpeg` | amends 338, 341, 415 |
| [417](417-places-of-accessibility-nodes.md) | 2026-12-25 | `AccessNode.Bounds` measured from the content of a scroll container (`Scroller`, `Origin`), so that a scroll sends the container alone; `AccessTree.Bounds`, `Layout` and `Moved`; contract v31, protocol 33 | amends 246, 277 |
| [418](418-gpu-opens-in-the-background.md) | 2026-12-25 | The GPU opens beside the first frame, keeps its compiled shaders on disk and is tried again after a failure; tables for wide shadows, tiles for large images | amends 281, 284, 287 |
| [419](419-smaller-programs.md) | 2026-12-25 | The index of the installed fonts is Tela's own, and `internal/core` imports neither `encoding/json` nor `log/slog`; SVG and `kit.Markdown` stay in every app that has them today | extends 35, 244 |
| [420](420-a-token-in-page-forms.md) | 2026-12-25 | An anti-CSRF token in the forms of `web.SubmitTo`: a cookie and a masked field; pages with such a form are private to caches | amends 364 |
| [421](421-audio-worklet.md) | 2026-12-25 | Audio in a browser through an `AudioWorklet` where the page has one, and the nodes of Web Audio elsewhere; its script `tela.<hash>.js` in a site | amends 366 |
| [422](422-own-video-decoders-as-a-fallback.md) | 2026-12-25 | `video` plays with the platform's decoders, VP8, VP9 and AV1 too; Tela's are a fallback that `tela build -codecs` (the tag `telacodecs`) adds on every system, or the import on a desktop | amends 341, 367, 415, 416 |
| [423](423-orientation-of-photos-and-videos.md) | 2026-12-25 | Photos turned by their Exif orientation and videos by the matrix of their file, as in browsers; `internal/orient` | amends 98, 341, 374 |
| [424](424-an-indeterminate-checkbox.md) | 2026-12-25 | An indeterminate checkbox: `Indeterminate` (aria, kit), `h.AriaCheckedMixed` and the `aria-[checked=mixed]:` variant | extends 97, 100, 171 |
| [425](425-choices-in-page-forms.md) | 2026-12-25 | `Name` on the checkbox, switch, radio group and select of `kit`: fields of a form of `web.SubmitTo`, and the browser's own in a page without the program | amends 364 |
| [426](426-own-video-decoders-in-tests.md) | 2026-12-25 | In `telatest` and the headless captures, the decoders of `video/codecs` come before the platform's | amends 422 |
| [427](427-sony-and-nintendo-pads-on-windows.md) | 2026-12-25 | The DualShock 4, the DualSense and the Switch Pro Controller on Windows, from their raw HID reports, beside XInput; each pad appears once; `internal/gamepad/hid` | amends 407 |
| [428](428-cameras-of-pipewire.md) | 2026-12-25 | `camera` on Linux has the cameras of libcamera and, in a Flatpak, the portal's: a client of PipeWire's native protocol; V4L2 stays the first | amends 409 |
| [429](429-plurals-and-number-formats-of-cldr-48.md) | 2026-12-25 | Plural rules of CLDR 48 with the compact exponent, ICU's compact percentages, ended currencies and more number skeletons; no measure units | amends 266 |
| [432](432-notifications-that-outlive-the-process-on-linux.md) | 2026-12-25 | On Linux a click on a notification with a link starts the app that ended: the notification portal and a D-Bus service file, without `DBusActivatable` | amends 217, 400 |
| [433](433-selected-text-as-html.md) | 2026-12-25 | A copy and a drag of static text carry HTML too, by kinds and roles, without sizes; `h.OnSelectionDragStart` changes or cancels the drag | amends 271 |
| [434](434-delta-updates.md) | 2026-12-25 | Delta updates: `tela update manifest -patches n`, bsdiff over the uncompressed bytes (`internal/delta`), the whole file when one fails; a zip folder's program is replaced in one step | amends 296 |
| [435](435-svg-css-images.md) | 2026-12-25 | Gradients and images in the `background` and the masks of an SVG file, as Chromium; the gradients of CSS move to `internal/gfx/cssimage`; the limit on text stays | amends 095, 329 |
| [437](437-touch-keyboard-on-windows.md) | 2026-12-25 | A field that a finger or a pen focuses opens the touch keyboard of Windows; the app is not told what it covers | extends 410 |
| [438](438-files-in-page-forms.md) | 2026-12-25 | Files in the forms of `web.SubmitTo`: `web.File` and `kit.FileInput`; icons in the list of a select where the browser can; offline keeps the public pages of a server | amends 364, 365, 425 |
| [439](439-spans-on-pages-and-in-percent.md) | 2026-12-26 | A span with an opacity, a filter or a blend mode is a group over its lines; on pages, positioned spans are painted in their stacking context, except in an `absolute` box; edges in percent are of the paragraph's width | amends 066, 268, 389 |
| [440](440-what-printing-still-did-differently.md) | 2026-12-26 | Printing: absolute boxes never move a page's end, items paint past their strips, and images of pages round rectangles to whole pixels | amends 330, 334, 403 |
| [441](441-dpop-in-oauth.md) | 2026-12-26 | `oauth.Config.DPoP` binds the tokens to a key kept with them (RFC 9449); a Bearer answer fails the sign-in | amends 298, 401 |
| [442](442-notifications-and-small-gaps-of-the-browser.md) | 2026-12-26 | In a browser a click on a notification outlives the page where the site has a service worker (`tela build -web -offline`), with its actions; a hidden or second tab keeps the last change of a big file; Chromium's browsers choose a sound output | amends 353, 400 |
| [443](443-pages-in-the-visitors-language.md) | 2026-12-26 | `i18n.T`, `Locale`, the `Format` functions and Tela's labels are in the visitor's language while a page is built | amends 362 |
| [444](444-frames-of-a-dialog.md) | 2026-12-26 | The frames of a dialog on the CPU: a scrim that fades without a layer, a small change under one that appears, a glass pane that fades blurs once | amends 200, 275 |
| [445](445-sticky-columns-in-a-virtual-table.md) | 2026-12-26 | `Sticky` columns in a `kit.Table` with `RowHeight`, laid out as a plain one, and at the end of any table; an `Alert`'s action in its grid; `kit.Markdown` keeps building every block | amends 139, 199, 263 |
| [446](446-links-and-selection-for-assistive-technologies.md) | 2026-12-26 | AT-SPI Hypertext with the words of the links; an assistive technology selects the text outside fields (contract v33, protocol 35); `tela.role.*` labels; UI Automation scrolls in a row | amends 376, 387 |
| [447](447-what-was-left-of-the-gpu-renderer.md) | 2026-12-26 | Explicit synchronization of dmabufs on Wayland (`wp_linux_drm_syncobj_v1`), atlas pictures gathered on WebGPU, and what the GPU renderer leaves | amends 283, 354 |
| [448](448-hyphens-in-ligatures-and-the-region-of-kana.md) | 2026-12-26 | A word breaks inside a ligature, whose two parts are shaped again; kana and Hangul say the region of the fallback font in another language; one rule of synthetic bold on every system | amends 269, 270 |
| [452](452-tela-build-for-phones.md) | 2026-12-25 | `-android` and `-ios` of `tela build`, `run` and `dev`: Tela writes and signs the packages, never handles an Apple account, and `dev` reinstalls | accepted; extends 227, 295, 393 |
| [453](453-a-finger-that-slides-off-does-not-click.md) | 2026-12-27 | A touch or a pen that slides off what it pressed does not click it | proposed; amends 055 |
| [454](454-size-budget-25-mb.md) | 2026-12-27 | The size budget of `examples/hello` is 25 MB | amends 290, 373 |
| [455](455-coretext-draws-the-emoji-of-an-iphone.md) | 2026-12-27 | CoreText draws the emoji of an iPhone, whose images only Apple reads | extends 393 |
| [456](456-overlay-scrollbars-over-positioned-descendants.md) | 2026-12-27 | Overlay scrollbars are painted, and pressed, over the positioned boxes that their container scrolls | amends 045 |
| [457](457-a-suspended-window-does-not-pause-its-children.md) | 2026-12-28 | A suspended window does not pause its children, which have a state of their own | amends 233 |
| [459](459-gpu-by-default.md) | 2027-01-01 | The GPU renderer is in every build; the tag `telacpu` leaves it out, which keeps a Linux program static | amends 281, 290, 394, 395, 454 |
