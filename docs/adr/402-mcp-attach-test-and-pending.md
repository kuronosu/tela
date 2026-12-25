# ADR-402: `tela mcp --attach` tests several windows; a parked `UseGo` is pending once

- **Date:** 2026-12-24
- **Status:** Accepted. Amends ADR-308.

## Decision

- A `UseGo` goroutine that waits in `Texture.NextFrame` is `PendingNextFrame` only, not also `PendingGo`: it posts nothing before a frame lets it go.
- Under `--attach`, `test` writes actions on another window on `app.Window(title)`, and `app.Resize` and `app.SetDarkMode` where the person's window or system changed between two actions. The tools socket's `windows` gives `dark`.
- An action that may have been done in part still ends the recording, but `test` writes what came before it. The headless server still refuses: `open` starts a new recording there.
- The socket's `semantics` gives `parts` for a text line that joins texts of several elements, and an action by text goes to the one the text starts in.

## Why

A producer looping on `NextFrame` never let a miss fail fast. The test tool refused whole sessions for one step, or for a second window that `telatest` can name.
