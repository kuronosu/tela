# ADR-385: The window of a phone is the whole screen, and the content stays in the safe area

- **Date:** 2026-12-24
- **Status:** Proposed. Amends 382; extends 238 (the strip of the title bar).

## Decision

1. **Platform.** On a phone the window's size is the whole screen. `Metrics.Safe` has the insets of the bars and cutouts, `Metrics.Keyboard` the height of the keyboard; both are 0 on desktops. `InsetsEvent` changes them without a new size (a keyboard that moves, frame by frame). Everything else stays in window coordinates.
2. **Layout.** The safe area is the viewport: `h-full`, `h-screen`, `fixed`, breakpoints and floating elements use it. It is a border of the root box, as the title bar's strip is, so nothing translates coordinates and no app changes.
3. **Painting.** The backgrounds of the root and of the boxes that cover the safe area while they rest there (a page, a scrim with its backdrop blur) are painted for the whole window, so a gradient goes on under the bars. Contents and borders are not.
4. **`tela.App.EdgeToEdge`** (as `viewport-fit=cover`) makes the viewport the window less the keyboard. The classes `p-safe`, `m-safe`, `top-safe` and the others, with `-or-N` and `-offset-N`, give the insets; otherwise they are 0.
5. **`BarColorer.SetBarColors(top, bottom)`** replaces `EdgeColorer`: the colors painted under the bars, for the color of their texts.

## Why

A flat color outside a smaller window (before) shows a line against a gradient or an image, and the keyboard made a new surface per frame. Extending only what covers the safe area needs nothing from an app; a header under the status bar is the app's decision.

## What it changes

`telatest.WithInsets` and `App.SetInsets`; protocol v25 of remote windows; ARCHITECTURE §9 (viewport), §10 (classes), §13 (backgrounds) and §15 (contract).
