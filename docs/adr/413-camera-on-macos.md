# ADR-413: The camera on macOS is AVFoundation

- **Date:** 2026-12-25
- **Status:** Accepted (the owner asked for the camera on desktops). Extends ADR-372, ADR-409 and ADR-411. Written from Apple's headers and never run on a Mac.

## Decision

- **`device/avf` is an `AVCaptureSession`** with a video data output, whose pictures are converted on its queue: what comes meanwhile AVFoundation drops.
- **The pixels** are the camera's own when they are 4:2:0 or 4:2:2 of 8 bits, by the rule of ADR-409. macOS converts the others to NV12: MJPEG, the BGRA of virtual cameras, 10 bits.
- **The device stays locked until the session runs**, as in FFmpeg: a session that starts chooses a format for a device that nobody holds.
- **`Close` waits a second at most** for `stopRunning`, which runs on a goroutine. The next `Open` of that camera waits for it.
- **A camera that macOS stops** (sleep, an interruption) has three seconds to give pictures again. Then `Err` says to open it again.
- **The first camera** is the Mac's. An iPhone and the camera of a closed laptop come last, and Desk View is not listed.
- **`internal/darwin/privacy`**, a leaf package, asks for the microphone and the camera: the texts, and who macOS holds responsible, are the same.

## Why

macOS ends a program that asks without a text, and for one that a terminal started the text is the terminal's: so that is looked at first, and the error says what to do.

## What it gives up

A camera that is unplugged and comes back is not opened again by itself, as on the other systems.

ARCHITECTURE §2 gains `AVFoundation`.
