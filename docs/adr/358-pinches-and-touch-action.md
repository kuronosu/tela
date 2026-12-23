# ADR-358: Pinches and touch-action

- **Date:** 2026-12-23
- **Status:** Proposed (asked for by the owner on 2026-12-23; reviews the shape). Extends ADR-350.

## Decision

- A touchpad's pinch is a `WheelEvent` with `Ctrl` true and `DeltaY = -100*ln(scale)`, Chromium's formula, on every platform (`platform.PinchScroll`, contract v21). Ctrl is only in the event, not a held key. Nothing scrolls with it, so an app without a handler sees no change. No new event or type.
- Sources: `zwp_pointer_gestures_v1` on Wayland, XInput 2.4 on X11, `magnifyWithEvent:` on macOS, `WM_MOUSEWHEEL` with `MK_CONTROL` on Windows, the wheel with `ctrlKey` in browsers and Safari's gesture events.
- In a browser, Ctrl and the wheel reach the app; the page zooms unless a handler calls `PreventDefault`.
- Tailwind's `touch-*` classes are a computed style with CSS's meaning: the intersection from the element to its scroller, and to the root for the page. Tela's own finger scrolling follows it on every platform.
- The browser reads CSS `touch-action` before a press and sees one canvas. The app gets `pointerdown` first, so `touchstart` and `touchmove` are prevented by hit testing: right for the first touch, with no elements to keep in step.

## Why

An app with its own zoom (a board, a map) had to work around Tela in the browser, and had no pinch on Linux and macOS. One handler now serves all.

## Changes

`internal/platform` and its backends, `internal/style`, `internal/core` (`touchaction.go`), `telatest` (`Finger`, `PinchAt`, `TouchpadPinchAt`).
