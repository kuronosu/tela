# ADR-411: The camera on Windows is Media Foundation

- **Date:** 2026-12-25
- **Status:** Accepted (the owner asked for the camera on desktops). Extends ADR-372 and ADR-409.

## Decision

- **`device/mf` reads an `IMFSourceReader` in its asynchronous mode**, with a callback made in Go. What ends a synchronous `ReadSample` that waits is not documented; here only Go waits. `Close` shuts the media source down, which turns the light off, also while a picture is being used.
- **`Open` returns with the first answer of the camera**, since Windows says only then that another program has it. When its context ends it returns at once, although Windows may be asking the user.
- **MJPEG becomes NV12 in Windows' own decoder**, not in `image/jpeg`: 5 ms against 16 for a detailed 1280x720, no garbage, and it skips damaged pictures.
- **The mode** is chosen by `convert.Nearest`, the rule of ADR-409, now shared.
- **An ID** is the symbolic link of the device: the same after a restart, on the same port.
- **`internal/mfapi`**, a leaf package, has what is not of cameras: loading, media types, samples and buffers, for the decoders that come. Media Foundation stays started, as stopping it takes 0.1 s, and nothing loads it before the first use: N editions do not have it.

## What it gives up

The side of a camera: Windows knows that of some laptops' (`DEVPKEY_Device_PhysicalDeviceLocation`), but we have none to try it on. H.264 and RGB cameras.

ARCHITECTURE §2 gains `mfplat`, `mf`, `mfreadwrite` and `cfgmgr32`, and §5 `internal/mfapi` among the leaf packages.
