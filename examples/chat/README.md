# chat

A messaging screen on package `kit` in its default style with a violet primary: a
search box and conversations on the left, the open conversation with its messages
and a composer on the right. Send a message and, after a typing indicator, the
other side answers. People and messages are made up (`data.go`).

On a window narrower than 640 px, a phone, the list and the conversation are two
screens: tap a conversation, and go back with its button or Escape.

![chat](../../docs/images/chat.png)

## Run it

```sh
CGO_ENABLED=0 go run ./examples/chat                      # a window, 1100x720
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/chat  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --scale 2 -o chat.png ./examples/chat
CGO_ENABLED=0 go run ./cmd/tela inspect --size 1100x720 ./examples/chat   # the aria snapshot
```

To drive it as an agent, `tela mcp ./examples/chat`, then `fill` the textbox
"Message", `press` Enter, `wait` and take a `screenshot`.

## What it teaches

| Topic | How | Where |
|---|---|---|
| One reducer for the state | `tela.UseReducer` with a pure `reduce`; the root stamps the clock on actions, so tests choose the time | `model.go`, `chat.go` |
| Narrow rebuilds | Struct components take comparable pieces and a `tela.Callback`, so typing does not rebuild the header or the message list | `sidebar.go`, `header.go`, `messages.go` |
| A delayed reply without a goroutine | `tela.UseTimeout`, on the frame clock; a new message restarts the wait | `chat.go` |
| A long list that stays at its end | `h.VirtualList` and `ScrollToIndex(last, tela.AlignEnd)` in a `UseLayoutEffect`, with day separators and grouped bubbles | `messages.go` |
| The current row | `h.AriaCurrent("page")`, styled with `aria-[current=page]:` | `sidebar.go` |
| One screen on a phone, two on a desktop | `max-[640px]:` classes on the same tree and one state for the screen a phone shows | `chat.go` |
| Typing dots | `animate-[bounce_1s_150ms_infinite]` with a delay each | `messages.go` |
| A composer that grows | `kit.Textarea` with `field-sizing-content` and `max-h-40`; Enter sends, Shift+Enter is a new line; drafts are kept per conversation | `composer.go` |
| Names for assistive technology | A row is `Dev Patel, 2 unread`, a message an `article`, the list a `log`, the dots a `status` | `sidebar.go`, `messages.go`, `testdata/chat.aria.yml` |

`icons/` is a Lucide subset made with `tela icons gen`.

## Test it

```sh
CGO_ENABLED=0 go test ./examples/chat
TELA_UPDATE=1 CGO_ENABLED=0 go test ./examples/chat   # rewrite the goldens in testdata/
```

The tests run on a fixed clock and move the reply with `App.Advance`.
