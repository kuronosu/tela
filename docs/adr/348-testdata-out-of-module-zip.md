# ADR-348: Test data stays out of the module zip

- **Date:** 2026-12-22
- **Status:** Accepted (the owner asked for it).

## Decision

A `testdata` directory of more than 100 KB has a `go.mod` of its own, and so do `docs/images` and `cmd/tela/testdata/overlay`. These modules hold no Go package, are never tagged and nobody requires them. The rest of `docs/` stays in the zip: the `AGENTS.md` of `tela new` sends agents to `docs/llms.txt` in the module cache.

A `testdata` directory with Go packages that tests import, or with files a test embeds (`internal/vk`), gets none: a module cannot embed or import by path what lies in another one.

## Why

Go puts every file of a module in its zip, `testdata` included, and leaves out directories with a `go.mod`. `go get` of v0.14.13 downloaded 113 MB, almost all of it goldens that only this repository's tests read.

## Changes

The tests read the files by path, as before. A dependent that runs Tela's own tests from the module cache (`go test all`, `go test github.com/kuronosu/tela/...`) no longer finds the goldens and those tests fail there: run them in a clone. A clone does not get smaller (ADR-349).
