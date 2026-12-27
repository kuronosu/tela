# ADR-398: The system's codecs on phones

- **Date:** 2026-12-24
- **Status:** Proposed (that phones play what the system decodes: the owner's decision of 2026-12-24). Extends ADR-367, ADR-369 and ADR-393.

## Decision

- On iOS and Android `video` plays H.264 and HEVC, and `video` and `audio` play AAC, with the system's decoders, as in a browser. VP8, VP9 and AV1 play with the system's too, as everywhere (ADR-422); Tela's are there only with `-codecs` or the import.
- **iOS:** `videotoolbox` (a `VTDecompressionSession`; Tela puts the frames in order, by the depth of the SPS) and `audiotoolbox` (`AudioConverter`). They are those of macOS (ADR-415). VP9 and AV1 need the chip's decoder (before iOS 26.2 the system cannot say whether it has one), and there is no VP8.
- **Android:** `mediacodec` (`AMediaCodec`, buffer mode). A codec is taken for the chip's by its name, as ExoPlayer did: the NDK tells it only from API 36. Every codec falls back to the system's software decoder.
- **Signals:** a signal of Go's (`SIGURG`) that interrupts the `AudioConverter` breaks it for good, so its calls hold the signals of their thread (`darwin.WithoutSignals`). A packet at which a system fails goes once more to another decoder, after the one before it.
- The planes are copied. A layout that is not understood is an error, not a guess.
- **Lost decoders:** one that the system took is `ErrLost`, and the player asks again with a wait that grows to a second. The second failure at one place, with no frame further on, ends the tries.

## Why

They are the formats of a phone's own videos, and the phone has the decoders and their licences.

## Changes

`internal/video/{nal,videotoolbox,audiotoolbox,mediacodec}`, `planes.Raw`, `codec.Losses`, `aac.SetSystem`, and `libmediandk.so` in Android's link. No public API.
