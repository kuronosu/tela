# ADR-377: The functions of package web are funcs

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-351.

## Decision

- `QueryFunc`, `MutationFunc`, `StreamFunc` and `SocketFunc` are func types, and their constructors return them: `ListNotes(ctx, req)` is the call. The method `Call` is gone; `Handle`, `Fake`, `Invalidate` and `Name` stay methods, and `UseQuery`, `UseMutation` and `Invalidates` take the variable.
- Only the constructors make one. Go lets any func of the same signature pass for a `QueryFunc`, so what needs the declaration panics with another, and never calls it: a func is known by where its code is, and only one of `web` is then asked, with a ctx of its own type, which declaration it is.

## Why

A call reads as what it is, and the function goes wherever a `func(ctx, Req) (Resp, error)` does. `web` has no tagged release yet, so the change costs least now.

## What it costs

- To give `UseQuery` a func of one's own was a compile error and is a panic.
- A struct component with such a function in a field cannot compare it, so it does not skip a build. Use the package variable.
- A call still takes one value besides `ctx`: Go has no variadic type parameters. A generator could (branch `proto-server-functions`); it needs two more files and a second name for each function.

`tela lint -fix` rewrites the old form (`web-func-call`).
