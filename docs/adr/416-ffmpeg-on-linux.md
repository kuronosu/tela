# ADR-416: H.264, HEVC and AAC on Linux with the ffmpeg program

- **Date:** 2026-12-25
- **Status:** Proposed, the owner reviews (that the desktop uses the decoders of the system is ADR-415's). Amends ADR-338, ADR-341 and ADR-415.

## Decision

- **`internal/video/ffmpeg`** runs the `ffmpeg` of the PATH, 4.4 or later, one process for each track that plays. Packets go in as Matroska and pictures or samples come out as NUT, each with its time, so what is lost or damaged moves no other picture. The arguments are fixed: `-protocol_whitelist pipe`, no file, no network, no shell.
- **The process** starts with the first packet and goes on after a seek. It waits, without the processor, while the player is paused, and ends when its pipe closes, also if the app dies.
- **Four threads**: each one more keeps a picture, and past four FFmpeg gives other pictures after damage and a change of size.
- **Without it**, or without its decoder, `ErrUnsupported` says what to install.

## Why

It keeps the program static, on musl too, with no struct layouts of a library, a crash of the decoder apart, and no decoder of ours to license. It costs a start (0.1 s) and a copy of each picture.

Discarded:
- **VA-API:** a C library with a driver for each GPU, which Fedora builds without H.264 and HEVC.
- **Vulkan Video:** not every GPU has it, it has no AAC, and Tela would parse the streams.
- **GStreamer:** a C library, whose plugins for these codecs may be missing too.
- **libavcodec through purego:** the program would be dynamic, and its structs change with each version.

## Changes

`aac.Params.CoreRate`, `nal.Closed`.
