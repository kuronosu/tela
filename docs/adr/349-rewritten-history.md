# ADR-349: Light history, the old tags outside `refs/tags`

- **Date:** 2026-12-22
- **Status:** Accepted (the owner chose it).

## Decision

`main` is replaced by the same commits without the PNGs that are no longer at the tip. The original `main` and every original tag move to `refs/archive/main` and `refs/archive/tags/*` of the same repository, which `git clone` does not download. The tags up to v0.14.15 and the `phase-*` branches are removed from `origin`; releases go on from v0.14.16. A published version is never tagged again.

## Why

A clone with the original history and tags weighs 488 MiB, and 117 MiB this way. The rewritten tags could not be published under the old names: the checksum of a version covers its `testdata`, so `GOPROXY=direct` answered `checksum mismatch`, `SECURITY ERROR`. Keeping the original tags keeps over 300 MB in every clone.

## Changes

- `go get` of v0.1.0 to v0.14.13 (and `icons/lucide` v1.61.0) works through `proxy.golang.org`, which had all 52 zips on this date; with `GOPROXY=direct` it answers `unknown revision`. v0.14.14 and v0.14.15 were never published: v0.14.16 carries their changes.
- To get an old version: `git fetch origin refs/archive/tags/v0.14.13:refs/tags/v0.14.13`. Everything: `git fetch origin 'refs/archive/*:refs/archive/*'`.
- Commit hashes cited in documents and comments before this ADR are of the original history, in `refs/archive/main`. The changelog's links compare those hashes.
