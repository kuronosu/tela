# ADR-372: Package camera

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (that there is a camera: the owner's request).

## Decision

- **A public package `camera`**, beside `video` in the layers, with `UseCamera`, `View`, `Photo`, `JPEG`, `OnFrame` and `UseDevices`. An app that does not import it has none of it. It is open while mounted; `Close` and unmounting turn the light off.
- **The seam** is `internal/camera/device.Driver`, opened by `device/auto`. The browser's is `device/webcam`; on the desktop `auto` returns `ErrUnsupported` and says what a driver of each system would use.
- **In a browser:** `getUserMedia`, a `<video>` element outside the page, and for each frame that it shows a `VideoFrame` copied to the planes of a `media.Frame`, which take a video's path (`SubmitYUV`). A canvas does it where there is no `VideoFrame`, or its pixels are not planes. One copy at a time; the next frame is asked for after it.
- **`OnFrame`** reads one picture at a time, on a goroutine, from the memory that the texture reads: no copy, and no queue.
- **Photos** are the live picture, not `ImageCapture`, which only Chromium has.

## Why

Go has one thread in a browser, so a frame that waits is a frame too late. A 1280x720 one takes 8 ms of it with WebGPU and 26 ms with the CPU renderer. `MediaStreamTrackProcessor` is Chromium's only.

## Changes

`camera`, `internal/camera`, `internal/video/planes` (out of `webcodecs`), `telatest.App.Camera`, `docs/wiki/Camera.md`.
