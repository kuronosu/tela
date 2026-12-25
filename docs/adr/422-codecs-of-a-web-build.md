# ADR-422: Tela's video decoders in a web build

- **Date:** 2026-12-25
- **Status:** Accepted: the owner's decision. Amends ADR-367.

## Decision

- A program for a browser does not have Tela's decoders of VP8, VP9 and AV1, though the app imports `video/codecs`: the browser's play. Other systems do not change.
- The build tag `telacodecs` puts them in, behind the browser's as before: `tela build -web -codecs`, and `-codecs` in `tela package`, `run` and `dev`. It is for the page's program, not for its server.
- An error of a video that then has no decoder says why the browser has none and names `tela build -web -codecs`.
- When a browser's decoder fails with none of Tela's behind it, one in software is tried, as for H.264.

## Why

The browser has them on https and on localhost, which is where nearly every app is. Tela's add 3.2 MB to `examples/player` (30.9 to 34.1): 0.8 MB with gzip, 0.5 with brotli (6.05 to 6.54), and they do not reach 1080p in WebAssembly.

## Changes

`video/{vp8,vp9,av1}`, `internal/video/{media,webcodecs}`, `cmd/tela`.
