# ADR-403: Resting drags, CSS in SVG, ink across pages, and Windows' access key setting

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-272, ADR-329, ADR-330, ADR-334 and ADR-260.

## Decision

- **Drags (272):** after a scroll, a drag that rests is hit-tested again, so what comes under it gets enter, over and leave. An `Input` autoscrolls only near its own sides; elsewhere its container does.
- **SVG (329):** the geometry properties of CSS beat the attributes (SVG 2, and Chromium; two cases of resvg's suite that ask for SVG 1.1 now fail). `calc()` is read in every length. Entities may hold entities, each expanded once and within the limits (64 entities; 128 bytes, 4096 with markup; 1 MiB added in all).
- **Printing (330, 334):** shadows, outlines and filters cross the end of a page. Absolute boxes break as flows that do not move where the pages break; what is left of one after its container goes on in the next pages, with pages added when there are none. A forced break in an item fills the page for its row. An opaque container paints again the edges between strips.
- **Menus (260):** drawn menus underline their access keys always when Windows says so: `SystemSettings.AccessKeyCues`, platform contract v26, remote protocol 27. A long press is not keyboard input and shows none.

## Why

Each was a known difference from Chromium or from the native menus. A text that overflows a row's item sideways is still torn at a page's end: each item would need a list of its own.
