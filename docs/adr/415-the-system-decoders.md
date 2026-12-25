# ADR-415: H.264, HEVC and AAC with the system's decoders

- **Date:** 2026-12-25
- **Status:** Accepted (that the desktop uses the system's decoders: the owner's decision); how, proposed, the owner reviews. Amends ADR-338 and ADR-341, extends ADR-367 and ADR-369.

## Decision

- A desktop program plays H.264, HEVC and AAC where the system decodes them, with no import and no API of its own. Tela still ships no decoder of them. VP8, VP9 and AV1 stay Tela's, which are the same everywhere.
- **Windows:** the synchronous transforms of Media Foundation, on the processor: H.264 of 8 bits, HEVC of 8 and 10 with Microsoft's "HEVC Video Extensions", AAC and HE-AAC up to 5.1. **macOS:** VideoToolbox (H.264, HEVC, of 8 and 10 bits, on the GPU where there is one, copied back) and AudioToolbox, never run on a Mac. **Linux:** the `ffmpeg` program (ADR-416).
- What is missing is `ErrUnsupported`, with what to install: the extension, or the Media Feature Pack of an N edition.
- A driver only decodes: `internal/video/sysdec` has the parameter sets, the order, the times, the crop and the failures, `internal/video/aac` the samples' times. `video` and `audio` give the drivers in a file per system. `sysdectest` and `aactest` test all of them with the same clips.

## Why

Most `.mp4` files are H.264 with AAC, and the system has the decoder and its licence. On the GPU the pictures would have to come back to memory for Tela's textures.

## Changes

`internal/video/{nal,sysdec,mediafoundation,videotoolbox,audiotoolbox}`, `internal/mfapi`; `media.Packet.Place`, the time of a frame that is not shown.
