# ADR-381: The structure we recommend for an app

- **Date:** 2026-12-24
- **Status:** Accepted by the owner.

## Decision

The guide recommends a structure (`docs/wiki/App-Structure.md`), and nothing in Tela asks for it: a model in plain Go, a hook with the state and the actions of a screen, and views that read it. One component comes first; the parts come when a screen needs them. Files and packages are by subject.

## Why

- Without a word on it, every example had its own, and the largest one a `Build` of 872 lines.
- A view model for each screen (Flutter; Android for the screens with business logic) pays for views that a test cannot open and state that dies with them. Hooks keep the state and `telatest` opens the screen.
- One store with messages (Elm, Redux) makes local state public. A reducer is there for a part that needs it.
- React, SwiftUI, Elm and Go advise the same principles: one owner for each piece of state, rules outside the view, and no layer before it is needed.

## What it costs

A `tela.Value` can be set from anywhere, so "views call actions" is a rule that nothing enforces.
