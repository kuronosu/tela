# ADR-355: Pages made on the server

- **Date:** 2026-12-23
- **Status:** Accepted (extends ADR-351, ADR-352)

## Decision

- **`web.Pages(app)`** renders the address of each request with `internal/webhtml`. `web.UseQuery` runs its handlers with the request's context, 3 s for the page; the page is built again with the answers, which also go in it as JSON for the program to start with. A page that needs no program is sent without one.
- **`web.Head`** and **`router.Navigate`** are components: title, status, caching and redirects are said where the screen is. A page that read the session or the request is never kept.
- **One package main.** `web.Main(App)` is the app in a browser, the server in the program of `tela build -web`, a window otherwise. That program has the site embedded through a build overlay. `tela dev -web` runs both, one server at a time: a database may allow only one.
- **Before the program**, the page notes the typed text, the focus and the last button. The program finds the same elements by place and words, or drops them.

## Why

One declaration serves search engines, the first paint and the app. Nobody configures two builds.

## Not done

Forms without a program. `OnSubmit` is a Go closure: the server cannot know which mutation it calls nor what follows. It would take a second, declarative form API beside `UseMutation`.

## Changes

New: `internal/webshell` (what the build and the server share), `Owner.SetTitle`, `telatest.OpenPage`. `init` functions of server files also run in the desktop app.
