package audio_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// exampleT stands in for the *testing.T that examples do not have.
type exampleT struct {
	testing.TB // nil: the methods telatest uses are below
	cleanups   []func()
}

func (e *exampleT) Helper()                      {}
func (e *exampleT) Name() string                 { return "example" }
func (e *exampleT) Cleanup(f func())             { e.cleanups = append(e.cleanups, f) }
func (e *exampleT) Logf(string, ...any)          {}
func (e *exampleT) Errorf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }
func (e *exampleT) Fatalf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }
func (e *exampleT) Failed() bool                 { return false }
func (e *exampleT) close() {
	for i := len(e.cleanups) - 1; i >= 0; i-- {
		e.cleanups[i]()
	}
}

// tone is a WAV file of a tone, in place of a file of the app's.
func tone(seconds float64) []byte {
	format := audio.Format{Rate: 48000, Channels: 1}
	samples := make([]float32, int(seconds*48000))
	for i := range samples {
		samples[i] = float32(0.2 * math.Sin(2*math.Pi*440*float64(i)/48000))
	}
	var b bytes.Buffer
	e, err := audio.NewEncoder(&b, audio.WAV, format)
	if err == nil {
		err = errors.Join(e.Write(samples), e.Close())
	}
	if err != nil {
		panic(err)
	}
	return b.Bytes()
}

// clock writes seconds as 1:05.
func clock(s float64) string { return fmt.Sprintf("%d:%02d", int(s)/60, int(s)%60) }

// A player with a seek bar. The bar and the time read CurrentTime in closures,
// so they move without building anything.
func ExampleUsePlayer() {
	t := &exampleT{}
	defer t.close()
	song := audio.Bytes(tone(90))

	player := func() tela.Node {
		p := audio.UsePlayer(song)
		bar := tela.UseElementRef()
		width := tela.UseSize(bar)
		played := func() float64 { return p.CurrentTime.Get() / max(p.Duration.Get(), 1) }

		label := "Pause"
		if p.Paused.Get() {
			label = "Play"
		}
		return Div(Class("flex items-center gap-3 p-4"),
			Button(OnClick(p.Toggle), Text(label)),
			Div(Ref(bar), Class("h-2 flex-1 rounded-full bg-muted"),
				Role("slider"), AriaLabel("Position"), AriaValueNowFn(p.CurrentTime.Get),
				OnPointerDown(func(e tela.PointerEvent) {
					p.Seek(float64(e.LocalX/width.Get().Width) * p.Duration.Get())
				}),
				Div(Class("h-full rounded-full bg-primary"),
					Style(tela.WidthFn(func() float32 { return width.Get().Width * float32(played()) })))),
			Span(TextFn(func() string { return clock(p.CurrentTime.Get()) + " / " + clock(p.Duration.Get()) })))
	}

	app := telatest.MountFunc(t, player, telatest.Size(400, 60))
	app.ExpectText("0:00 / 1:30")
	app.Click(telatest.ByRole("button", "Play"))
	app.Advance(5 * time.Second)
	app.ExpectText("0:05 / 1:30")
	app.Click(telatest.ByRole("slider", "Position")) // the middle of it
	app.Advance(2 * time.Second)
	app.ExpectText("0:47 / 1:30")
	fmt.Println(app.Audio().Sounds()[0].Playing)
	// Output: true
}

// A queue that starts silent. A song that is chosen, and the one after a song
// that ends, is another turn, and the effect of the turn plays it, also when it is
// the same song again. The effect is after UsePlayer, which has loaded the source
// by then.
func ExampleUsePlayer_queue() {
	t := &exampleT{}
	defer t.close()
	songs := []audio.Source{audio.Bytes(tone(3)), audio.Bytes(tone(2)), audio.Bytes(tone(2))}

	queue := func() tela.Node {
		type turn struct{ song, n int } // n counts them, 0 before the first
		now, setNow := tela.UseState(turn{})
		play := func(song int) { setNow.Set(turn{song % len(songs), now.n + 1}) }

		p := audio.UsePlayer(songs[now.song], audio.OnEnded(func() { play(now.song + 1) }))
		tela.UseEffectDo(func() {
			if now.n > 0 {
				p.Seek(0) // the same song may be playing
				p.Play()
			}
		}, now.n)

		return Div(Map([]int{0, 1, 2}, func(i int) tela.Node {
			return Button(Key(i), OnClick(func() { play(i) }), Textf("Song %d", i+1))
		}), P(Textf("Song %d, paused: %v", now.song+1, p.Paused.Get())))
	}

	app := telatest.MountFunc(t, queue)
	app.ExpectText("Song 1, paused: true")
	app.Click(telatest.ByRole("button", "Song 2"))
	app.ExpectText("Song 2, paused: false")
	app.Advance(2500 * time.Millisecond)
	app.ExpectText("Song 3, paused: false") // the same sound as the second
	app.Advance(2 * time.Second)
	app.ExpectText("Song 1, paused: false")
	fmt.Println(len(app.Audio().Sounds()), "streams")
	// Output: 2 streams
}

// A synthesizer: the notes are made as they are heard.
func ExampleOpenOutput() {
	t := &exampleT{}
	defer t.close()

	var pressed atomic.Bool // what the window tells the sound
	synth := func() tela.Node {
		tela.UseGo(func(ctx context.Context) {
			const rate = 48000
			var phase, level float64
			out, err := audio.OpenOutput(audio.StreamOptions{
				Name:   "Synthesizer",
				Format: audio.Format{Rate: rate, Channels: 1},
			}, func(samples []float32) {
				want := 0.0
				if pressed.Load() {
					want = 0.3
				}
				for i := range samples {
					level += (want - level) / 200 // in some milliseconds, not at once
					samples[i] = float32(level * math.Sin(phase))
					phase = math.Mod(phase+2*math.Pi*440/rate, 2*math.Pi)
				}
			})
			if err != nil {
				return // there is no sound in this computer
			}
			defer out.Close()
			out.Start()
			<-ctx.Done()
		}, tela.Once)
		return Button(Text("A4"),
			OnPointerDown(func() { pressed.Store(true) }),
			OnPointerUp(func() { pressed.Store(false) }))
	}

	app := telatest.MountFunc(t, synth)
	heard := func() float64 {
		app.Advance(100 * time.Millisecond)
		s := app.Audio().Sounds()[0].Samples
		return telatest.Sound{Samples: s[len(s)-2400:]}.Peak()
	}
	app.WaitFor("the stream", func() bool { return len(app.Audio().Sounds()) == 1 })
	fmt.Printf("%.1f\n", heard())
	pressed.Store(true)
	fmt.Printf("%.1f\n", heard())
	pressed.Store(false)
	fmt.Printf("%.1f\n", heard())
	// Output:
	// 0.0
	// 0.3
	// 0.0
}

// A recorder: the goroutine that records ends, and finishes its file, when the
// button changes the state that it depends on.
func ExampleRecord() {
	t := &exampleT{}
	defer t.close()
	dir, err := os.MkdirTemp("", "voice")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "note.flac")

	recorder := func() tela.Node {
		recording, setRecording := tela.UseState(false)
		status, setStatus := tela.UseState("")
		tela.UseGo(func(ctx context.Context) {
			if !recording {
				return
			}
			f, err := os.Create(path)
			if err == nil {
				err = errors.Join(audio.Record(ctx, f, audio.FLAC, audio.StreamOptions{}), f.Close())
			}
			switch {
			case errors.Is(err, audio.ErrPermission):
				setStatus.Set("Allow the microphone in the system's settings")
			case err != nil:
				setStatus.Set(err.Error())
			default:
				setStatus.Set("Saved")
			}
		}, recording)
		label := "Record"
		if recording {
			label = "Stop"
		}
		return Div(Button(OnClick(func() { setRecording.Set(!recording) }), Text(label)), P(Text(status)))
	}

	app := telatest.MountFunc(t, recorder)
	app.Click(telatest.ByRole("button", "Record"))
	app.Audio().Speak(make([]float32, 3*48000))
	app.Click(telatest.ByRole("button", "Stop"))
	app.ExpectText("Saved")

	note, err := audio.Open(audio.File(path))
	if err != nil {
		panic(err)
	}
	defer note.Close()
	fmt.Printf("%.0f s at %d Hz\n", note.Duration(), note.Format().Rate)
	// Output: 3 s at 48000 Hz
}

// The waveform of a file, from its samples.
func ExampleOpen() {
	d, err := audio.Open(audio.Bytes(tone(1)))
	if err != nil {
		panic(err)
	}
	defer d.Close()

	channels := d.Format().Channels
	block := make([]float32, 480*channels) // a column of the drawing: 10 ms
	var peaks []float32
	for {
		n, err := d.Read(block)
		if err != nil { // io.EOF at the end
			break
		}
		var peak float32
		for _, s := range block[:n*channels] {
			peak = max(peak, s, -s)
		}
		peaks = append(peaks, peak)
	}
	fmt.Printf("%d columns, the loudest at %.1f\n", len(peaks), peaks[0])
	// Output: 100 columns, the loudest at 0.2
}
