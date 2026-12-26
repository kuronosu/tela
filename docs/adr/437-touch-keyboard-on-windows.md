# ADR-437: The touch keyboard on Windows

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Extends ADR-410.

## Decision

- **A field that a finger or a pen focuses opens the touch keyboard** (`InputPane`), a tap in it opens it again, and it closes when the field or the window loses the focus. A mouse opens none.
- **Tela does not look for a hardware keyboard:** Windows decides in `TryShow`. Chromium looked for one until Windows 10 1803 and does the same since.
- **The app is not told what the keyboard covers**, nor does its content move. The platform contract has nothing for it, on a phone or in a browser either; a mobile backend will need it, and then Windows has it to give (`Showing`, `OccludedRect`).

## Why

On a tablet nothing could be written in an app without opening the keyboard by hand from the task bar.

## What it changes

No API and no contract: the backend knows the field from `SetTextInput` and what pressed last from its own input.
