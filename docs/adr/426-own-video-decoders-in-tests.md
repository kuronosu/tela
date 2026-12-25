# ADR-426: Tests decode videos with Tela's decoders

- **Date:** 2026-12-25
- **Status:** Accepted: the owner approved it. Amends ADR-422.

## Decision

An app mounted by `telatest`, and so by the headless captures of the CLI, decodes VP8, VP9 and AV1 with Tela's decoders if the program has them (`video/codecs`), and with the platform's if not. A window is as ADR-422 says.

## Why

What a test sees must not depend on the computer. On the virtual Macs of GitHub, where many projects run their CI, macOS takes 2 seconds to end a session of VP9, in which every other one fails, so tests with two videos failed there.

## Changes

`internal/video/media` (`OwnFirst`), `telatest`.
