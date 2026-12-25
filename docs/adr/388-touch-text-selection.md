# ADR-388: Selecting and editing text with a finger

Status: Proposed (2026-12-24)

**Decision.** For `PointerTouch`, on every backend, core selects as the
browsers of phones do: a long press selects a word, two handles drag the ends,
a tap leaves a handle under the caret, and a menu has Cut, Copy, Paste and
Select All (`internal/core/touchsel.go`). Android's rule holds where the two
systems differ: a long press in a field selects a word on iOS too.

- An element's own long press, links, buttons, draggables and `select-none` win
  over the selection, and the selection over the scroll and the click.
- The focus and the caret of a touch wait for its release: a scroll moves
  neither.
- Core draws the handles, in the color of the selection, as floats in a portal
  above all others: a drag lays out nothing.
- The menu is the system's where the window implements `platform.EditMenuer`
  (iOS 16, Android; contract v25), else core's.

**Why.** Without it a phone cannot copy a text or correct a word. iOS asks the
user about each paste, except those of its own menu.

**What it changes.** No public API. A handler that ran at the press of a touch
because of the focus (`OnFocus`, `OnBlur`) runs at its release. iOS's Info.plist
has `CFBundleAllowMixedLocalizations`, for the menu in the phone's language.
