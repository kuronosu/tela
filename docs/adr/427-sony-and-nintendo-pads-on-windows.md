# ADR-427: PlayStation and Switch Pro pads on Windows

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-407.

## Decision

- **A second driver, `internal/gamepad/hid`, beside XInput's:** the DualShock 4
  (also by Sony's adapter), the DualSense, its Edge and the Switch Pro
  Controller, by USB and Bluetooth, with their rumble. It reads their raw HID
  reports with `hid.dll`; `cfgmgr32` tells what comes and goes.
- **A pad appears once.** Left out are XInput's devices (`IG_`), the pads that
  another program holds, and those in `SDL_GAMECONTROLLER_IGNORE_DEVICES`, the
  list for games whose pads arrive by another way. While there is a virtual pad
  of ViGEmBus (DS4Windows) there are none of these. The cable wins over
  Bluetooth.
- **A DualShock 4 or a DualSense by Bluetooth changes to its long report at the
  first rumble,** until it is turned off: the motors need it. A Switch Pro goes
  back to its own at the end.

## Why

`RawGameController` gives "unnamed buttons", so it needs a table for each pad
too, must be polled, and asks for WinRT and a window with the focus. The reports
are known: SDL's drivers (zlib) were ported.

## What it costs

A local pad is missing while a remote one plays through ViGEmBus. Other makes,
Joy-Cons, lights, sensors and touchpads are not in it.
