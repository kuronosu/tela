# player

A music and video player on package `kit` that plays real sound with package
`audio` and video with package `video`: cover art, a seek bar, transport buttons,
volume and a queue (shown from 1024 px up). It starts paused: press play, click a
row of the queue or use the media keys.

![player](../../docs/images/player.png)

## Run it

```sh
CGO_ENABLED=0 go run ./examples/player                      # a window, 1280x800
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/player  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --size 1280x800 --scale 2 -o player.png ./examples/player
CGO_ENABLED=0 go run ./cmd/tela snapshot --preview Video -o video.png ./examples/player
```

## How it is laid out

| File | What is in it |
|---|---|
| `transport.go` | The state, `Transport`: the queue, the selected track, the two players, and what can be done with them |
| `track.go` | A track of the queue, the embedded files, and how a file of yours becomes one |
| `player.go` | The window (and the files dropped on it), and what music and video share |
| `card.go`, `video.go`, `queue.go` | The views of the music, of a video and of the queue |
| `cover.go`, `theme.go` | The cover art, and the kit style |

The views read the state and call its methods. `Transport` is a pointer and not a
struct by value, as [App Structure](../../docs/wiki/App-Structure.md) suggests for
data, because it is an engine around two players.

## What it teaches

| Topic | How | Where |
|---|---|---|
| The player state | `audio.UsePlayer` inside one custom hook (`useTransport`); a new track is a new source, and `audio.OnEnded` goes to the next | `transport.go` |
| A seek bar that builds nothing | `kit.Slider{ValueSource: tr.Player.CurrentTime, ...}` paints the position, and the elapsed time is an `h.TextFn` of the same value | `card.go` |
| Idle while paused | The only timer exists while it plays | `card.go` |
| Media keys and "now playing" | One `audio.MediaSession` for `audio.UseMediaSession` and `video.UseMediaSession` | `transport.go` |
| Video in the same queue | `video.UsePlayer` and `kit.Video`, with previous and next in its `Action` slot | `transport.go`, `video.go` |
| Your own files | `desktop.OpenFiles` and dropping them on the window; title, artist and cover from the tags (`audio.Open`, `Decoder.Tags`) | `player.go`, `transport.go`, `track.go` |
| Extra button sizes | A copy of the kit style with `transport` and `play` sizes, applied with `kit.StyleProvider` | `theme.go` |
| A dark app | `App.ColorScheme: tela.Dark`, and only theme tokens | `main.go` |

A file that does not play (not audio or video, or a codec that neither
Tela nor the system decodes, such as AAC on a Linux without `ffmpeg`) says so, and the next button goes on.

## The media files

`music/` has six short pieces made for this example, in Opus, MP3, FLAC and Ogg
Vorbis, and `clips/golden-hour.webm` is 12 seconds of VP9 with Opus. All are
synthetic, the project's own and under its license. Make them again (it needs
ffmpeg with libvorbis, libopus, libmp3lame and libvpx-vp9) with:

```sh
CGO_ENABLED=0 go run ./examples/player/gen -o examples/player/music
examples/player/gen/video.sh
```

## Test it

```sh
CGO_ENABLED=0 go test ./examples/player
TELA_UPDATE=1 CGO_ENABLED=0 go test -run 'TestGolden|TestOpenFiles' ./examples/player
```

The tests use telatest's fake sound card, so nothing sounds, and its clock is the
app's (`App.Audio().Sounds()` says what is heard).
