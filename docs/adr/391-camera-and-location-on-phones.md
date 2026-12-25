# ADR-391: The camera and the location on phones

- **Date:** 2026-12-25
- **Status:** Proposed, with ADR-382. Extends ADR-371 and ADR-375 (location).

## Decision

`camera` and `desktop`'s location work on iOS and Android with no new API.

- **Camera:** AVCaptureSession on iOS, the NDK's Camera2 on Android, opened at the first use. `internal/camera/device/phone` has what they share: the choice of camera, size and rate, the permission at the first opening, and pictures that are dropped while the app holds six.
- **Upright pictures:** on iOS the system turns them, as only it knows how each sensor is mounted; on Android the copy does (`planes.Raw.CopyTurned`).
- **Background:** the camera goes off with the app and opens again with it (`ErrSuspended`, as in a browser). One that another app takes is `ErrInUse`.
- **Location:** Core Location, whose code moves from `cocoa` to `corelocation`; Android's `LocationManager`, not Google's services. Only while the app is on the screen. Location turned off is `ErrLocationDenied`.
- **`Services.Camera` and `Services.Location`** put the permissions in Android's manifest, and `CAMERA` and `LOCATION` of iOS' build script are the texts of its questions until ADR-420 is done. Without them the calls return an error.

## Why

iOS ends an app that asks without a text, and a permission that an app does not use scares its users.

## Changes

`internal/video/corevideo` has what the decoders and the camera of Apple share.
