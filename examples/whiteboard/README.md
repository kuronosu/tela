# whiteboard

A shared whiteboard: notes, pen strokes, shapes, arrows and text on a board without edges. Everyone who has a board's link sees the others point, draw and change it as they do. One `package main` that runs in a browser with its server, and in a desktop window. The guide is [Web Apps](../../docs/wiki/Web-Apps.md); `tela new -template web` makes a smaller app to read first.

![a board with notes, a sketch and two other people](testdata/board.png)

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
- In a window, on a board of that server: `CGO_ENABLED=0 go run ./examples/whiteboard http://localhost:8080/b/...`. Use `https` for a server that is not on your computer. `CGO_ENABLED=0 go run ./cmd/tela dev ./examples/whiteboard http://localhost:8080/b/...` does the same and starts again with each file that you save.

## Use it

| Tool | Key | |
|---|---|---|
| Select | V | Click, Shift+click or a frame around; drag to move, the corners to resize; the arrow keys nudge |
| Hand | H | Also with Space held, or the middle or the right button |
| Pen, note, text | P, N, T | A double click or Enter writes in a note, a shape or a text |
| Rectangle, ellipse, arrow | R, O, A | |
| Eraser | E | |

The wheel scrolls; with Ctrl or Cmd it zooms, as a pinch does. F fits the board in the window, 0 is 100%. L opens the list of what is on the board, which is how a screen reader and the keyboard get to each item. On a touch screen one finger draws or moves the paper, two move it and zoom.

## How it works

- **A change is an `Op`**: add, set some properties, remove. The server puts them in order, and the last one wins for each property, so one person can move a note while another writes in it.
- **The client shows two layers**: what the server confirmed, and on top what the person did that is on its way. Their own changes show at once and never jump back; one that the server refuses goes.
- **A board is one `web.Socket`** (`Live`), open while the person is there. Down come the board as it is, then each change after it, what the others do, and which of one's own changes were refused; up go one's changes and what one does. The connection says who speaks, and its end that they left.
- **When the connection is lost** the client joins again, gets the board again, and sends what was not confirmed. Changes have numbers, so none is done twice. They are in the memory of that page alone: who goes to another board before that, or closes the window, loses them. A browser asks before it closes the tab.
- **What people do now** (their pointer, a line half drawn, a note being dragged) goes with the same messages, some 28 a second at most and none at rest, and is not kept. A message is made when it can go, from what changed since the one before, so on a slow network the old places are what is left out. Of a line only the new points are sent.
- **A slow client waits alone.** Each has its own list of what it was not told; when that is too long the client is dropped, and joins again when it can. One that says too much is read slowly.
- **Undo is one's own**: it makes new changes that take back the person's last one, but for what someone else changed since.

## What to read

Who owns what, after [App Structure](../../docs/wiki/App-Structure.md): the board is the server's, and everyone has the same rules for changing it (`doc.go`). A `Client` is the board on one screen, a plain Go engine that sets `tela.Value`s. A `stage` is what one person does with it. Views read the Values and call the methods of the stage; none of them sets a Value itself.

| File | What it shows |
|---|---|
| `main.go` | The `tela.App`, the routes and `web.Main` |
| `item.go`, `doc.go` | What a board has, how it changes, and the checks and limits, which both sides run |
| `api.go` | The functions and the socket, and what crosses with them |
| `client.go`, `undo.go`, `connection.go` | The board for a screen: `useClient`, whose `tela.Value`s a `Canvas` draws from without a build; a change and its undo; joining, receiving and sending |
| `stage.go` | What a person has at hand (view, tool, selection, text) and what can be done with it |
| `tools.go`, `pointer.go`, `keys.go`, `hit.go` | What a press does with each tool, the pointers and the wheel, the keys, and what is under a place |
| `pages.go`, `device.go` | The start page, which is HTML, and what comes before a board: the name, a board that is not there; what is kept on the device |
| `screen.go` | A board on the screen: five canvases, one over another, each drawn again only when what it reads changes |
| `bars.go`, `header.go`, `list.go`, `notice.go` | What floats over the paper: tools and zoom; name, menu and people; the items as a list; what there is to say |
| `view.go`, `draw.go`, `text.go` | Pan and zoom; the paper, items, cursors and rulers; text that wraps the same on the canvas and in the `Textarea` that edits it |
| `theme.go` | The colors |
| `link_js.go`, `link_other.go` | The address of a board: the page's in a browser, the server's in a window |
| `server.go`, `room.go`, `store.go` | What only the server has (`//go:build !js`): who may do what and how often, the open boards, their files |
| `previews.go`, `sample.go` | The screens of the pictures, and the board to start from |

## What keeps it fast

- **Nothing builds while the hand moves.** The view, the pointer and what others do are `tela.Value`s that the canvases read. `tools_test.go` asserts it with `Measure`, and that a board where nobody moves draws no frames.
- **What was worked out is kept**: the path and the wrapped text of an item, for as long as the item is the same one.
- **A pan and a zoom move the canvas and not the lines.** The items' canvas is larger than the screen and moves with `TranslateFn` and `ScaleFn`. With the class `will-change-transform`, Tela keeps a picture of it while it does, and draws the lines sharp when it stops. The items are drawn again when the spare paper runs out, or when they are seen from much nearer.

## Behind a proxy

It has to pass WebSockets on; for nginx, [Web Apps](../../docs/wiki/Web-Apps.md) has the lines.

How many boards a visitor may make counts by address. The server believes `X-Forwarded-For` only from a proxy on its computer or in its private network, and takes the last address in it. With another proxy in front of that one, everyone seems to come from it: raise `visitLimits` or have your proxy pass the visitor's address on.

A crash can lose the last two seconds of changes. Stopping the server (SIGTERM, Ctrl+C) loses none.

## Tests

`CGO_ENABLED=0 go test ./examples/whiteboard`. `TestConverge` has three people do things by chance over HTTP, with connections that are cut and a server that starts again, and compares what each has at the end. `live_test.go` cuts a line and a drag in the middle, lets a computer vanish and a client flood, over a network in memory and with a clock of `testing/synctest`; `go test -fuzz FuzzLive ./examples/whiteboard` sends the server what no client would. `tools_test.go` and `text_test.go` use the board as a person does, with someone else on it, and `screen_test.go` compares the screens with the pictures in `testdata`.
