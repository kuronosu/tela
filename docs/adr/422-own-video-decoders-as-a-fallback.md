# ADR-422: Tela's video decoders are a fallback that a build asks for

- **Date:** 2026-12-25
- **Status:** Accepted: the owner's decision. Amends ADR-341, ADR-367, ADR-415 and ADR-416.

## Decision

- `video` plays with the platform's decoders first, VP8, VP9 and AV1 too, with nothing imported. A program has none of Tela's by default.
- `-codecs` of `tela build`, `run`, `dev` and `package` puts the three behind the platform's, on every system, with no change in the app (the build tag `telacodecs`). The server of a web app goes without.
- On a desktop the import of `video/codecs` (or `vp8`, `vp9`, `av1`) does the same. A program for a browser has them only with the tag.
- Without a decoder the error has the platform's reason, such as what to install, and how to add Tela's.
- A browser's decoder that fails with none of Tela's behind it is followed by one in software, as for H.264.

## Why

Browsers have these codecs, and so do Linux with `ffmpeg` and most PCs with Windows. Tela's add 2.3 MB to a desktop program and 0.5 to 0.8 MB, compressed, to a web one, where they do not reach 1080p. An app that must play them anywhere asks for them.

## Changes

`video` (imports `video/codecs` under the tag), `video/{vp8,vp9,av1}`, `internal/video/{media,webcodecs}`, `cmd/tela`.
