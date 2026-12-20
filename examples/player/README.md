# player

A music and video player built on package `kit` that plays real sound with package `audio` and video with package `video`: a card with cover art, title, artist, a seek bar (`kit.Slider`) with elapsed and total time, previous / play-pause / next buttons (`kit.Button` with a `kit.Tooltip`), a mute `kit.Toggle` with a volume `kit.Slider`, and a queue of tracks in a `kit.Card` (from the `lg` breakpoint, 1024 px, up). A video shows its picture in the main area, with the controls of `kit.Video`.

It starts paused: an example does not make a sound by itself. Press play, click a row of the queue, or use the media keys of the keyboard.

## The music

Six short pieces (27 to 31 seconds, 700 KB in all), composed for this example and **the project's own, under its license** (the fictional titles and artists are made up too). They are in `music/`, embedded with `go:embed`, one in each of the formats that `audio` plays so that the example shows them all: Opus (Midnight Drive, Static Bloom), MP3 (Paper Planes), FLAC (Slow Tide) and Ogg Vorbis (Golden Hour, Low Orbit). The title and the artist are in their tags, and the queue reads them from there (`audio.Open`, `Decoder.Tags`), as it does for the files of the user's.

`gen/` composed them: a synthesizer of a few oscillators with envelopes (a pad, a bass, an arpeggio, a plucked or bell-like lead, and a soft beat for some), a melody and chords for each, an echo, writing WAV with `audio.NewEncoder`. It encodes them with ffmpeg (with libvorbis, libopus and libmp3lame) and is deterministic. To make them again:

```
CGO_ENABLED=0 go run ./examples/player/gen -o examples/player/music
```

## The video

One piece of video, `clips/golden-hour.webm`: twelve bars that move with a sine over a gradient, 640x360, 24 frames a second, 12 seconds, VP9 with Opus (130 KB). It is the project's own: the picture comes from ffmpeg's synthetic sources only (`gradients`, `drawbox`), and the sound is a piece of Golden Hour re-encoded. `gen/video.sh` has the exact ffmpeg command, and makes the same file again (`examples/player/gen/video.sh`).

It is the seventh track of the queue. Selecting it swaps the card for the theater: `kit.Video{Player: tr.Video}` over the `video.Player` that `useTransport` makes next to the audio one (`video.UsePlayer`; the one that the selected track does not use has no source and does nothing), with the previous and next buttons in the bar's `Action` slot. The bar hides while it plays and the pointer rests; the seek bar, the time and the buffering follow the player without building. Volume and mute go from one player to the other when the track changes. The files that you open or drop are tried with `audio.Open` first, and one that is a video (`audio.ErrUnsupported` for a WebM, Matroska or MP4) joins the queue as a video and learns its length when it plays; one with a codec that Tela does not play (H.264) says so in the picture's error panel, with "Try again".

The system's media controls and the media keys are the music's only: `audio.UseMediaSession` takes an `*audio.Player`, so a video does not show in them. (The keyboard of `kit.Video` has its own keys: Space or K, the arrows, J and L, M and F.)

## Your files

The "Open files" button (a `desktop.OpenFiles` dialog) adds files to the queue, and so does dropping them on the window (a ring shows that the drag is accepted). Each shows the title, artist and cover of its tags and its length; a file with no tags is called by its name. A file that does not play (not music, or AAC, which `audio` does not decode) says so in the card, and the next button goes on. The system's "now playing" shows the cover of the file, or a gradient for the pieces.

## The point: the seek bar and the audio package

The point of the example is still the **seek bar**. The `audio.Player` sets its `CurrentTime` ten times a second while it plays, and nothing is built on a tick:

- `Transport` (see `transport.go`) is the state of the player: the queue, the selected track and the `audio.Player` that `audio.UsePlayer` returns, made by the custom hook `useTransport`. A new track is a new source for `UsePlayer`, which loads it; `audio.OnEnded` goes on to the next one.
- The seek bar is `kit.Slider{ValueSource: tr.Player.CurrentTime, Max: duration, Step: 1, OnValueChange: tr.SeekTo}`. `ValueSource` makes the slider follow a `tela.Value`: its knob and range read it in paint-phase closures, so a tick repaints them and builds nothing, and a drag stores each position by seeking the player (`TestSeekDoesNotBuild`, `TestSecondsOnlyBuild`, `TestProgressAdvancesWithoutBuilding`).
- The elapsed time is a `TextFn` of `CurrentTime`: it builds nothing, and its paragraph is laid out only when its text changes, once a second (see `TestProgressAdvancesWithoutBuilding`).
- `Beat` counts the seconds that it has played, in a timer (`Pulse`) that only exists while it plays, so a paused player runs nothing (`TestPlayAndPause` checks it with `ExpectIdle`). The `SeekBar` component builds on it, once a second, so that `aria-valuenow` is never more than a second old.
- The volume and the mute are the player's (`SetVolume`, `SetMuted`); an error (`Player.Err`) is shown in the card.
- `audio.UseMediaSession` shows the track (title, artist, cover, position) in the system's media controls and makes play, pause, next, previous and seeking work from the keyboard's media keys and the shell's player widget.

The look: kit's default style with the dark color scheme forced by `App.ColorScheme` (a player is a dark app), so every color is a token (`bg-card`, `text-muted-foreground`, `bg-primary` for the range and the play button). The transport buttons are `kit.Button`s in two extra sizes, `transport` and `play`, added to a copy of the style (`playerStyle`, a recipe edit applied with `kit.StyleProvider`), with filled Lucide icons (`icons/`, generated by `tela icons gen`). The cover art, the violet accents and the glow behind the cards are the example's own. The cover shrinks with the window height (`size-[clamp(96px,calc(100vh-356px),332px)]`), so the controls stay visible down to about 700x440.

## Run it

- In a window: `CGO_ENABLED=0 go run ./examples/player` (1280x800).
- Without a window: `CGO_ENABLED=0 go run ./cmd/tela snapshot --size 1280x800 --scale 2 -o player.png ./examples/player` (the preview is fourteen seconds into the first track, paused; `--preview Video` is four seconds into the video; the theme and the dark scheme come from `var App`).
- Tests: `CGO_ENABLED=0 go test ./examples/player`. The app runs on telatest's fake sound card, whose clock is the app's, so what is heard follows the buttons (`App.Audio().Sounds()`) and nothing sounds outside. They check the six formats play (`video_test.go` has the video: the picture, its sound, the controls, the turns with the music, files of the user's),  the progress, pause (no frames and nothing pending while paused), next/previous/queue, seeking by click, drag and keyboard, the end of a track, the volume and mute (by what is heard), the media session and the media keys, opening and dropping files (with a cover, and one that does not play), the tooltips, the sound ending with the player, the aria snapshot (`testdata/player.aria.yml`), the damage of a tick, and the goldens (`testdata/player_x1.png`, `player_x2.png`, `player_playing.png`, `player_added.png`, `player_video_*.png`; regenerate with `TELA_UPDATE=1 CGO_ENABLED=0 go test -run 'TestGolden|TestOpenFiles' ./examples/player`).
