# ADR-421: Audio in a browser through an AudioWorklet

- **Date:** 2026-12-25
- **Status:** Accepted: the owner asked for it. Amends ADR-366.

## Decision

- **Where:** a secure page whose browser has worklets and loads the script. Without any of it, while it loads (the first sound does not wait) and after an error of the processor, the nodes of ADR-366 play. The switch is between two blocks, on the same frames, and is not heard; only an error costs some 30 ms of silence.
- **The script** is `tela.<hash>.js`, beside programs that link the driver; `script-src 'self'` allows it. The page names it in `telaWorklet`.
- **The clock, the cuts and the amounts ahead stay:** Go still fills the samples on the page's thread. Blocks go by `postMessage`, and their buffers come back.
- **Its own clock:** Chromium's `currentFrame` sometimes stands still for a call.

## Why

Chromium, nodes → worklet:

| | |
|---|---|
| Volume change done | 60 → 10 ms |
| Cut (pause, seek), new sound | 21 and 19 ms, both |
| Page blocked 100 or 400 ms, player | no gap, both |
| The same, `Output` at 80 ms | 1 and 4 underruns of 6, both; a jump of the whole amplitude → none |
| Page's thread per second of sound | 7 to 12 → 5 to 7 ms (player), 21 to 32 → 14 to 18 (`Output`) |
| Microphone: latency; blocked 400 ms, 6 times | 171 → 31 ms; 6 → 0 losses |

## Changes

`internal/audio/device/webaudio`, `internal/webdist`. +33 KB of program (16 compressed) and 2 KB of script with sound; nothing without.
