# ADR-350: The web as a platform

- **Date:** 2026-12-23
- **Status:** Accepted (the owner opened the phase on 2026-12-23: whole apps and simple pages, one app adapted to client and server; the shape below: proposed, the owner reviews). Amends §1's non-goals, §2, §5, §15.

## Decision

`GOOS=js GOARCH=wasm` is a platform of Tela, in three layers that one app shares:

1. **The app on a canvas.** `internal/platform/web` is a backend like the others: the same trees, layout, text and pixels, presented to a `<canvas>` (2D, or WebGPU where there is one). DOM only where the browser needs it: a hidden text field for the IME and touch keyboards, and an ARIA tree from `AccessUpdate`. The browser is reached through `syscall/js`, never cgo or another dependency.
2. **The page as HTML.** A screen is also rendered to real HTML and CSS from the same node tree and classes. It is what a search engine reads and what shows before the program arrives. A page with nothing to run ships no program at all.
3. **Client and server.** A public package `web` has functions declared once and called from anywhere: in the browser over `fetch`, in a server or a desktop program directly (or over HTTP with a base URL). Server code is not linked into the program sent to the browser. `web.Handler` serves pages, program, assets and functions.

`router` follows the browser's address and history. Files, settings and dialogs keep their Go API over a virtual file system. What a browser lacks answers `ErrUnsupported`.

`net/http` is not linked into the browser program by Tela's own packages (it costs 1.8 MB compressed).

## Why not the DOM for apps

A DOM backend would still carry Go's runtime, and would be a second layout, text and paint engine to keep equal to Tela's. Exact (expo/exact) emits DOM because its compiler can analyse its language whole; Go components cannot be. Layer 2 takes what is worth taking: content readable without a program, and paying only for what a page uses.

## Changes

ARCHITECTURE §1, §2, §5, §15; package `web`; `tela build`, `run` and `dev` for the web.
