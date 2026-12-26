# ADR-434: Delta updates, and a zip folder that always has a program

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-296.

## Decision

- **`tela update manifest -patches n`** makes patches from the last `n` versions whose files are in the folder (default 0: each takes up to a minute), for the formats that update themselves. The patch kind is `tela-bsdiff-1`, of the new leaf package `internal/delta`, which only `update` and `cmd/tela` import.
- **The format:** bsdiff's steps over the bytes uncompressed, of the package's zlib or deflate streams and of those in its files (Go's debug information), deflated. What it makes is compressed again to the same bytes.
- **`update`** takes a patch that is less than half the artifact, for the installed file (AppImage) or version (zip, bundle), and downloads the whole file when anything fails. A patch's sizes are bounded, and its result is used only with the artifact's SHA-256.
- **A zip folder's program is replaced in one step:** a hard link keeps the old one, and a rename with POSIX semantics puts the new one over it.

## Why

A patch of the compressed bytes is as large as the file. For `examples/notes` (27 MB) a commit apart it is 1.5 MB, and 7.3 MB from v0.14.16 to 0.15. bsdiff needs no dependency, and applying it holds no whole file in memory. Compressing again binds a patch to the output of `compress/flate`: when another Go changes it, the hash fails and the whole file comes.

`ReplaceFileW` documents a failure that leaves the program under its backup name, and `RunOnce` starts nothing until the next login.
