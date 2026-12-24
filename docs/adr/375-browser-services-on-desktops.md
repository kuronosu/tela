# ADR-375: What browsers have, on desktops

- **Date:** 2026-12-24
- **Status:** Proposed, the owner reviews. Extends ADR-370 and ADR-371.

## Decision

Every desktop has them, by its own way:

- **Screen on:** on Linux the portal's Inhibit (idle and suspend, else idle alone), else `org.freedesktop.ScreenSaver`, else Wayland's idle inhibitors, which sway leaves as the only way and which count while a window is seen. `KeepAwake` does not wait: a refusal that comes later is told then. A power request on Windows, a power assertion on macOS.
- **Network:** whether a route leads out. The portal's NetworkMonitor, else NetworkManager (true until the first answer); the IP Helper API's routes; SystemConfiguration's reachability.
- **Badge:** `com.canonical.Unity.LauncherEntry`. Nobody answers it, so nil does not mean seen. The task bar button's overlay; the Dock's label.
- **Unsaved changes:** the portal holds a logout, which GNOME does; others refuse, and the app is not told. Windows holds the end of the session with the reason. macOS marks the window: a logout asks the app already.
- **Share:** Windows' `DataTransferManager`, without files yet; macOS' `NSSharingServicePicker`; Linux has no sheet: `ErrUnsupported`.
- **Location:** Windows' `Geolocator`; Core Location, only with `Services.Location`.

`tela dev` carries them and the location (remote protocol 23). What a build holds ends with it.

## Why

One API on every system, and an app that asks for none has no connection, goroutine or code of them.

## Changes

`internal/platform/internal/freedesktop`, `wayland/idle.go`, `win32`, `cocoa`, `remote/optional.go`. No public API.
