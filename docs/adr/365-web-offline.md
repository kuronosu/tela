# ADR-365: A web app that works offline

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (extends ADR-350, ADR-355)

## Decision

- **Opt-in:** `tela build -web -offline` writes `tela-sw.js`. Without it a site has none, so nobody is stuck with an old version by surprise.
- **One cache is one build**, filled at install and never after. Hashed files come from it first, the rest from the network first. A new worker takes over at once and deletes the former caches. Calls to `_tela/` are never answered.
- **With a server**, only the program's page is kept, as `tela-offline.html`, which `web.Handler` gives as it is (no `Render`); server-made pages are for who asked.
- **Removal:** `-offline=false`, or a build into a folder that has a worker, writes one that deletes the caches and unregisters. A deleted file would leave the old worker in place.
- **`tela package -web`** zips what `tela build -web` writes: `<name>-<version>-js-wasm.zip`, or `<name>-<version>-<os>-<arch>-server.zip` for `-os` and `-arch` (default linux/amd64). `tela update manifest` skips both.

## Why

A service worker that caches as it goes mixes builds. Network first costs a request and keeps deploys immediate.

## Changes

`tela build`, `tela package`, `internal/webdist`, `web.Handler`.
