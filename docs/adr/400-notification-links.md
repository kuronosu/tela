# ADR-400: A notification has a link

- **Date:** 2026-12-24
- **Status:** Accepted, the owner approved the API. Extends ADR-297.

## Decision

- **`Open`**, a link such as `notes:open?id=3`, in `desktop.Notification` and `NotificationAction`, and the launch source **`LaunchNotification`**. While the process that showed the notification runs, its `OnClick` runs. Without an `OnClick`, or after that process ended, the link arrives in `desktop.UseLaunch`, with `AtStart` when the click started the app.
- **An action without a link does not use the notification's**: they do different things.
- **Contract v25** (remote protocol 26): `Notification.Open`, `NotificationAction.Open`, `LaunchNotification`. Win32 keeps the link in the toast's arguments, macOS in the `userInfo`.
- **The link is input from outside**, checked by one function when it goes out and when it comes back: a scheme that is not `file:`, 512 bytes, UTF-8, no control characters. It never passes through a command line.
- **On Linux and on the web it works only in the process**, or page, that showed the notification.

## Why

A callback dies with its process. A link is what an app already handles in `UseLaunch`.

## What it leaves out

The Linux portal can start an app (`org.freedesktop.Application`), but needs a D-Bus service file in every package and never says that a notification closed, so `OnClose` would be lost.
