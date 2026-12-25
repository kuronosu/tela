# ADR-364: Forms without a program

- **Date:** 2026-12-23
- **Status:** Accepted by the owner, with a token as well (ADR-420). Replaces "Not done" of ADR-355; extends ADR-351.

## Decision

- **`web.SubmitTo(mutation)`** is the action of an `h.Form`; `mutation` is what `UseMutation` returned. No second API: errors, data and what follows are read where they are now (`Err`, `Data`, the new `IsSuccess`, `router.Navigate`), in a program and in a page.
- **The request is flat**: strings, numbers, bools, matched by `h.Name`. The form becomes the JSON of the call, so handlers, middleware, limits and sessions see no difference.
- **The form posts to its page's address.** The server runs the function and makes the page again with the answer in its `UseMutation`: an error is that page, without the program, with what was typed; a success is a 303, to the `Navigate` of the screen or to the page.
- **Origin.** A form has a content type that any site can send, so `Sec-Fetch-Site` or `Origin` is required, not only checked. No token: pages stay cacheable.
- With JavaScript, a page with a program holds the form for it, as any press (ADR-355).

## Why

A contact form cost its visitor 5 MB. A declared destination would say twice what the screen says, and be the visitor's to change.

## Changes

`core.FormAction`, `wire.FormOf`; `h.Name` is kept. A proxy that limits calls by address must count the POST of pages.
