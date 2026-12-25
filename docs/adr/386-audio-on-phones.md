# ADR-386: Audio on phones

- **Date:** 2026-12-24
- **Status:** Proposed, with ADR-382. Extends ADR-338.

## Decision

**One engine.** iOS and Android run the streams of `device/coreaudio` (ring, clock, cuts, follow the device) with another `system` below. iOS: a RemoteIO unit for each stream, its procs in assembly as the Mac's. Android: AAudio, with a goroutine that writes to it, or reads; an app's Go callback on AAudio's thread would wait for the scheduler.

**The phone decides who sounds.** `session.go` keeps the claim (AVAudioSession; Android's audio focus) while something plays and gives it back 2 s later.

| | A stream | A player (`Config.Yields`) |
|---|---|---|
| Call, app in the background | waits, position still, goes on | the same |
| Headphones out, another app took the sound | goes on when it may | pauses; Play goes on from there |

**Android's Activity** asks for what only Java can: focus, headphones, the microphone's permission (`Sound.java`, `internal/androidsound`). Go still never calls Java.

**The microphone** needs `Services.Microphone` (`MICROPHONE="why"` in the build script of iOS until ADR-420 is done); without it, `ErrPermission`.

## Limits

- Sound in the background: iOS only with `BACKGROUND=audio`, untested; Android needs a foreground service.
- Playing stops other apps' music, short sounds too. One output and one input are listed.
- Android gives its fast mixer only to callbacks: without MMAP, some 100 ms or more of latency. The way out is a callback in assembly, as the Mac's.
- No media session (lock screen, headset buttons).
