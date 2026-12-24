# ADR-363: What package web lacked

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews. Extends ADR-351 and ADR-355.

## Decision

- **Cookies of a desktop client** are kept between runs in `desktop.DataDir`, mode 0600, one file per server origin, sent to that origin only; expiry and deletion as told. Cookies without an expiry are not written: the server says they end with the program. Not encrypted, and not in `desktop.Secrets`, which some systems lack. `web.CookiesInMemory()` opts out; a test binary without `TELA_DESKTOP_DIR` never writes.
- **`Sessions.SignedIn(ctx, v)`** is a context whose calls in process are signed in.
- **`web.ParseFlags()`** parses `flag.CommandLine` with `-addr` and `-site` beside the app's flags and reports whether the run serves. A window warns (dev) of arguments nothing reads.
- **`web.OnSettled`** (TanStack's name) runs even when the component is gone; the callback of `Mutate` still does not.

## Why

Each was found writing the first app with a server.

## Changes

`web` imports `desktop`. `tela build -web` lists the pages that need the program for apps with a server too.
