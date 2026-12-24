# ADR-383: `BindOpen`

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-379.

## Decision

- Every `kit` component that opens has `BindOpen`, a `tela.Binding[bool]`, in place of `Open` and `OnOpenChange`. A menu's checkbox item has `BindChecked`, its radio group `Bind`.
- `Menubar.BindOpen` is a `tela.Binding[K]`: the key of the open menu, the zero value none. A menu with the zero key panics with it.
- The rules are those of `Bind`: both ways at once panic, the callback is still called, a default beside it is not read.
- The component reads the binding, not the holder of the `Value`.
- An `Open` or a menu item that nothing stores warns when the user tries to change it.

## Why

A dialog took a state and two props, and without `OnOpenChange` it did not open or close, with no message.

## What it costs

- A native menu that binds is built again when the value changes.
- A key type whose zero value names a menu cannot use `Menubar.BindOpen`.
