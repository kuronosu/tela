# ADR-382: kit.App gives the window what the kit needs

- **Date:** 2026-12-24
- **Status:** Accepted by the owner.

## Decision

`kit.App(app tela.App) tela.App` returns the app with `kit.Theme()` when it has no `Theme`, and with `bg-background text-foreground` before the classes of its `RootClass`, which win. A `Transparent` window gets the text color only. It adds no `kit.Toaster`: not every app shows toasts, and it would hide a component in the window.

## Why

Every app with the kit has to write the same two fields, and nothing says so when one is missing. Without `RootClass` the window is white with black text in dark mode too; without `Theme` the corners are not those of the recipes, as in our own template of `tela new -template web`.

Changing the defaults of `tela.App` was the other way: it would change every app without a `RootClass` in dark mode, with the kit or not. A rule of `tela lint` would leave the two fields to write.

`tela build`, `tela package` and the renderers read `var App` through the call, as they do with `desktop.PersistApp`.
