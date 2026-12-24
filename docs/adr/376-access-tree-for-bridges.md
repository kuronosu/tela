# ADR-376: What the accessibility tree gives the bridges

- **Date:** 2026-12-24
- **Status:** Proposed, the owner reviews. Extends ADR-246 and ADR-277.

## Decision

- **Contract v23** (remote protocol 24): `AccessActionSetNumber`; on a node, `LabelledBy`, `DescribedBy`, `ErrorMessage`, `Language`, `Layout` and `Style`; on an update, `Selection` (static text); `AccessWords`. The doc comment of each says what AT-SPI, UIA and NSAccessibility do with it.
- **Text geometry is lazy and needs no UI thread.** A node holds a snapshot of its paragraph's lines (`text.Geometry`) and the matrix that paints it; the bridge computes visual lines and character boxes from it, on its own thread, when its AT asks. A `text.Layout` whose geometry was taken makes new arrays for its next lines. `tela dev`'s child computes them, as the host cannot call it.
- **Only a window with an active bridge** has layouts and styles in its semantics tree (`Tree.semTexts`).
- **A text node is a run**: it has one style, the one its element's transition ends at. The static selection is one range per update, as the focus.
- `core.OnSetNumber` and `core.AriaErrorMessage` are for `aria` and `kit`; the public API does not change.
- The items of a flat tree are numbered by `aria-level`, as in Chromium. Dev mode warns when Tab reaches an element with neither role nor name.

## Why

Asking the UI thread for a line would block the AT behind a frame (or deadlock with a bridge that waits for the AT), and sending every line with every update would make each scroll cost the whole text. Snapshots keep ADR-246's push model.

## What it leaves out

An `aria-label` alone in a live region is not announced: a toast would end with the name of its Close button.
