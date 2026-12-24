# ADR-369: AAC in a browser

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (that AAC plays with the browser's decoder: the owner's decision of 2026-12-23). Extends ADR-366 and ADR-367, amends ADR-338.

## Decision

- In a browser AAC plays with the browser's decoder: the sound of a video in MP4 or Matroska, and `.m4a` and `.aac` (ADTS) files in package `audio`. The other formats keep Tela's decoders there. A desktop program still answers `ErrUnsupported`.
- **Secure page:** WebCodecs' `AudioDecoder`, packet by packet, 8 queued at most, with the `AudioSpecificConfig` as `description`. The first packets are decoded when the file opens, to learn the real rate and channels. A damaged packet is silence.
- **Without `AudioDecoder`** (plain http, Safari before 26): `decodeAudioData` decodes an audio file whole, at its own rate, up to 256 MB of samples (11 minutes in stereo at 48 kHz); longer ones and streams say why not. A video plays without its sound.
- The demuxer's times place the samples, so the encoder's delay that an edit list tells is dropped.

## Why

AAC is the sound of most `.mp4` files, and the browser has the decoder and its licence.

## Changes

`internal/video/aac`, which `audio` (in a browser only) and `video` import: it is with the containers because it reads theirs. `media.AAC`, the MP4 and Matroska demuxers, and a seek to the start of a file, which gives the packets before it too.
