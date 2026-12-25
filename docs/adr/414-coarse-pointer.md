# ADR-414: Whether the user points with a finger

- **Date:** 2026-12-25
- **Status:** Accepted (the owner lets the main session design the API of the open limitations). Amends ADR-388, extends ADR-209 and ADR-410.

## Decision

- **Tailwind's variants:** `pointer-coarse:`, `pointer-fine:`, `any-pointer-coarse:` and `any-pointer-fine:`, and `tela.UseCoarsePointer()` for what classes cannot do. The exported pages have the media queries.
- **`SystemSettings.Pointers`** is one value of four: a mouse, a mouse and a touch screen, a touch screen and a mouse, a touch screen. The zero is a mouse. Two or three booleans could contradict each other.
- **Each system answers as Chromium does there:** with a mouse and a touch screen the mouse is the primary pointer, but on a Windows tablet in use as one, and in a browser, which says it itself. macOS always has a mouse.
- **`pointer-none:` is an error:** nothing to point with counts as a mouse.
- **The larger buttons of `kit.NumberInput`** go by `pointer-coarse:`.

## Why

The width of the window said "finger" for a small window on a desktop and "mouse" for a large tablet.

## What it changes

- Platform contract v30, remote protocol 32.
- In a narrow window with a mouse the buttons of `NumberInput` are the small ones.

## What it gives up

On Windows the tablet check of Chromium also asks `powrprof.dll` for the role of the machine. Tela does not use that DLL: the rotation sensor and the slate mode decide alone.
