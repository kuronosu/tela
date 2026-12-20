# ADR-343: X11 paces its frames at the monitor's refresh rate

- **Date:** 2026-12-19
- **Status:** Accepted. Amends ADR-317's "Pacing is unchanged" for X11; no platform contract change.

## Decision

The shared loop has `Options.PaceAtRefresh`: a window's frame timer then runs at the `Refresh` its latest `FrameEvent` reported, and at `Options.Interval` while that is 0. Only X11 turns it on; the other backends pace as before (Wayland's frame callback, Win32's `DwmFlush`, Cocoa's display link, headless's interval).

The rate is the one ADR-317 already finds: the RandR CRTC that shows most of the window, read again after a RandR notification. A move or a mode change shows at the first frame that reports it and paces the frames after it. Without RandR 1.3, or with a rate outside 1 Hz to 10 kHz, the timer stays at 60 Hz.

## Why

A video of 24, 25, 30 or 50 fps on a 120 or 144 Hz monitor needs frames at the display's rate, and a 60 Hz timer made 144 Hz displays wait 16.7 ms for each. The timer follows the rate but not the moment of the vertical blank: the Present extension is not used for frame completion (ADR-283).

## Changes

`internal/platform/internal/loop` (`PaceAtRefresh`), `internal/platform/x11`. ADR-317's "X11's frames stay a 60 Hz timer's" no longer holds. Not checked on a real X server with a window (the tests use the fake server); the rates computed from the CRTCs of the owner's Xwayland match `xrandr`.
