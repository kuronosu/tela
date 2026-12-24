# ADR-371: The device's location

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews

## Decision

- **In package `desktop`**, beside the secrets and the clipboard: `CurrentLocation(ctx, accuracy)` asks once and blocks, as `Secret` does; `UseLocation(on, accuracy)` follows while it is on and mounted. No new package: the linker drops the code of an app that calls neither, since only they reach it.
- **`on` is a parameter**, so that the question to the user follows an action and not a mount.
- **Unknown is not zero:** `HasAltitude`, `HasHeading`, `HasSpeed`, as `MediaSession.HasVolume`; a `Location` stays comparable.
- **Errors:** `ErrLocationDenied`, `ErrLocationInsecure`, `ErrLocationUnavailable`, `ErrUnsupported`, and the context's.
- **`platform.Locator`** is an optional interface of a `Desktop`, with one method that follows the position; once is the first answer. A backend without it is `ErrUnsupported`.
- **Browser:** `watchPosition`, for one position too, because `getCurrentPosition` cannot be ended.
- **Linux:** the Location portal, with a D-Bus connection for each request, whose end is the session's. The portal lets an app outside a sandbox know without asking the user; the docs say so.
- **Privacy:** approximate is the zero value; no error or log has a position, and the hook keeps it out of what `tela dev` saves across a reload.

## Why

Maps, deliveries and field work need it, and a browser gives it to any page over https.

## Changes

`desktop`, `internal/platform`, `internal/platform/{web,headless,x11,internal/freedesktop}`, `telatest` (`SetLocation`, `FailLocation`, `LocationRequests`). Not on Windows (WinRT's `Geolocator`) nor macOS (CoreLocation), nor under `tela dev` on Linux (the remote protocol does not carry it).
