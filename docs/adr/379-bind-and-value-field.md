# ADR-379: `Bind`, and `Value.Field`

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-130, ADR-136.

## Decision

- `tela.Binding[T]` is an interface with `Get() T` and `Set(T)`. A `*tela.Value[T]` is one.
- `Value.Field(func(*S) *T) Binding[T]` binds one field of the struct that a Value holds: a generic method, new in Go 1.27.
- `kit`'s controls with a value have a `Bind`. The pointer and callback pair stays, for `UseState` and for values computed at each build. Both at once panic; a default beside a `Bind` is not read.
- A field reached through a pointer, a slice or a map panics: the write would change the value on show, and other goroutines may read it.
- A controlled value that nothing stores warns when the user changes it, not when it renders as in React: a value that is only shown is not a mistake.

## Why

A field of a form took a state, a setter passed down, and a pair of props for each control. Leaving the callback out froze the control with no message.

## What it costs

- The function is long to write. Go has no way to name a field: a string would lose the type and the renames.
- A binding holds a func, so a control with one is not skipped when its parent builds. One with a whole Value is.
- Setting one field builds every reader of the struct.

`Open` of the overlays has no `Bind` yet.
