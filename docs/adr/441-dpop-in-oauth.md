# ADR-441: DPoP in oauth

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-298 and ADR-401.

## Decision

`oauth.Config.DPoP`, off by default, binds the tokens to a key (RFC 9449).

- An ES256 key per sign-in, stored in the tokens' secret; tokens without one get it at their first refresh.
- Proofs on the token and revocation requests, and on those of `Session.Client`, with `ath` and each server's nonce; `dpop_jkt` in the authorization request.
- A server that answers `Bearer` is accepted, and `Token.TokenType` says so: the RFC leaves it to the client, and one that needs the binding can check.
- An Issuer whose metadata lists algorithms without ES256 fails the sign-in before the browser.

## Why

A token that leaks alone is useless. The key sits beside the tokens, so it does not protect from who reads the secure storage.

## What it changes

Nothing breaks. An API that wants a nonce refuses once a request whose body cannot be read again.
