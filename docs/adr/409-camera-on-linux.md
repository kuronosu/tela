# ADR-409: The camera on Linux is V4L2

- **Date:** 2026-12-25
- **Status:** Accepted (the owner asked for the camera on desktops). Extends ADR-372.

## Decision

- **`device/v4l2` reads `/dev/video*`** with ioctls and mmap, as Chromium does by default. The camera portal is not used.
- **The mode** is the one nearest in size and rate, by the distance of `getUserMedia`, and then the cheapest to convert. So a USB 2 camera gives 1280x720 at 30 as MJPEG, which `image/jpeg` decodes, and 640x480 as YUYV.
- **An ID** is the USB model, serial number and interface, not the path of the node, which changes with the order of plugging. Of equal cameras, the others have their port in it.
- **`device/convert`** makes a `media.Frame` of NV12, YUYV, UYVY, I420 or MJPEG in a system's memory, for the drivers of Windows and macOS too.
- **`device.Advice`** is an error with what to do, when the driver knows better than `camera`.

## Why

V4L2 needs no dependency and has every USB camera. The portal gives a PipeWire remote, whose native protocol is a large client, and what it adds is the sandbox and the few laptops whose sensor needs libcamera. Those get an error that says it.

## What it gives up

Linux asks the user for nothing: whoever is at the computer may open a camera. A Flatpak needs `--device=all`. No camera says its side.
