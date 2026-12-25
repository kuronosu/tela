# ADR-366: Audio in a browser

- **Date:** 2026-12-23
- **Status:** Accepted by the owner, with an `AudioWorklet` where there is one (ADR-421). Extends ADR-338 with a fourth driver, `internal/audio/device/webaudio`.

## Decision

- **Playing:** short `AudioBufferSourceNode`s that start one where the other ends, on whole frames of the `AudioContext`'s clock. The end of one asks for the next. A context for each rate, which the browser converts.
- **Ahead:** a player gives 500 ms, which a pause, a seek or a cut takes back; `OpenOutput` gives 80 ms, or its `Latency`, and more after each time the page was late.
- **Volume:** `device.Gainer`, an output with a volume of its own, so that a change is not heard half a second late.
- **Waiting:** a browser lets a page sound after the user did something in it. A stream that starts before waits, with its clock still, for the next press, tap or key.
- **Capture:** `getUserMedia` and a `ScriptProcessorNode`; `device.ErrInsecure` on a page without https.
- **Now playing:** `SetMediaSession` over `navigator.mediaSession` (extends ADR-340), with an `<audio>` element that plays silence while the app plays: Chromium gives its controls and the media keys to a page only for such an element.

## Why

Go shares the page's thread with the app's frames, so the samples must be there before a long one. An `AudioWorklet` exists on secure pages only and needs a script the Content-Security-Policy allows; the nodes need neither. The events of the sound are not slowed in a hidden tab, as timers are.

## Changes

`internal/audio/device/{webaudio,auto}`, `device.Gainer`, `audio`'s engine, `internal/platform/web`. The output is always the browser's default one, and a move to another device is not told.
