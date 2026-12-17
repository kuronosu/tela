# ADR-340: The media session

- **Date:** 2026-12-16
- **Status:** Accepted. Platform contract v20, remote protocol 22; what ADR-338's `audio.UseMediaSession` stands on.

## Decision

- `Desktop.SetMediaSession(*MediaSession) error`: the metadata, the artwork (PNG or JPEG bytes), the state, the duration, the position with its time and rate, and the actions the app handles; nil ends it. One per app. Backends send only what changed, and the OS counts the position on: nothing runs per tick.
- `MediaSessionEvent`, app-scoped: what the user asked for. The app does it and sets the session again.
- The package turns requests into events (`Event`, `SeekBy`, `SeekTo`), so an app sees the same ones on every OS.
- **Linux:** an MPRIS 2 player. **Windows:** the SystemMediaTransportControls of a hidden window of the backend's, not of an app window. **macOS:** `MPNowPlayingInfoCenter` and `MPRemoteCommandCenter`. Elsewhere `ErrUnsupported`.
- Under `tela dev` the host holds the session across reloads.

## Why

The web's Media Session has the names people know, and the three systems have its parts. Chromium and Firefox use a hidden window on Windows too: the session outlives the app's windows, as music does.

## Changes

ARCHITECTURE §15. `internal/platform` (contract, backends, `remote`), `telatest` (`App.MediaSession`, `SendMediaAction`, `SeekMedia`). MediaPlayer.framework on macOS, opened at the first session. No code of it is linked into an app that never sets one.
