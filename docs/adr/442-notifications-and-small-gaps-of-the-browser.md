# ADR-442: Notifications of a page that closed, and small gaps of the browser

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-400 and ADR-353.

## Decision

- **Notifications.** A site with a service worker (`tela build -web -offline`) shows them from the worker, so a click outlives the page: it goes to the page that showed it, or its `Open` to another page of the app, or to one that the worker opens (`LaunchNotification`, `AtStart` for that one). They have their actions there. Closing by the user is reported while the page lives; a program that quits leaves them, as a desktop does. No worker of its own for other sites nor for `tela dev -web`: they stay as before.
- **Files.** A tab that reads an older version of a file than the one it holds writes its own again: another, which waited its turn, wrote over it. A tab that nobody sees waits its turn for a large file only while the former write of it is on its way.

- **Outputs.** Where `AudioContext` has `setSinkId`, the outputs that `enumerateDevices` names are devices, with a context for each. Once the browser answered, another ID is `ErrNoDevice`; before, it is tried, and the stream fails if the browser refuses it. No `selectAudioOutput`: it gives an ID to `<audio>` elements, which Tela does not play with, and needs a gesture, which the API has no call for.

## Why

IndexedDB writes nothing on a condition, and a read before each write loses the write of a page that ends in between.

Only a worker gets a click once a page is gone. Adding one to every site would bring the caching risks that `-offline` was made opt-in for (ADR-365).

## Changes

`internal/webdist` (files.js, whose stripping drops more; sw.js, and notify.js in the pages of an offline site), `internal/platform/web`, `internal/audio/device/webaudio`, and `desktop.UseLaunch` asks the page for what the worker kept.
