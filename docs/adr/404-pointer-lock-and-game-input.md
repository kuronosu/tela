# ADR-404: Pointer lock, and input read once a frame

- **Date:** 2026-12-24
- **Status:** Accepted (the API approved by the owner). Extends ADR-315.

## Decision

- **Pointer lock** has the web's names: `ElementRef.RequestPointerLock`, `ExitPointerLock` and `PointerLocked`, `MovementX` and `MovementY` in the mouse and pointer events, and `h.OnPointerLockChange(func(locked bool))`. While an element has the lock, every mouse event is its own, at the place where the lock began, and what is hovered does not change.
- **The user can always leave.** The first Escape only releases the mouse and does not reach the app; one that comes before the system has answered ends the request, and is the app's. Losing the focus, the window's or the element's, and unmounting the element or hiding it release it too. No app can prevent it, nor take the mouse back at once: after Escape, the loss of the window's focus or an end by the system a request is refused until the user presses a button or a key in the window again, as a browser waits for a gesture. A request from inside a handler that is told `false` does nothing, so there is no chain of refusals.
- **A refusal is an answer:** `OnPointerLockChange(false)`. A lock that the system does not grant within a second (Wayland's compositor decides, and may never say) is given up.
- **The motion has no acceleration** where the system tells it: Windows, X11 and Wayland. macOS and some browsers give the accelerated one. There is no option.
- **`tela.UseGameInput(view)`** returns a `*GameInput` whose `Read` gives, from any goroutine, what happened since the last `Read`: the mouse, the physical keys, what is down, and what was pressed, though it may be up again. Its shape, and what counts when, are in ADR-407.
- Platform contract v27, remote protocol 28.

## Why

A loop that draws frames wants a state, and the events alone made each app keep one; a loop that only looks at the state misses a quick press (GLFW's guide warns of it). Tela's loops often draw in a goroutine of their own (`Texture.NextFrame`), where an event handler does not run.

## Not decided

Gamepads and the mouse's buttons: ADR-407.
