# ADR-370: What browsers have beside a desktop's services

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (extends ADR-178, ADR-350)

## Decision

- **`tela.UseUnsavedChanges(unsaved bool)`** is new. A browser wants the answer at once when a tab closes, and a `UseCloseRequest` handler gives it by running, which opens the app's dialog. The page listens to `beforeunload` only while it is true (it costs the back/forward cache). `tela dev`'s reloads and `mailto:` links do not ask.
- **The browser is asked to keep the app's files** (`storage.persist`) once a page, when the app writes one within a user's action. A cache, a log and the state folder do not count.
- **`desktop.Share`, `UseKeepAwake`, `UseOnline`, `SetBadge`.** A cancelled share is `false, nil`. `package video` keeps the screen on while a video plays, unless it is muted and loops. `web.UseQuery` asks again when the network returns.
- **Each is an optional interface of the platform** (`ShareDesktop`, `AwakeDesktop`, `NetworkDesktop`, `BadgeDesktop`, `UnsavedWindow`; contract v22). A backend without it is `ErrUnsupported`, or online. What each system has is in their comments.

## Why

Optional interfaces let one backend get one service at a time, and the linker drops what an app does not use.

## Changes

`tela`, `desktop`, `telatest`, `video`, `web`, `internal/platform`. The desktop backends, and the remote protocol of `tela dev`, are a later task.
