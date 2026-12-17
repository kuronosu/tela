# ADR-339: The audio package

- **Date:** 2026-12-16
- **Status:** Accepted (the API's shape: the owner's decision in ADR-338). Amends §17.

## Decision

- **Player.** `UsePlayer` follows HTML's audio element; its state is `tela.Value` fields that only it sets. Commands change what it should do and never wait: one goroutine decodes ahead, another moves the device's stream, and both end when it is paused. An app that quits waits for a fade (0.3 s at most) and the file of a `Record` (2 s). A `Stream` source is read once and opened at the first Play.
- **No clicks.** PipeWire stops a corked stream in the middle of a cycle, so a stream stops only on silence. A pause, a seek and a change of source replace the samples the device has not taken with a 5 ms fade: `device.Cutter`, which every driver has and `Config.Cuts` asks for. WASAPI cannot take samples back, so a stream that is cut gives the device 30 ms and keeps the rest.
- **Streams.** `OpenOutput` and `OpenInput` open stopped, in the device's format and lowest latency unless asked.
- **One driver per process** (`internal/audio/system`), opened by the first sound and closed 10 s after the last.
- **Core** does not know of sound: `core.Owner` gives a hook of another package its app (post, a load to wait for, a service of `Options.Services`).
- **telatest.** Each app has fake devices on its clock, which moves only while no goroutine of the sounds has work, so what is heard is deterministic. A test binary never opens the machine's devices. It imports no decoder: the tests of an app without sound build none, and need no module for them.

## Why

A position read in closures paints and builds nothing. Fading through the buffer would delay a pause by 100 ms; stopping clicks.

## Changes

ARCHITECTURE §17. `audio`, `internal/audio/system`, `device.Cutter`, `telatest.App.Audio`.
