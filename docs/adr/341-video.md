# ADR-341: Video

- **Date:** 2026-12-19
- **Status:** Accepted (the codecs, the dependencies and the scope: the owner's decisions of 2026-12-19; the package's shape: proposed, the owner reviews). Amends §2, §5; amends ADR-315's "NV12 goes to Audio and video".

## Decision

A public package **`video`**, above `audio` and below `update`; nothing below it imports it, so an app without video does not pay for it.

- **Codecs: VP8, VP9 and AV1.** They are royalty-free. No H.264 and no AAC (their patents; ADR-338): a `.mp4` of H.264 and AAC says so (`ErrUnsupported`) and does not play.
- **Decoders:** `github.com/gen2brain/vpx` (VP8 and VP9, a port of libvpx, BSD-3-Clause) and `github.com/gen2brain/gav1d` (AV1, a port of dav1d, BSD-2-Clause), both added to §2. They are young (2026) and from one author, so each version is pinned and checked against the codecs' official test vectors (fetched to a cache; the test skips without them, as Opus's). Their Go assembly (amd64, arm64, riscv64) is Go's own toolchain, not cgo; `-tags noasm` gives pure Go. Their types stay out of Tela's API.
- **Each codec behind its own import**: `video/vp8`, `video/vp9` and `video/av1` register their decoder (as `image/png` does), `video/codecs` imports the three. A source whose codec is not registered fails with the import to add. An app links only what it imports.
- **Containers** (`internal/video/…`, written for Tela): WebM and Matroska, MP4 (ISO BMFF) and IVF, with the Opus and Vorbis tracks that `internal/audio` decodes; durations, tracks, tags, an index of key frames for exact seeks.
- **Player:** `video.UsePlayer(src, opts...)` follows HTML's video element as `audio.UsePlayer` follows its audio element (same names, same `tela.Value` fields, plus `VideoWidth` and `VideoHeight`), and its frames are shown by `h.Texture`. The sound goes through `audio.OpenOutput` and **its clock is the master**: a frame is shown when `Output.Time()` reaches its time, a late one is dropped, a video with no sound follows the frame clock. One goroutine decodes a few frames ahead and ends when the player is paused: nothing runs while it is paused.
- **Pixels:** the decoders give YUV planes. Textures take them as they are (4:2:0, 4:2:2, 4:4:4; 8 to 12 bits; BT.601, BT.709 and BT.2020, limited or full range) and convert to RGB in the GPU's shader and in the CPU copy, so a frame costs no conversion pass of its own. Its API is the next ADR, written with that task.
- **`kit.Video`:** the controls over a player: play and pause, a seek bar, the volume, fullscreen.
  `kit.Video.Player` is an interface, `kit.VideoPlayer`, which `*video.Player` satisfies; the player's `tela.Value` fields cross as `Player.State()`, whose type is an alias of one unnamed struct that `kit.VideoState` and `video.State` both declare (the same type, with no import between the packages). So `kit` does not import `video`, and an app that shows no video does not link the audio and video decoders (`pion/opus`, 78 KB) nor list them in its `go.mod`.
- **telatest:** the app's video clock moves with the test's, as the sound's does (ADR-339).

Not covered: H.264, AAC, hardware decoders (the decoders have an `Accelerator` hook, which a later phase can use), captions, adaptive streaming (HLS, DASH), DRM, HDR tone mapping, 3D.

## Why

Pure-Go ports of the reference decoders of the three codecs exist now, and the codecs are the ones the web uses without a licence. Writing them is months of work each; porting them into `internal/` would add tens of thousands of lines to maintain. The audio's output clock is the one thing a viewer notices when it is wrong.

## Changes

ARCHITECTURE §2, §5, §13. `video`, `internal/video/…`, `kit.Video`. Measured at the phase's end and written in the package's documentation: the speed of each decoder at 1080p with and without `noasm`, and what each adds to a binary.
