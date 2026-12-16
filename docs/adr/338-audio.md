# ADR-338: Audio

- **Date:** 2026-12-16
- **Status:** Accepted (the package, the codecs, the dependency and the sound servers: the owner's decisions). Amends §2, §5.

## Decision

A public package **`audio`**, above `desktop` and below `update`; nothing below it imports it, so an app without sound does not pay for it.

- **Playing:** `audio.UsePlayer(src, opts...)` with HTMLMediaElement's names. The position is a `tela.Value`, so a tick paints and builds nothing. Sources as `h.Img`'s, and a stream read once (network radio).
- **Samples:** `audio.OpenOutput(opts, func([]float32))` for mixers, synthesizers and engines, `audio.OpenInput` for capture; devices are listed, chosen, and followed when the default one changes.
- **Codecs:** WAV and FLAC (read and write) written from their specifications, MP3 ported from minimp3 (CC0), Vorbis from jfreymuth/vorbis (MIT), Opus by **`github.com/pion/opus`** (MIT, no dependencies at run time; added to §2; its types stay out of Tela's API; it passes the 12 vectors of RFC 8251). No AAC: its patents.
- **Devices** (`internal/audio/device`), one driver per system: the PulseAudio protocol written by hand over its socket (PipeWire serves it), WASAPI, CoreAudio. Each player is a stream of its own: the system mixes and resamples, Tela does neither.
- **Now playing:** `audio.UseMediaSession`, the web's Media Session, over a new platform contract (MPRIS, SMTC, `MPNowPlayingInfoCenter`).
- **Tests:** `telatest` plays on a fake device that its clock moves.

Under `tela dev` the child opens the devices itself; only the media session goes through the host.

Not covered: video, ALSA without a server and PipeWire's own protocol (until something needs them), pitch-preserving rates, effects.

## Why

The sound servers mix and convert formats anyway, and one stream per player puts each in the system's mixer. HTML's names are what an agent writes.

## Latency

Measured per backend at the end of the phase: see the package's documentation.

## Changes

ARCHITECTURE §2, §5. `internal/audio/{pcm,device}` and the codecs' packages.
