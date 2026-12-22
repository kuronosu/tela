# ADR-347: `_x2` goldens only where the scale matters

- **Date:** 2026-12-22
- **Status:** Accepted (the owner approved it). Amends ADR-022.

## Decision

- **kit's sheets:** light at scales 1 and 2, dark at scale 1 (`_dark_x2.png` is gone). A scheme and a scale do not depend on each other, and the harness already thinned its `-short` run to light at one scale and dark at the other. Under `-short`: light at 2, dark at 1.
- **The examples' windows:** `_x2` only for `hello`, `counter` (small, and `counter` is compared with Chromium), `dashboard`'s light overview and `login`'s sign-in form, the richest windows. The others (canvas, chat, notes, player, settings, texture, the rest of login, dashboard's dark overview) are checked at scale 1. `notes`' dark overview, which had only an `_x2`, is now `notes_overview_dark.png` at scale 1.
- **Kept:** every `_x2` of the rasterizer, text, core, canvas, `h`, `telatest`, `cmd` and the icons: they test what only a display scale changes (line boxes quantized in device pixels, ADR-159; an `Input`'s width rounded in device pixels, `8a30aa6`; antialiasing).

## Why

The 330 `_x2` goldens were 39 MB of the 109 MB at the tip and 148 MB of 364 MB of PNG in the history. The examples' windows were 31 files, 12 MB at the tip and 84 MB of history, because a design change redoes files of 1 MB, and they compose components whose `_x2` (kit, raster, text) is checked where it is made. In the history an `_x2` changed without its `_x1` in 8 to 16 commits, depending on how they are counted: partial `-short` regenerations of kit's and the examples' goldens as much as the rasterizer, text and core goldens, which stay.

## Changes

95 goldens removed (69 of kit, 26 of the examples), the scale loops of `kit`'s harness and of the examples' tests, `notes_overview_dark.png`. 235 `_x2` remain.
