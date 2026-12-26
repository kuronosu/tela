# ADR-432: Notifications that outlive the process on Linux

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-400 and ADR-217.

## Decision

- **A notification with a link goes to `org.freedesktop.portal.Notification`** when D-Bus can start the app and the portal knows its ID; its clicks are `ActivateAction` calls to the app's bus name. Any other goes to `org.freedesktop.Notifications`, as before.
- **One with an `OnClose` stays there too** and ends with the process: the portal never tells that a notification closed. Contract v32 (`Notification.WantClosed`, remote protocol 34).
- **A D-Bus service file** in the deb and the flatpak, and from `desktop.RegisterApp`. An app that has one takes its bus name at start (0.6 ms), single instance or not.
- **No `DBusActivatable=true`** in the desktop entry.

## Why

GNOME drops a sender's notifications when it leaves the bus. The desktops call the bus name without looking at `DBusActivatable`; with it, launchers would call the running app instead of `Exec`: no second window of an app that is not a single instance, no command line, no tasks.

## What it leaves out

Portals before 1.19 outside a sandbox: they guess the app's ID, and a wrong guess loses every click.
