# ADR-442: Notifications of a page that closed, and small gaps of the browser

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-400 and ADR-353.

## Decision

- **Notifications.** A site with a service worker (`tela build -web -offline`) shows them from the worker, so a click outlives the page: it goes to the page that showed it, or its `Open` to another page of the app, or to one that the worker opens (`LaunchNotification`, `AtStart` for that one). They have their actions there. Closing by the user is reported while the page lives; a program that quits leaves them, as a desktop does. No worker of its own for other sites nor for `tela dev -web`: they stay as before.

## Why

Only a worker gets a click once a page is gone. Adding one to every site would bring the caching risks that `-offline` was made opt-in for (ADR-365).

## Changes

`internal/webdist` (sw.js, and notify.js in the pages of an offline site), `internal/platform/web`, and `desktop.UseLaunch` asks the page for what the worker kept.
