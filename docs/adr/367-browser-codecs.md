# ADR-367: A browser's codecs

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (that a browser's codecs are used through WebCodecs: the owner's decision of 2026-12-23). Amends ADR-341.

## Decision

- In a browser, package `video` decodes with the browser's `VideoDecoder` (WebCodecs), whatever the app imported: VP8, VP9 and AV1, and H.264 and H.265 in MP4 and Matroska where `isConfigSupported` says so. Programs for the desktop keep VP8, VP9 and AV1 only.
- Tela's own decoders stay behind it. They play on a page that is not secure (plain http), where a browser has no `VideoDecoder`, and take over when the browser's fails. H.264 there is `ErrUnsupported`, with the reason.
- `media.Platform` is the seam and `internal/video/webcodecs` implements it. A decoder that lost its references returns `media.ErrLost`: the engine seeks to the key frame before the clock.
- The planes are copied (`copyTo`, then to Go's memory) into the same `media.Frame`, so both renderers draw them unchanged.

## Why

WebAssembly has no SIMD in Go and one thread, so Tela's decoders show 6 of 240 frames of a 1080p VP9 clip and hold the UI for seconds; the browser's show them all, for 8 to 16 ms of the page's thread each. The browser has the codecs, their licences, and often the hardware.

## Changes

`internal/video/{media,webcodecs}`, the MP4 and Matroska demuxers (H.264 and H.265 are named codecs), `video`.
