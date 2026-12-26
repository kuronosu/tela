# ADR-438: Files in the forms of pages

- **Date:** 2026-12-25
- **Status:** Proposed (the owner reviews it). Amends ADR-364, ADR-365, ADR-425.

## Decision

- **`web.File` in the request, `kit.FileInput{Name}` in the form.** The handler reads `r.Photo.Open()`, from a page without the program (`multipart/form-data`) or from a program (base64 in the JSON). `web.NewFile` makes one.
- **The limit is `web.MaxRequest`**, of the whole form. Over 1 MB in all, files wait on the disk until the handler returns. A form that is too large is read up to 64 MB past the limit, to answer with its page and not with a broken connection.
- **The list of a select** has `kit`'s look and the icons with `appearance: base-select`, inside `@supports`; without it, it is the system's, text alone.
- **Offline with a server**, the worker keeps the last 50 pages seen that the server answered as `public`: `MaxAge`, and nothing read of the visitor. No other, with no option for it.
- **A proxy's headers:** only `X-Forwarded-Proto`, as before. Nothing goes by the visitor's address, and `Host` is passed.

## Why

A photo in a form cost a handler, `Fetch` and the program. `MaxRequest` is a limit that everyone has already. What a cache of all may keep is the one page that is safe after a sign-out.

## Changes

`core.ChoiceFile`, `core.FormFile`, `wire.Form`; ADR-365's "never after" has that exception.
