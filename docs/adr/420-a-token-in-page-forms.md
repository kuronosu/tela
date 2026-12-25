# ADR-420: A token in the forms of pages

- **Date:** 2026-12-25
- **Status:** Accepted: the owner asked for it. Amends ADR-364.

## Decision

- **Double submit.** A page with a form of `web.SubmitTo` sets a cookie with 128 random bits (`__Host-tela-form`, `HttpOnly`, `Secure`, `SameSite=Lax`, until the browser closes), and the form's hidden field has them, masked anew in each answer (BREACH). The check of the origin stays. No key, no store, no option.
- **Such pages are `private, no-cache` with `Vary: Cookie`**, whatever `web.Head.MaxAge` says. The server still keeps the render, with a random mark where the token goes. The ETag has the cookie in it: a 304 never leaves a form with another's token. Not `no-store`: Back would lose what was typed.
- **Without a good token** the function does not run: the page comes again, status 403, with what was typed, a new token and an error in `UseMutation`.
- **Plain http.** A server does not know what a proxy hides, so when the browser may be on http (localhost, a network without https) it also gets `tela-form`, without `Secure`. That one never counts for a form sent from https.

## Why

A second protection, if the browser or a proxy gets the origin wrong. `Strict` would replace the cookie of who comes by a link, and break their other tabs.

## Changes

A trusted origin (`TrustOrigins`) needs the token too. Files of `tela build -web` have no such forms: only the server's pages do. Calls of a program do not change: their JSON needs a preflight, which is refused.
