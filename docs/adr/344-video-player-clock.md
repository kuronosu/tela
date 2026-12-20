# ADR-344: The video player's clock

- **Date:** 2026-12-19
- **Status:** Accepted (written by the main session from the player's implementation; the owner reviews). Details ADR-341's player.

## Decision

- **The sound is the master clock.** A frame is submitted to the texture 16 ms before the speaker plays its time (one 60 Hz interval: the window's next frame and the compositor's vsync; the output's latency is already in the clock), and a late frame is dropped, never the only one before the clock. A muted video plays its sound at volume 0 on the same clock; a video with no sound track, or no device, uses a null output whose clock is the computer's (a dev warning for the missing device).
- **Decoding** is one worker goroutine that stays up to 200 ms of frames (8 at most, about 25 MB at 1080p) ahead of the clock, and a timer shows frames that come due while it decodes. A paused player shows the frame of its place and ends: no goroutine, no timer.
- **Seeking** is exact: from the key frame before the time, decoding forward; the frame that covers the time is shown, also while paused, and the sound waits for it (1 s at most). A loop decodes the next round's first frames before the end, so it has no gap.
- **Sources.** `video.Source` wraps `audio.Source` and does not alias it, so a sound-only source is not taken for a video; the opening code is shared. A seekable file is read twice (the sound's decoder and the demuxer); a `Stream` is read once, the sound's decoder passes the video packets on, and it neither seeks nor loops (an MP4 whose index is at the end: `ErrNotSeekable`).
- **Glue:** `internal/audio/link` (what `audio` gives `video`), `core.Owner.Warn`, `device.Pacer` and a null output, timers on the fake devices that fire when `telatest` advances the clock.

Not covered: a media session for a video (`audio.UseMediaSession` takes an `*audio.Player`), playback rate, captions.

## Why

The ear notices a sound that stutters, the eye hardly a frame that is dropped. Decoding ahead is what kept a heavy clip's key frames (90 to 120 ms on one core) from dropping frames: with the GPU backend, 299 or 300 of 300 shown on two or more cores.

## Changes

`video`, `internal/audio/{link,device}`, `internal/core/owner.go`, `telatest` (`PendingVideo`). Measured: the doc comment of `video`.
