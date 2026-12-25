# ADR-407: Gamepads and mouse buttons in UseGameInput

- **Date:** 2026-12-24
- **Status:** Accepted (the owner approved it, and left the shape of the API to its design). Extends ADR-404.

## Decision

- **A frame is grouped by device:** `f.Mouse`, `f.Keys` and `f.Pad(0)`. The buttons and keys of each answer `Down`, `Pressed` and `Released`, and `Used` says that the user is using it. A quick tap is down for one frame. `Released` is the user's doing: on loss of the focus, the lock or the pad all goes up without it.
- **The mouse** has its place, its wheel in pixels and in notches, and its motion while it is locked or while a button pressed on the view is down.
- **A pad** has sticks from -1 to 1, triggers from 0 to 1, with XInput's dead zones applied, and buttons by place with SDL's names. The sticks are buttons too. Without a pad all is at rest. `Rumble` lasts 5 seconds at most, and an app that quits waits up to 200 ms for the motors to stop. A pad keeps its number; there are eight at most.
- **Pads count while the window has the focus**, whatever has it inside; what was held from before counts once it is pressed again.
- **The keys that a loop asks for are the view's:** their default action does not run while it has the focus.
- **A lock begins from nothing:** the click that asked for it is forgotten. It ends also when its element loses the focus.
- **`Wait`** blocks until there is something to read, and a canvas that calls `Read` is drawn again then.
- **`internal/gamepad`** has a driver per system: evdev, XInput, GameController and the Gamepad API. It is outside `internal/platform`: no window is needed to read a pad. Nothing opens, nor is linked, until an app calls `Pad`, and nothing polls without the focus. `telatest` has a fake pad and never opens a real one.

## Why

A game reads all its input in one place. The shape was tried in three rounds by agents that did not know it: two of the three wrote games that jumped or clicked on Alt+Tab while `Released` came with the loss of the focus.

## Not in it

Motion sensors, touchpads, lights, wheels and flight sticks, and a table for the pads that no system knows (SDL_GameControllerDB).
