# ADR-384: web.UseStream

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-351.

## Decision

- `web.UseStream(f, req, on...)` listens while the component is mounted, and returns `Last`, `Err` and `IsConnected`. `on`, if given, gets each event in order on the UI thread: the latest build's, never after the unmount.
- A lost connection (`Unavailable`) is called again as `web.Reconnect` does: `IsConnected` is false, `Err` says it until the server lets the call in, and `Last` stays. Any other error ends the stream and stays in `Err`.
- A handler that returns nil ends it with a nil `Err`: an end is not a failure. It is not called again.
- Another request, compared as JSON as in `UseQuery`, starts from the zero value, and nothing of the old call is seen.
- Each component has its own call. With a shared one, a component that mounts later would miss the first event, which says how things are.
- A server's page has the zero value, and needs the program.
- `IsConnected` does not wait for an event: a server begins the answer of a stream once the middleware let the caller in, as with a `Socket`.

## Why

Each screen wrote the loop, the state and the error by hand, and a quiet stream did not say that it was connected.

## What it costs

- `web.SetCookie` fails in the handler of a stream (do it in a middleware), and an error of that handler has the status 200. One of the middleware keeps its own.
- After an error, only another request or `Key` calls again.

`web.Reconnect` also changes for a loop: a stream lost after 10 seconds waits a second again, as a socket does.
