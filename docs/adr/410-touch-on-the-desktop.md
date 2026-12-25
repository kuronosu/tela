# ADR-410: Fingers on the desktop

- **Date:** 2026-12-25
- **Status:** Proposed, the owner reviews: the owner asked for touch on the desktop and has not seen how text is selected. Extends ADR-265, ADR-267 and ADR-358.

## Decision

- **A finger is a pointer of its own**, `PointerTouch`, on Wayland (`wl_touch`), X11 (XInput 2.2) and Windows (`WM_POINTER`), as in browsers. The mouse events that a system makes of it never reach the app. The contract for backends is "Touch screens" in `internal/platform`.
- **Text, on every backend:** a long press selects a word, two handles drag the ends, a tap leaves a handle under the caret, and a menu has Cut, Copy, Paste and Select All. An element's own long press, links, buttons, draggables and `select-none` go before the selection.
- **The focus and the caret of a touch wait for its release**, so a scroll moves neither.
- **A long press opens the context menu** of an element with `OnContextMenu`.
- **A finger ends the hover of the mouse** until the mouse moves.
- **A title bar follows a finger** as it follows a mouse, with the limits of a double tap.

## Why

A finger as a mouse selected text where the user wanted to scroll, and could not scroll at all. Chromium does the same on the desktop, but for a `Draggable`, which there needs a flag: here a finger that moves drags it (ADR-358).

## What it changes

No API. `OnFocus`, `OnBlur` and `OnContextMenu` run at other moments with a finger.
