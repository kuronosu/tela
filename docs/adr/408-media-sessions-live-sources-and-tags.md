# ADR-408: Media sessions for videos, live sources and tags in encoders

- **Date:** 2026-12-25
- **Status:** Accepted (the owner lets the main session design the API of the open limitations). Amends ADR-340 and ADR-344; extends ADR-339.

## Decision

- **The player is an argument:** `audio.UseMediaSession(player, audio.MediaSession{...})` and `video.UseMediaSession(player, video.MediaSession{...})`. `MediaSession` loses its `Player` field, and `video.MediaSession` is an alias of `audio.MediaSession`. An app has one session, for sounds and videos: that of the player started last.
- **Shuffle and repeat:** `Shuffle` and `OnShuffle`, `Repeat` and `OnRepeat` in `MediaSession`, with `audio.RepeatMode` (`RepeatOff`, `RepeatOne`, `RepeatAll`). They tell and ask: the order is the app's. Platform contract v28, remote protocol 30: MPRIS, SMTC and MPRemoteCommandCenter have them, the web does not.
- **`audio.Live` and `video.Live`:** a source like `Stream` for what goes on without the player. `Pause` ends the connection and `Play` opens another, from time 0. `Stream` stays as it was.
- **`audio.WithTags`:** an `EncoderOption` that writes `Tags` in FLAC and WAV; a WAV has no place for the cover.

## Why

- An interface for both players would look open and take only two types. A second struct for videos would repeat every field, and an app that plays both could not build its session once.
- A player cannot tell a radio from a long song, so the source says it. Turning the source off and on lost the media session and the tags.

## Changes

`audio`, `video`, `internal/audio/{link,wav,flac}`, `internal/platform` and its backends, `telatest` (`SetMediaShuffle`, `SetMediaRepeat`). `tela lint -fix` rewrites the old call (`media-session-player`).
