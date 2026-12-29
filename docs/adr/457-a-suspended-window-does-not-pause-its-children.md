# ADR-457: A suspended window does not pause its children

- **Date:** 2026-12-28
- **Status:** Accepted by the owner. Amends ADR-233.

## Decision

A window gets no frames when the app hid it, when it is suspended itself, or when it or a window it belongs to is minimized. A suspended parent no longer counts (`winView.paused`, `internal/core/paused.go`). A backend reports `platform.WindowState.Suspended` on each window that it holds for.

## Why

ADR-233 paused on `Suspended` "as on `Minimized`", which a child takes from its parent because Windows and X11 window managers hide it with its owner (ADR-185). xdg-shell suspends each toplevel by itself: with the main window on a hidden workspace and its child on the one shown, the compositor gave the child frames while core took it for paused. Its textures stayed on their last frame, or empty when new, its canvases stopped asking for frames, and the queries of package `web` in it stopped refreshing.

A child that is out of sight too is suspended by its own state. In a browser every window of the tab is.
