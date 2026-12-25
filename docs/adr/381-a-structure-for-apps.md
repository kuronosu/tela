# ADR-381: The structure we recommend for an app

- **Date:** 2026-12-24
- **Status:** Accepted by the owner in its first form; this one waits for their review.

## Decision

The guide (`docs/wiki/App-Structure.md`) recommends a structure, and nothing in Tela asks for it. It starts from who owns each piece of data:

- **One component:** `UseState` in it.
- **The app:** a model in plain Go, and a state: a struct, not a pointer, with the model in a `Value` and a method for each action. Data with rules in common is one model and one state.
- **A server:** the functions of package `web`, on a desktop too, and no copy in the app.

Screens are packages over the data, by subject, and never import each other.

## Why

The same app was written in six ways with the same tests, and then by agents that had only the guide.

- A state for each feature needed interfaces between them, and circles that could not be built. An invoice was made for a delivery that the server then refused.
- One pointer with everything grew to 53 methods in `examples/notes`, and gave each view all of them.
- A reducer built 7 components for a key where the others built 2, with its effects apart.
- Services with listeners wrote `tela.Value` again.
- Loading, errors, double sends and stale answers, written by hand in each feature, are what `web.UseQuery` and `web.UseMutation` do.

## What it costs

Package `web` adds about 4 MB to a desktop program. "Views call actions" is a rule that nothing enforces inside a package.
