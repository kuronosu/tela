# ADR-375: What browsers have, on desktops

- **Date:** 2026-12-24
- **Status:** Proposed, the owner reviews. Extends ADR-370 and ADR-371. Linux's part: Windows and macOS follow.

## Decision

On Linux, Wayland and X11 alike:

- **Screen on:** the portal's Inhibit (idle and suspend, else idle alone), else `org.freedesktop.ScreenSaver`, else Wayland's idle inhibitors, which sway leaves as the only way and which count while a window is seen. `KeepAwake` does not wait: a refusal that comes later is told then.
- **Network:** the portal's NetworkMonitor, else NetworkManager, else always online. True until the first answer.
- **Badge:** `com.canonical.Unity.LauncherEntry`. Nobody answers it, so nil does not mean seen.
- **Unsaved changes:** the portal holds a logout, which GNOME does. Others refuse, and the app is not told.
- **Share:** Linux has no sheet: `ErrUnsupported`.

`tela dev` carries them and the location (remote protocol 23). What a build holds ends with it.

## Why

One API on every system, and an app that asks for none has no connection, goroutine or code of them.

## Changes

`internal/platform/internal/freedesktop`, `wayland/idle.go`, `remote/optional.go`. No public API.
