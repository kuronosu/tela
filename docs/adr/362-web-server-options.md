# ADR-362: Trusted proxies, the visitor's language, prerendered routes

- **Date:** 2026-12-23
- **Status:** Proposed, the owner reviews (extends ADR-351, ADR-352, ADR-355)

## Decision

- **`web.TrustProxies(addrs...)`**: `X-Forwarded-Proto` is read only from a named address or range, its last word. It sets `URL.Scheme` of the requests and the pages' own addresses, and never makes a cookie less strict. Without it, nothing changes.
- **A server's page is in the visitor's language**: `Accept-Language` among the app's catalogs, else their fallback; `i18n.SetLocale` and `Provider` win. `i18n.UseLocale` answers it; `Locale` and `T` do not. Such pages have `Vary: Accept-Language` and are kept per locale.
- **`router.Route.Prerender []Params`**: the pages of a route with parameters in `tela build -web`. A slice, not a function: the table is built by Go code already.

## Why

A forwarded header is anyone's to send. Parameters in the route table need no second list of paths to keep in step with it.

## Changes

One public field and one function. Not done: the `Forwarded` header (RFC 7239), `X-Forwarded-Host`.
