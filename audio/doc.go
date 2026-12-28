// Package audio plays and records sound: music and effects
// from files, samples made as they are heard, and the microphone. It plays on
// PipeWire or PulseAudio on Linux, on WASAPI on Windows, on CoreAudio on macOS,
// on the Web Audio API in a browser and, as an experiment, on Android and iOS,
// without cgo.
//
// # Playing
//
// [UsePlayer] returns a player of a source, with the names and the rules of
// HTML's audio element. A source is a file of tela.Assets ([Path]), of any
// file system ([FS]) or of the computer ([File]), data in memory ([Bytes]), or a
// stream that is read once ([Stream]), or a radio ([Live]).
//
//	func Song() tela.Node {
//	    p := audio.UsePlayer(audio.Path("sounds/intro.ogg"))
//	    label := "Pause"
//	    if p.Paused.Get() {
//	        label = "Play"
//	    }
//	    return Div(
//	        Button(OnClick(p.Toggle), Text(label)),
//	        TextFn(func() string { return fmt.Sprintf("%.0f s", p.CurrentTime.Get()) }))
//	}
//
// Its state is in [tela.Value] fields, so that what shows the time changes
// without building the component: read CurrentTime in an h.TextFn or a style
// function, and Paused or Err in the build. A sound without a picture, such as
// the click of a button, is a player too: Seek(0) and Play.
//
// WAV, FLAC, MP3 (and MPEG Layers I and II), Ogg Vorbis and Ogg Opus play, and AAC
// (.m4a, .aac) with the decoder of the system: on Windows, where an N edition needs
// its Media Feature Pack, on Linux, where the ffmpeg program has to be installed, on
// macOS, in a browser and on a phone. What does not play, as WMA, is [ErrUnsupported].
// The format is recognized by the content of the file.
//
// # Media keys
//
// [UseMediaSession] shows what a player plays in the system's "now playing" (the
// shell's media controls, the lock screen) and makes the media keys work: play,
// pause, stop, seek, next and previous. The title, artist and cover come from the
// file's [Tags], or from the app.
//
//	audio.UseMediaSession(p, audio.MediaSession{OnNext: next, OnPrevious: prev})
//
// A video has the same, with video.UseMediaSession.
//
// # Samples
//
// [OpenOutput] calls a function that makes the samples, for a synthesizer, a
// game's engine or a mixer, and [OpenInput] gives what the microphone hears to
// one. Both open on the device's own format and with its lowest latency unless
// [StreamOptions] says otherwise. [Open] and [NewDecoder] read the samples of a
// file, and [NewEncoder] writes one, as [WAV] or [FLAC].
//
// [Record] writes what the microphone hears to a file, on a goroutine of
// tela.UseGo.
//
// # Devices
//
// [UseDevices] lists the speakers and microphones, and builds the component
// again when they change. What names no device follows the default one when the
// user changes it, and one whose device goes away goes on in the default one.
//
// The system mixes the streams of every app and converts the samples to the
// device's format. Each player and stream has its own volume in the system's
// mixer, with its name.
//
// # Latency
//
// An [Output] that asks for the lowest latency gets about 16 ms on PipeWire, two
// periods of 10 ms and what the device takes on Windows, and some 20 ms on macOS,
// and goes up if the machine does not keep up. A player asks for 100 ms, which
// wakes the computer less.
//
// In a browser the samples come from the app's own thread, so they are given
// ahead: 80 ms to an Output that asks for the lowest latency, and half a second
// to a player, which a long frame does not cut. They play in an AudioWorklet
// where the browser and the page have it, and in the other nodes of Web Audio
// elsewhere, where a change of volume is heard 60 ms later and not 10.
//
// Pausing and seeking do not wait for what was buffered: it is replaced, and the
// change is heard 30 to 40 ms later on all of them, plus what the device takes,
// which is a lot over Bluetooth or a remote desktop. A short fade avoids the click
// of a sound that is cut.
//
// # On a phone (experimental)
//
// The phone decides who sounds. During a call, or with the app in the
// background, a sound waits with its position still, and then goes on. When the
// headphones are taken out, or another app plays, a [Player] pauses, as the
// user expects, without an error, and Play goes on from there. What plays here
// stops the music of other apps.
//
// AAC plays with the phone's decoder, packet by packet, also from a [Stream]:
// AAC-LC, and HE-AAC where the phone takes it.
//
// # In a browser
//
// A page may sound once the user clicked, tapped or pressed a key in it. What
// plays before, with [Autoplay] for example, waits for that with its position
// still, and is not an error. The microphone needs a page over https or on
// localhost ([ErrNoDevice] elsewhere) and the user's permission
// ([ErrPermission]), and [OpenInput] and [Record] wait for the answer, so they go
// on a goroutine: in an event handler they would stop the page. A page plays on
// the browser's default output; Chromium's browsers list the others once the
// user allowed a microphone, and only they play on one.
//
// AAC plays with the browser's decoder: packet by packet on a page from
// https or localhost. Elsewhere, and in a browser without WebCodecs' AudioDecoder,
// a file is decoded whole when it is opened, which is for up to 256 MB of
// samples (11 minutes in stereo at 48 kHz) and not for a [Stream] or a [Live]. A longer one,
// and a browser that has no AAC, are [ErrUnsupported], with the reason.
//
// # What it costs
//
// A paused player runs nothing: no goroutine, no timer, no frame. One that
// plays decodes ahead on a goroutine, and sets CurrentTime ten times a second.
// The connection to the sound server opens with the first sound, and closes
// some seconds after the last. This package and its decoders add about
// 1.7 MB to the binary of an app.
//
// # tela dev and tests
//
// A reload of tela dev goes on with what plays, where it was, if its source is
// the same.
//
// An app that telatest mounts plays on a speaker and a microphone of its own,
// which the test looks at and whose time is the app's clock: see App.Audio. In a
// test that mounts none, nothing opens the machine's devices.
package audio
