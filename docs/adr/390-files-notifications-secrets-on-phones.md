# ADR-390: Files, notifications and secrets on phones

- **Date:** 2026-12-24
- **Status:** Proposed, with ADR-382. Extends ADR-353 (paths where the system has documents).

## Decision

`desktop`'s calls work on iOS and Android with no new API.

- **Opening** gives the path of a copy in a private folder, with the document's name; the next start removes it. On iOS a filter of images alone shows the photos.
- **`SaveFile`** makes the empty document first, where the user says, and then gives the app a path. On iOS it is the document's own, so an error of the write is the true one; a coordinated write after it tells the document's cloud. On Android it is a private file: at each close of a write (inotify) the document gets what it has, as in a browser. A failure of that copy is only in the log.
- **`PickFolder`, `MoveToTrash`**, and on Android `SetBadge`: `ErrUnsupported`.
- **Notifications** ask for the permission at the first one, never at the start. A refusal closes those that wait (`OnClose`), and later calls wrap `ErrUnsupported`, as on macOS; `internal/platform/internal/notes` has this for the three. A click and an action open the app.
- **Secrets** are Keychain items on iOS, readable after the first unlock, with no entitlement but the app's identifier; on Android, files outside the backups enciphered with AES-GCM by a key of AndroidKeyStore.

## Why

Exporting after the app has written cannot tell `done` where, or that the user canceled. A path into Android's documents does not exist: `/proc/self/fd` loses the name, and the system refuses to open many of them.

## Changes

Android's manifest asks for `POST_NOTIFICATIONS`. `internal/platform/internal/userfiles` has what the web and the phones share.
