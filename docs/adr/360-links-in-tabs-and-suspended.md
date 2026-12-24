# ADR-360: Links in other tabs, and suspended windows

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (extends ADR-350, amends ADR-233)

## Decision

- **`platform.History.Open(address, mods)`** opens a link where the browser puts one clicked with those modifiers: another tab, or a window with Shift. Only a backend in a browser has a `History`, so nothing changes elsewhere.
- **What opens one** (`internal/core/newtab.go`): on an `A` with a `Href`, a primary click with Ctrl (Command under the Mac flavor) or Shift, and a middle click. Not with Alt.
- **The handlers:** `OnClick` is dispatched as in a browser and `PreventDefault` keeps the link closed; for a middle click, that of its press or release. An `OnClick` of the link that takes no event does not run, and package aria's hooks do not press.
- **`tela.WindowState.Suspended`** is `platform.WindowState.Suspended`, which ADR-233 kept from apps: the system shows nothing of the window now. The contract does not change: Wayland (xdg-shell 6) and the browser (a hidden tab) set it already, and the other backends leave it false. It is not `Minimized`, which stays what the user did.

## Why

A plain click on an `A` has no default action in Tela, so every link navigates in its `OnClick` and none looks at the modifiers. As in React, it would then navigate here and open the tab too. A handler without the event cannot tell the two apart; one that takes it can. `router.Link`, `kit.Markdown` and the links of apps work as they are.

A tab in the background is the usual state of a web app, which wants to stop its refreshing and its sound there.

## Not done

Ctrl+Enter on a focused link; the browser's own menu of a link.
