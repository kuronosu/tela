# ADR-392: Each finger clicks

- **Date:** 2026-12-25
- **Status:** Accepted (the owner, 2026-12-25)

## Decision

With several fingers on the screen, each one clicks what it taps (`OnClick`), on every platform. Before, only the first finger did, as in a browser.

- An element takes one finger at a time, as a button of iOS and Android does: two fingers on a button are one click.
- The clicks of the later fingers have a `ClickCount` of 1, and do not move the focus.
- Mouse events (`OnMouseDown` and the rest) stay with the first finger, as in the DOM. Pointer events already came for all.

## Why

Two thumbs that type overlap: the second press starts before the first one ends, and its click was lost. The same with a pad, a calculator or a game.

## Changes

`internal/core/input.go`. No public API. In a browser an app of Tela now differs from the page around it, which clicks for the first finger alone.
