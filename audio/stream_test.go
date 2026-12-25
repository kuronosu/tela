package audio_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

func TestOutput(t *testing.T) {
	app := telatest.Mount(t, Div())
	var n float32
	out, err := audio.OpenOutput(audio.StreamOptions{Format: mono, Name: "Synth"}, func(s []float32) {
		for i := range s {
			n++
			s[i] = n / 48000
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	app.ExpectIdle()
	if out.Format() != mono || out.Time() != 0 {
		t.Errorf("format %v, time %v", out.Format(), out.Time())
	}
	if err := out.Start(); err != nil {
		t.Fatal(err)
	}
	if p := app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingSound || !strings.Contains(p[0].What, "Synth") {
		t.Errorf("Pending %v", p)
	}
	app.Advance(100 * time.Millisecond)
	out.Stop()
	app.ExpectIdle()
	app.Advance(time.Second)
	s := app.Audio().Sounds()
	if len(s) != 1 || s[0].Name != "Synth" || s[0].Duration() != 100*time.Millisecond || out.Time() != s[0].Duration() {
		t.Fatalf("%d sounds, the first of %v, Time %v", len(s), s[0].Duration(), out.Time())
	}
	for i, v := range s[0].Samples {
		if v != float32(i+1)/48000 {
			t.Fatalf("sample %d is %v", i, v)
		}
	}
	if out.Underruns() != 0 || out.Latency() <= 0 {
		t.Errorf("%d underruns, latency %v", out.Underruns(), out.Latency())
	}
	if err := errors.Join(out.Flush(), out.Close(), out.Close()); err != nil {
		t.Error(err)
	}
	if err := out.Start(); !errors.Is(err, audio.ErrClosed) {
		t.Errorf("Start after Close: %v", err)
	}
}

func TestStreamsThatCannotOpen(t *testing.T) {
	app := telatest.Mount(t, Div())
	process := func([]float32) {}
	if _, err := audio.OpenOutput(audio.StreamOptions{}, nil); err == nil {
		t.Error("a nil function opens")
	}
	if _, err := audio.OpenOutput(audio.StreamOptions{Format: audio.Format{Channels: 99}}, process); !errors.Is(err, audio.ErrUnsupported) {
		t.Errorf("99 channels: %v", err)
	}
	if _, err := audio.OpenInput(audio.StreamOptions{Device: "speakers"}, process); !errors.Is(err, audio.ErrNoDevice) {
		t.Errorf("a speaker as a microphone: %v", err)
	}
	app.Audio().DenyMicrophone(true)
	if _, err := audio.OpenInput(audio.StreamOptions{}, process); !errors.Is(err, audio.ErrPermission) || !strings.Contains(err.Error(), "privacy settings") {
		t.Errorf("denied: %v", err)
	}
	app.Audio().DenyMicrophone(false)
	in, err := audio.OpenInput(audio.StreamOptions{}, process)
	if err != nil {
		t.Fatal(err)
	}
	in.Close()
}

func TestStreamLosesItsDevice(t *testing.T) {
	app := telatest.Mount(t, Div())
	var got error
	out, err := audio.OpenOutput(audio.StreamOptions{OnError: func(err error) { got = err }}, func([]float32) {})
	if err != nil {
		t.Fatal(err)
	}
	out.Start()
	app.Audio().RemoveDevice("speakers")
	if !errors.Is(got, audio.ErrNoDevice) {
		t.Errorf("OnError got %v", got)
	}
	app.ExpectIdle()
	out.Close()
}

// TestWithoutAnApp: a test that mounts nothing does not reach the devices of
// the machine.
func TestWithoutAnApp(t *testing.T) {
	_, err := audio.OpenOutput(audio.StreamOptions{}, func([]float32) {})
	if !errors.Is(err, audio.ErrNoDevice) || !strings.Contains(err.Error(), "telatest") {
		t.Errorf("OpenOutput: %v", err)
	}
	if _, err := audio.Devices(); !errors.Is(err, audio.ErrNoDevice) {
		t.Errorf("Devices: %v", err)
	}
}

func TestEncoders(t *testing.T) {
	tone := sine(100*time.Millisecond, 440)
	for _, codec := range []audio.Codec{audio.WAV, audio.FLAC} {
		path := filepath.Join(t.TempDir(), "x")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := audio.NewEncoder(f, codec, mono)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(e.Write(tone[:1000]), e.Write(tone[1000:]), e.Close(), e.Close(), f.Close()); err != nil {
			t.Fatal(err)
		}
		if err := e.Write(tone); !errors.Is(err, audio.ErrClosed) {
			t.Errorf("%v: Write after Close: %v", codec, err)
		}
		d, err := audio.Open(audio.File(path))
		if err != nil {
			t.Fatal(err)
		}
		if d.Duration() != 0.1 || d.Format() != mono {
			t.Errorf("%v: %v s of %v", codec, d.Duration(), d.Format())
		}
		got := readAll(t, d)
		for i := range tone {
			if math.Abs(float64(got[i]-tone[i])) > 1.0/32768 {
				t.Fatalf("%v: sample %d is %v, want %v", codec, i, got[i], tone[i])
			}
		}
		d.Close()
	}
	if _, err := audio.NewEncoder(io.Discard, 0, mono); !errors.Is(err, audio.ErrUnsupported) {
		t.Errorf("no codec: %v", err)
	}
	if _, err := audio.NewEncoder(io.Discard, audio.FLAC, mono, audio.Bits(32)); err == nil {
		t.Error("a FLAC of 32 bits")
	}
	e, _ := audio.NewEncoder(io.Discard, audio.WAV, audio.Format{Rate: 48000, Channels: 2})
	if err := e.Write(make([]float32, 3)); err == nil {
		t.Error("a frame and a half is written")
	}
}

func readAll(t testing.TB, d *audio.Decoder) []float32 {
	t.Helper()
	var all []float32
	buf := make([]float32, 1000*d.Format().Channels)
	for {
		n, err := d.Read(buf)
		all = append(all, buf[:n*d.Format().Channels]...)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestRecognize opens a file of every codec, from a source that seeks and from
// one that does not, with and without a tag that is not its own.
// TestWithTags reads back what the encoders write about a file.
func TestWithTags(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 100_001)...)
	for _, tags := range []audio.Tags{
		{},
		{Title: "Take 1"},
		{Title: "Canción", Artist: "Ana & Бор", Album: "Demos", Track: 12, Cover: png},
		{Cover: []byte("\xff\xd8\xffjpeg")},
	} {
		for _, codec := range []audio.Codec{audio.WAV, audio.FLAC} {
			want := tags
			if codec == audio.WAV {
				want.Cover = nil
			}
			var whole, forward bytes.Buffer
			f, err := os.Create(filepath.Join(t.TempDir(), "take"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			for _, w := range []io.Writer{f, &forward} { // one that seeks, and one that does not
				e, err := audio.NewEncoder(w, codec, mono, audio.WithTags(tags))
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(e.Write(ramp(10_000)), e.Close()); err != nil {
					t.Fatal(err)
				}
			}
			f.Seek(0, io.SeekStart)
			io.Copy(&whole, f)
			for _, data := range [][]byte{whole.Bytes(), forward.Bytes()} {
				d, err := audio.NewDecoder(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("%v, %q: %v", codec, tags.Title, err)
				}
				if got := d.Tags(); !reflect.DeepEqual(got, want) {
					t.Errorf("%v: Tags %.60q, want %.60q", codec, fmt.Sprint(got), fmt.Sprint(want))
				}
				s := make([]float32, 20_000)
				if n, _ := d.Read(s); n != 10_000 || math.Abs(float64(s[5000])-0.5) > 1e-4 {
					t.Errorf("%v, %q: %d frames, the one at 5000 is %v", codec, tags.Title, n, s[5000])
				}
			}
		}
	}
	if _, err := audio.NewEncoder(io.Discard, audio.FLAC, mono, audio.WithTags(audio.Tags{Cover: make([]byte, 1<<24)})); err == nil {
		t.Error("a FLAC took a cover of 16 MB, whose block cannot say its size")
	}
}

func TestRecognize(t *testing.T) {
	tag := append([]byte("ID3\x04\x00\x00\x00\x00\x01\x00"), make([]byte, 128)...)
	files := map[string][]byte{
		"made.wav":  encoded(t, audio.WAV, mono, sine(50*time.Millisecond, 440)),
		"made.flac": encoded(t, audio.FLAC, mono, sine(50*time.Millisecond, 440)),
	}
	for _, pattern := range []string{"mp3/testdata/*.mp3", "vorbis/testdata/*.ogg", "opus/testdata/*.opus"} {
		names, _ := filepath.Glob("../internal/audio/" + pattern)
		if len(names) == 0 {
			t.Errorf("no file like %s", pattern)
		}
		for _, name := range names[:min(len(names), 3)] {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			files[filepath.Base(name)] = data
		}
	}
	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			d, err := audio.NewDecoder(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			want := readAll(t, d)
			if len(want) == 0 || math.IsInf(d.Duration(), 0) {
				t.Fatalf("%d samples, %v s", len(want), d.Duration())
			}
			forward, err := audio.NewDecoder(struct{ io.Reader }{bytes.NewReader(data)})
			if err != nil {
				t.Fatal(err)
			}
			if got := readAll(t, forward); !slices.Equal(got, want) {
				t.Errorf("read forward it gives %d other samples, want %d", len(got), len(want))
			}
			if err := forward.Seek(0); !errors.Is(err, audio.ErrNotSeekable) {
				t.Errorf("Seek: %v", err)
			}
			if bytes.HasPrefix(data, []byte("ID3")) {
				return
			}
			for _, r := range []io.Reader{
				bytes.NewReader(append(slices.Clone(tag), data...)),
				struct{ io.Reader }{bytes.NewReader(append(slices.Clone(tag), data...))},
			} {
				d, err := audio.NewDecoder(r)
				if err != nil {
					t.Fatalf("after a tag: %v", err)
				}
				if got := readAll(t, d); !slices.Equal(got, want) {
					t.Errorf("after a tag it gives other samples")
				}
			}
		})
	}
}

func TestNotASound(t *testing.T) {
	for data, want := range map[string]error{
		"": audio.ErrFormat, "R": audio.ErrFormat, "RIFF": audio.ErrFormat,
		"<html><body>404</body></html>":        audio.ErrFormat,
		"MThd\x00\x00\x00\x06":                 audio.ErrUnsupported,
		"FORM\x00\x00\x00\x00AIFF":             audio.ErrUnsupported,
		"\xff\xf1\x50\x80\x00\x1f\xfc":         audio.ErrUnsupported, // AAC
		"ID3\x04\x00\x00\x00\x00\x00\x01":      audio.ErrFormat,
		strings.Repeat("no sound here ", 1000): audio.ErrFormat,
	} {
		for _, r := range []io.Reader{strings.NewReader(data), struct{ io.Reader }{strings.NewReader(data)}} {
			if _, err := audio.NewDecoder(r); !errors.Is(err, want) {
				t.Errorf("%.20q: %v, want %v", data, err, want)
			}
		}
	}
}

// Recorder records while its button is on.
func Recorder(path string, opts audio.StreamOptions) tela.Component {
	return tela.C(func() tela.Node {
		recording, setRecording := tela.UseState(false)
		status, setStatus := tela.UseState("ready")
		tela.UseGo(func(ctx context.Context) {
			if !recording {
				return
			}
			f, err := os.Create(path)
			if err == nil {
				err = errors.Join(audio.Record(ctx, f, audio.WAV, opts, audio.Bits(32)), f.Close())
			}
			if err != nil {
				setStatus.Set(err.Error())
				return
			}
			setStatus.Set("saved")
		}, recording)
		return Div(Button(OnClick(func() { setRecording.Set(!recording) }), Text("Record")), P(Text(status)))
	})
}

func TestRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice.wav")
	app := telatest.Mount(t, Recorder(path, audio.StreamOptions{}))
	voice := sine(700*time.Millisecond, 440)
	app.Click(telatest.ByRole("button", "Record"))
	app.Audio().Speak(voice)
	app.Click(telatest.ByRole("button", "Record"))
	app.ExpectText("saved")
	app.ExpectIdle()

	d, err := audio.Open(audio.File(path))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got := readAll(t, d)
	start := slices.IndexFunc(got, func(v float32) bool { return v != 0 }) - 1
	if start < 0 || len(got) < start+len(voice) || !slices.Equal(got[start:start+len(voice)], voice) {
		t.Errorf("%d samples were recorded, from %d; they are not the %d that were said", len(got), start, len(voice))
	}
}

func TestRecordFails(t *testing.T) {
	dir := t.TempDir()
	app := telatest.Mount(t, Recorder(filepath.Join(dir, "a.wav"), audio.StreamOptions{}))
	app.Audio().DenyMicrophone(true)
	button := telatest.ByRole("button", "Record")
	app.Click(button)
	app.WaitFor("the error", func() bool { return strings.Contains(app.AriaSnapshot(), "does not allow") })
	app.Audio().DenyMicrophone(false)
	app.Click(button)
	app.Click(button)
	app.Audio().Speak(sine(200*time.Millisecond, 440))
	app.Audio().RemoveDevice("microphone")
	app.WaitFor("the error", func() bool { return strings.Contains(app.AriaSnapshot(), "no audio device") })
	d, err := audio.Open(audio.File(filepath.Join(dir, "a.wav")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Duration() < 0.2 {
		t.Errorf("the file has %v s of what was said before", d.Duration())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := audio.Record(ctx, nil, audio.WAV, audio.StreamOptions{}); err != nil {
		t.Errorf("with a context that is done: %v", err)
	}
}

// slowWriter does not write until it is let.
type slowWriter struct {
	bytes.Buffer
	mu sync.Mutex
}

func (w *slowWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Buffer.Write(b)
}

func TestRecordToASlowDisk(t *testing.T) {
	var w slowWriter
	var got atomic.Pointer[error]
	recording := tela.Setter[bool]{}
	app := telatest.Mount(t, tela.C(func() tela.Node {
		on, setOn := tela.UseState(true)
		recording = setOn
		tela.UseGo(func(ctx context.Context) {
			if on {
				err := audio.Record(ctx, &w, audio.WAV, audio.StreamOptions{})
				got.Store(&err)
			}
		}, on)
		return Div()
	}))
	app.Audio().Speak(make([]float32, 4800))
	w.mu.Lock()
	app.Advance(8 * time.Second)
	w.mu.Unlock()
	recording.Set(false)
	app.WaitFor("the end", func() bool { return got.Load() != nil })
	err := *got.Load()
	if err == nil || !strings.Contains(err.Error(), "lost") {
		t.Errorf("Record: %v", err)
	}
	d, err := audio.NewDecoder(&w.Buffer)
	if err != nil {
		t.Fatal(err)
	}
	if n := mono.Duration(int64(len(readAll(t, d)))); n < 8*time.Second || n > 8300*time.Millisecond {
		t.Errorf("the file lasts %v", n)
	}
}

func TestUseDevices(t *testing.T) {
	builds := 0
	app := telatest.Mount(t, tela.C(func() tela.Node {
		builds++
		var names []string
		for _, d := range audio.UseDevices() {
			n := d.ID
			if d.Default {
				n += "*"
			}
			names = append(names, n)
		}
		return P(Text(strings.Join(names, " ")))
	}))
	app.ExpectText("speakers* microphone*")
	app.ExpectIdle()
	if builds != 2 {
		t.Errorf("%d builds", builds)
	}
	app.Audio().AddDevice(audio.Device{ID: "usb", Default: true})
	app.ExpectText("microphone* usb* speakers")
	app.Audio().RemoveDevice("microphone")
	app.ExpectText("usb* speakers")
	d, err := audio.Devices()
	if err != nil || len(d) != 2 || d[0].ID != "usb" || d[0].Format != (audio.Format{Rate: 48000, Channels: 2}) {
		t.Errorf("Devices: %v, %v", d, err)
	}
}
