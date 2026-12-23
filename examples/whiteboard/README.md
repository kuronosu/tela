# whiteboard

A shared whiteboard: notes, pen strokes, shapes, arrows and text on a board without edges. Everyone who has a board's link sees the others point, draw and change it as they do. One `package main` that runs in a browser with its server, and in a desktop window. The guide is [Web Apps](../../docs/wiki/Web-Apps.md), and [`board`](../board) is the simpler example to read first.

| Address | What it is |
|---|---|
| `/` | Make a board: an empty one, or a copy of the sample |
| `/b/:id` | The board. The link is the permission: there are no accounts, only the name that each person gives |

## Run it

- In a window, alone: `CGO_ENABLED=0 go run ./examples/whiteboard`.
- In a browser, while you edit: `CGO_ENABLED=0 go run ./cmd/tela dev -web ./examples/whiteboard`.
- As a server, one file with the pages and the program in it:

  ```bash
  CGO_ENABLED=0 go run ./cmd/tela build -web ./examples/whiteboard
  WHITEBOARD_DATA=boards ./whiteboard-server -addr :8080
  ```

  `WHITEBOARD_DATA` is the folder that keeps the boards, a file for each; without it they are gone when the server stops. Nothing deletes a board but you, by its file.
- In a window, on a board of that server: `CGO_ENABLED=0 go run ./examples/whiteboard http://localhost:8080/b/...`. Use `https` for a server that is not on your computer.

## How it works

- **A change is an `Op`**: add, set some properties, remove. The server puts them in order, and the last one wins for each property, so one person can move a note while another writes in it.
- **The client shows two layers**: what the server confirmed, and on top what the person did that is on its way. Their own changes show at once and never jump back; one that the server refuses goes.
- **Joining is a stream** (`Join`): the board as it is, and then each change after it. When the connection is lost the client joins again, gets the board again, and sends what was not confirmed. Changes have numbers, so none is done twice.
- **What people do now** (their pointer, a line half drawn, a note being dragged) goes with the same messages and is not kept. Only the latest of it waits for a slow client, and of a line only the new points are sent.
- **A slow client waits alone.** Each has its own list of what it was not told; when that is too long the client is dropped, and joins again when it can.
- **Undo is one's own**: it makes new changes that take back the person's last one, but for what someone else changed since.

## What to read

| File | What it shows |
|---|---|
| `app.go` | The `tela.App`, the routes and `web.Main` |
| `item.go`, `doc.go` | What a board has, how it changes, and the checks and limits, which both sides run |
| `api.go` | The functions, and what crosses with them |
| `client.go` | The board for a screen: `useClient`, whose `tela.Value`s a `Canvas` draws from without a build |
| `screen.go` | The screens |
| `server.go`, `room.go`, `store.go` | What only the server has (`//go:build !js`): who may do what and how often, the open boards, their files |
| `sample.go` | The board to start from |

## Behind a proxy

How many boards a visitor may make counts by address. The server believes `X-Forwarded-For` only from a proxy on its computer or in its private network, and takes the last address in it. With another proxy in front of that one, everyone seems to come from it: raise `visitLimits` or have your proxy pass the visitor's address on.

A crash can lose the last two seconds of changes. Stopping the server (SIGTERM, Ctrl+C) loses none.

## Tests

`CGO_ENABLED=0 go test ./examples/whiteboard`. `TestConverge` has three people do things by chance over HTTP, with connections that are cut and a server that starts again, and compares what each has at the end. `go test -fuzz FuzzPost ./examples/whiteboard` sends the server what no client would.
