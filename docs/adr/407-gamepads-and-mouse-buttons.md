# ADR-407: Gamepads and mouse buttons in UseGameInput

- **Date:** 2026-12-24
- **Status:** Accepted (the API approved by the owner). Extends ADR-404.

## Decision

- **`f.Pad(0)`** is the first gamepad of a `GameFrame`, a `tela.Gamepad`. Without one it is at rest, so no check is needed; `Connected` and `Name` are for the user. A pad keeps its number until it goes; there are eight at most.
- **Sticks** (`LeftX`, `LeftY`, `RightX`, `RightY`) go from -1 to 1, right and down positive like the mouse, and **triggers** (`LeftTrigger`, `RightTrigger`) from 0 to 1. The dead zones are XInput's, round for a stick, and applied.
- **Buttons by place**, with SDL's names: `pad.Down("South")` and `pad.Pressed("Start")`. In dev mode an unknown name panics.
- **`pad.Rumble(low, high, d)`** lasts 5 seconds at most and ends with the window's focus.
- **Pads count while the window of the view has the focus**, whatever has it inside: Start works before anybody clicks. A button held from before counts once it is pressed again.
- **`f.MouseDown(button)` and `f.MousePressed(button)`**, under the rules of the mouse's motion.
- **`internal/gamepad`** has a driver per system: evdev on Linux, XInput on Windows, GameController on macOS and the Gamepad API in a browser. It is outside `internal/platform`: no window is needed to read a pad. Nothing opens until an app calls `Pad`, and nothing polls without the focus.
- `telatest` has a fake pad and never opens a real one.

## Why

A game reads all its input in one place. State and presses, as in ADR-404, because a loop that looks only at the state misses a quick press. The letters of the buttons change with the make, their places do not.

## Not in it

Motion sensors, touchpads, lights, wheels and flight sticks, and a table for the pads that no system knows (SDL_GameControllerDB).
