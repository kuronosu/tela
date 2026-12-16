# ADR-336: The size budget of examples/hello after SVG and PDF

- **Date:** 2026-12-15
- **Status:** Accepted (the owner's choice; reducing the binary is studied later). Amends ADR-290 and ADR-320.

## Decision

`sizeBudget` of the gate goes from 22,100,000 to 23,200,000 bytes (examples/hello, linux/amd64). It measures 23,054,239.

What the bytes bought, in every app, used or not: about 1,050 KB over phase 31. By the symbols that grew: SVG text, filters, patterns, masks, markers and selectors (`internal/svg`, 269 KB), the filter primitives, union coverage and pattern tiles of the CPU rasterizer (109 KB), bidi spans (`internal/text`, 18 KB), pages and outline order (`internal/core`, 13 KB), the new commands (`internal/gfx`, 11 KB). The rest is what the linker adds for that code: function tables, line tables, type data. The PDF writer is not among them: only apps that export or print link it.

## Why

`h.SVG` is an element core knows, so the linker keeps the whole SVG renderer in an app that shows none, and the filter primitives are cases of a switch every display list goes through. Making either optional needs a registration the app or an import triggers: a design of its own, not a cut at the end of a phase.

## Changes

`internal/gate/steps.go`.
