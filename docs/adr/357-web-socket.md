# ADR-357: web.Socket

- **Date:** 2026-12-23
- **Status:** Proposed (the owner asked for it on 2026-12-23; reviews the shape). Extends ADR-351.

## Decision

- A fourth kind of function: `web.Socket[Req, In, Out](name)`. `Handle` and `Call` each run a function with a `web.Conn`, and the socket lasts until one returns; `web.Reconnect` runs the client's again. It keeps the rules of the others: targets, middleware, origins, fakes.
- `Conn` has `Send` and `Receive() (R, error)`, no channel and no iterator: one call takes one message or a loop of them, and its error says why it ended. A single loop that selects over a channel and sends would lock both sides when both wait to send.
- The protocol (RFC 6455) is ours, in `internal/ws`; the browser uses its own. No compression: a pointer's position is smaller than what the extension adds, it costs some 300 KB of memory per connection, and it leaks lengths. JSON text, so that a browser's tools show it.
- The server accepts and then sends the error of a middleware as the last message: a browser does not show the status of a refused socket. Other origins and malformed requests are refused before.
- A sender waits. A browser cannot make the server wait, so there a socket whose messages are not received ends (2048 or 8 MB).
- No fallback to a stream when a proxy does not pass sockets: the error says so.

## Why

A mutation waits for the one before: at 100 ms of round trip a pointer moves 10 times a second for the others, and 59 with a socket, in a fifth of the bytes.

## Changes

`web`, `internal/ws` (a leaf, ARCHITECTURE §5).
