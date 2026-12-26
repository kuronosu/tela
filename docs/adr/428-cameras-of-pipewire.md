# ADR-428: The cameras of PipeWire on Linux

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-409.

## Decision

- **`device/pipewire` is a client of PipeWire in Go**: its native protocol, SPA POD, and a node that takes its turns in the graph. It loads no library and runs no program.
- **V4L2 stays the first.** PipeWire adds the cameras that V4L2 does not give, which are libcamera's; `device/auto` joins both lists. Opening any camera does not reach PipeWire while V4L2 has one.
- **In a Flatpak** the cameras are those of the portal, which asks the user. An app that already has `--device=all` keeps V4L2, without a question. `tela package` asks for no permission.
- **A server that answers nonsense ends the stream** with an error: sizes, counts and memory are checked before they are used.

## Why

Some laptops and tablets have only libcamera, and `--device=all` gives an app every device. The other ways are the C library, through cgo or purego, and GStreamer as a program.

## Changes

`Side` is known for the cameras of libcamera, and their pictures come upright. `convert` reads RGBx and BGRx. The session manager (WirePlumber) makes the links: without one a camera is listed and does not open, and `Err` says so.
