# ADR-396: The window of a phone is the whole screen, and the content stays in the safe area

- **Date:** 2026-12-24
- **Status:** Proposed. Amends 393; extends 238 (the strip of the title bar).

## Decision

1. **Platform.** On a phone the window's size is the whole screen. `Metrics.Safe` has the insets of the bars and cutouts, `Metrics.Keyboard` the height of the keyboard; both are 0 on desktops. `InsetsEvent` changes them without a new size (a keyboard that moves, frame by frame). Everything else stays in window coordinates.
2. **Layout.** The safe area is the viewport: `h-full`, `h-screen`, `fixed`, breakpoints and floating elements use it. It is a border of the root box, as the title bar's strip is, so nothing translates coordinates and no app changes.
3. **Painting.** Two kinds of boxes are painted beyond the safe area, to the edges of the window: the root and those that cover it while they rest there (a page, a scrim with its backdrop blur), and bars, which cover one axis of it and lie along an edge (a header, tabs, a composer, a rail), as UIKit's do. A bar goes on where its corners are square, with its shadow and its other borders, unless something scrolls it along that axis or clips it, or it is thinner than 12 px (a line). A translation takes it along, so a sheet that slides in has no pop at the end. Contents are cut.
4. **`tela.App.EdgeToEdge`** (as `viewport-fit=cover`) makes the viewport the window less the keyboard. The classes `p-safe`, `m-safe`, `top-safe` and the others, with `-or-N` and `-offset-N`, give the insets; otherwise they are 0.
5. **`BarColorer.SetBarColors(top, bottom)`** replaces `EdgeColorer`: the colors painted under the bars, for the color of their texts.

## Why

A flat color outside a smaller window (before) shows a line against a gradient or an image, and the keyboard made a new surface per frame. Extending what covers the safe area or lies along its edge needs nothing from an app: a bar that ended there showed a strip of the page below it.

## What it changes

`telatest.WithInsets` and `App.SetInsets`; contract v34 and protocol v36 of remote windows; ARCHITECTURE §9 (viewport), §10 (classes), §13 (backgrounds) and §15 (contract). An app for a desktop does not carry what finds the edge boxes, tells the colors of the bars or shows the system's menu: only phones, browsers and `telatest` name it (`core.UsePhone`), and the linker leaves out the rest.
