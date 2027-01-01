# ADR-459: The GPU renderer is in every build

- **Date:** 2027-01-01
- **Status:** Accepted by the owner. Amends ADR-281, ADR-290, ADR-394, ADR-395, ADR-454.

## Decision

A program for Linux or Windows (amd64, arm64), Android or iOS has the GPU renderer and draws with it, without a build tag. What happens at run time stays: hardware devices only (ADR-288), `TELA_RENDERER=cpu|gpu`, and the CPU rasterizer when there is no device or it fails.

- **The build tag `telacpu` leaves it out.** `telagpu` means nothing any more, and does no harm.
- **Nothing changes on** macOS, 386, arm and the rest, which have no device and link nothing of it, nor in a browser.
- **The server of `tela build -web`** is always built with `telacpu`: it opens no window and runs in an empty container.
- **A `.deb`** depends on `libc6` when its program needs the C library.
- **`examples/hello`** may weigh 27,000,000 bytes: 25,852,261 with the GPU, 24,072,946 without.

## Why

The owner's decision. Almost nobody finds a build tag. The dashboard's session has 2 slow frames of 704 on the RTX 3060 Ti and 27 on the UHD 630, against 104 on the CPU (ARCHITECTURE §18; the UHD's median frame is a little slower, 5.1 ms against 4.4), and since ADR-418 the device does not delay the start. On Windows, where it ran in a window for the first time for this decision, an Intel Arc has 126 of 706 against 217.

**The price, which ADR-281 did not want to pay:** purego links a Linux program to glibc, also with `CGO_ENABLED=0`. It does not start on Alpine, in an empty container or on NixOS without its usual wrapper. That reaches the tests of an application (`telatest`) and a server built with plain `go build`, since both import `internal/core`: there it takes `-tags telacpu`, or `GOFLAGS=-tags=telacpu`.

## What it changes

ARCHITECTURE §2, §5, §13, §18. The build constraints, `cmd/tela`, the gate and CI, which check `telacpu` where they checked `telagpu`.
