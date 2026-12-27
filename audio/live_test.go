//go:build (linux && !android) || windows

package audio

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/auto"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// The live test (TELA_LIVE=1) plays on a device of the system and listens to
// what it plays: live_<system>_test.go says where.

type liveSound struct {
	device string // "" is the default one
	amp    float64
	rate   int // the device's
	// listen captures what the device plays.
	listen func(drv device.Driver, process func([]float32)) (device.Stream, error)
}

// The sound of the test, whose pitch goes up and down between 300 and 900 Hz, so
// that a few milliseconds of it tell their place.
const liveLength = 3.0

func liveTone(at float64) float64 {
	if at < 0 || at >= liveLength {
		return 0
	}
	return math.Sin(2*math.Pi*600*at + 100*(1-math.Cos(2*math.Pi*3*at)))
}

// ear is what the loopback got: the first channel, and when.
type ear struct {
	amp   float64
	rate  float64
	in    device.Stream
	mu    sync.Mutex
	b     []float32
	marks []mark
}

// mark is a frame and when the device played it.
type mark struct {
	frame int64
	at    time.Time
}

// now is the time on the clock of the streams, which on Windows is finer than
// time.Now.
func (e *ear) now() time.Time {
	p, at, ok := e.in.Position()
	if ok {
		e.marks = append(e.marks, mark{p, at})
	}
	return at
}

// index is the sample that was heard at a time.
func (e *ear) index(at time.Time) int {
	i, _ := slices.BinarySearchFunc(e.marks, at, func(m mark, t time.Time) int { return m.at.Compare(t) })
	m := e.marks[min(i, len(e.marks)-1)]
	return int(m.frame) + int(math.Round(at.Sub(m.at).Seconds()*e.rate))
}

func (e *ear) after(from, to int) time.Duration {
	return time.Duration(float64(to-from) / e.rate * float64(time.Second))
}

// quiet is the first sample from i on with some ms of less than that part of the
// whole volume after it.
func (e *ear) quiet(i int, part float64) int {
	n := int(e.rate / 400) // half a wave of the lowest pitch, and more
	for ; i+n <= len(e.b); i++ {
		if !slices.ContainsFunc(e.b[i:i+n], func(v float32) bool { return math.Abs(float64(v)) > part*e.amp }) {
			return i
		}
	}
	return len(e.b)
}

// place is the place of the sound, in seconds, that is heard at the sample i, if it
// is one near guess, and how alike they are, 1 being the same.
func (e *ear) place(i int, guess float64) (at, like float64) {
	n := int(e.rate / 50)
	if i < 0 || i+n > len(e.b) {
		return 0, 0
	}
	s := e.b[i : i+n]
	for d := -0.15; d < 0.15; d += 0.0001 {
		sum, a, b := 0.0, 1e-30, 1e-30
		for j := 0; j < n; j += 3 {
			x, y := float64(s[j]), liveTone(guess+d+float64(j)/e.rate)
			sum, a, b = sum+x*y, a+x*x, b+y*y
		}
		if l := sum / math.Sqrt(a*b); l > like {
			at, like = guess+d, l
		}
	}
	return at, like
}

func TestLivePlayer(t *testing.T) {
	if os.Getenv("TELA_LIVE") == "" {
		t.Skip("a live test: set TELA_LIVE=1 on a machine with sound")
	}
	on := openLive(t)
	// One that the device plays as it is, and one that the system converts.
	for _, rate := range []int{on.rate, 48000 + 44100 - on.rate} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) { livePlayer(t, on, rate) })
	}
}

func livePlayer(t *testing.T, on liveSound, rate int) {
	const ms = time.Millisecond
	sys := system.New(auto.Open)
	// Before the sink goes away, or the server would move what is left to the
	// speakers.
	defer func() {
		sys.End()
		for end := time.Now().Add(2 * time.Second); sys.Busy() && time.Now().Before(end); {
			time.Sleep(ms)
		}
		time.Sleep(100 * ms)
	}()
	tone := make([]float32, int(liveLength*float64(rate)))
	for i := range tone {
		tone[i] = float32(on.amp * liveTone(float64(i)/float64(rate)))
	}
	var file bytes.Buffer
	e, err := NewEncoder(&file, FLAC, Format{Rate: rate, Channels: 1}, Bits(24))
	if err == nil {
		err = errors.Join(e.Write(tone), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}

	// The app runs on the headless backend, in real time, with the system's
	// sound.
	var p *Player
	var ended bool
	b := headless.New(headless.Options{})
	host, err := core.NewHost(b, core.Options{
		Services: map[any]any{system.Key: sys},
		Root: tela.C(func() tela.Node {
			p = UsePlayer(Bytes(file.Bytes()), OutputDevice(on.device), OnEnded(func() { ended = true }))
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	drv, err := sys.Acquire("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Release()
	if list, err := drv.Devices(); err != nil || on.device != "" && !slices.ContainsFunc(list, func(d Device) bool { return d.ID == on.device }) {
		t.Fatalf("the device is not in %v (%v)", list, err)
	}
	// A loopback may get nothing while nothing plays, so silence does.
	silence, err := drv.OpenOutput(device.Config{Device: on.device, Latency: 50 * ms, Name: "silence", Process: func([]float32) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer silence.Close()
	silence.Start()
	ear := &ear{amp: on.amp}
	channels := 1
	ear.in, err = on.listen(drv, func(s []float32) {
		ear.mu.Lock()
		defer ear.mu.Unlock()
		for i := 0; i < len(s); i += channels {
			ear.b = append(ear.b, s[i])
		}
	})
	if err != nil {
		t.Skipf("nothing to listen with: %v", err)
	}
	defer ear.in.Close()
	channels, ear.rate = ear.in.Format().Channels, float64(ear.in.Format().Rate)
	ear.in.Start()

	until := func(what string, limit time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(limit); ; time.Sleep(2 * ms) {
			b.Wake()
			b.Advance(2 * ms)
			b.Drain(host)
			ear.now()
			if ok() {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waited %v for %s (at %v, error %v)", limit, what, p.Time(), p.Err.Get())
			}
		}
	}
	pass := func(d time.Duration) {
		t.Helper()
		end := time.Now().Add(d)
		until("the time", d+5*time.Second, func() bool { return time.Now().After(end) })
	}
	until("the file", 2*time.Second, func() bool { return p.Duration.Get() == liveLength })
	pass(300 * ms)

	// What Time and CurrentTime said, and when.
	type said struct {
		at        time.Time
		time, now float64
	}
	var all []said
	playing := func(d time.Duration) {
		t.Helper()
		for end := time.Now().Add(d); time.Now().Before(end); {
			pass(10 * ms)
			all = append(all, said{ear.now(), p.Time().Seconds(), p.CurrentTime.Get()})
		}
	}

	type change struct {
		what string
		at   time.Time
		to   float64 // the place after it, -1 for silence
	}
	var changes []change
	did := func(what string, to float64, f func()) {
		changes = append(changes, change{what, ear.now(), to})
		f()
	}
	p.Play()
	until("the sound", 3*time.Second, func() bool { return p.Time() >= 300*ms })
	var tr *track
	p.do(func(t *track) { tr = t })
	playing(400 * ms)
	for i := range 4 {
		did("a pause", -1, p.Pause)
		if !p.Paused.Latest() {
			t.Error("not paused at once")
		}
		pass(250 * ms)
		paused := p.Time()
		pass(50 * ms)
		tr.mu.Lock()
		running := tr.running
		tr.mu.Unlock()
		if now := p.Time(); now != paused || running {
			t.Errorf("paused at %v, and at %v later, running %v", paused, now, running)
		}
		p.Play()
		playing(300*ms + time.Duration(7*i)*ms)
		to := 0.4 + float64(i)*0.37
		did("a seek", to, func() { p.Seek(to) })
		pass(150 * ms)
		playing(150 * ms)
	}
	for i := range 12 { // a drag of the seek bar, as fast as the mouse
		p.Seek(float64(i) / 10)
		pass(time.Duration(5+10*i) * ms)
	}
	if now := p.Time(); now < 1100*ms || now > 1350*ms {
		t.Errorf("at %v after the seeks", now)
	}

	device := max(tr.out.Latency()-tr.conf.latency, 0) // beyond the player's own

	// Half the volume, for a while.
	pass(200 * ms)
	p.SetVolume(0.5)
	pass(250 * ms)
	half := ear.now()
	pass(100 * ms)
	p.SetVolume(1)
	pass(250 * ms)

	// Around, and then to the end.
	p.do(func(t *track) { t.setLoop(true) })
	p.Seek(liveLength - 0.3)
	pass(200 * ms)
	seam := ear.now()
	pass(400 * ms)
	around := said{at: ear.now(), time: p.Time().Seconds()}
	pass(100 * ms)
	if ended || around.time > 1 {
		t.Errorf("after going around, at %v, ended %v", around.time, ended)
	}
	p.do(func(t *track) { t.setLoop(false) })
	p.Seek(liveLength - 0.4)
	until("the end", 2*time.Second, func() bool { return ended })
	over := ear.now()
	if !p.Ended.Latest() || p.Time() != time.Duration(liveLength*float64(time.Second)) {
		t.Errorf("ended %v at %v", p.Ended.Latest(), p.Time())
	}
	pass(300 * ms)
	host.Tree().Unmount()
	ear.in.Stop()

	// What was heard.
	ear.mu.Lock()
	defer ear.mu.Unlock()
	clicks := 0
	most := on.amp*2*math.Pi*900/ear.rate + on.amp/240*(48000/ear.rate) + 0.002*on.amp
	worst := 0.0
	for i := 1; i < len(ear.b); i++ {
		d := math.Abs(float64(ear.b[i] - ear.b[i-1]))
		worst = max(worst, d)
		if d > most {
			if clicks++; clicks < 10 {
				t.Logf("a step of %.4f of the volume at %v", d/on.amp, ear.after(0, i))
			}
		}
	}
	if clicks > 0 {
		t.Errorf("%d clicks", clicks)
	}
	t.Logf("the largest step is %.4f of the volume, and %.4f is the most of the sound and its fades", worst/on.amp, most/on.amp)

	for _, what := range []string{"a pause", "a seek"} {
		var took []time.Duration
		for _, c := range changes {
			if c.what != what {
				continue
			}
			from := ear.index(c.at)
			i := ear.quiet(from, 0.25) // the fade has got there
			took = append(took, ear.after(from, i).Round(ms/10))
			if c.to < 0 {
				if j := ear.quiet(from, 0.001); slices.ContainsFunc(ear.b[j:j+int(ear.rate/10)], func(v float32) bool { return math.Abs(float64(v)) > 0.001*on.amp }) {
					t.Errorf("after a pause there is sound")
				}
				continue
			}
			// 20 ms later the new place is heard, as far from it.
			j := i + int(ear.rate/50)
			if at, like := ear.place(j, c.to+0.02); like < 0.95 || math.Abs(at-c.to-0.02) > 0.006 {
				t.Errorf("after the seek to %.2f, %.4f is heard (%.2f alike), want %.4f", c.to, at, like, c.to+0.02)
			}
		}
		slices.Sort(took)
		t.Logf("%s is heard %v after the call, of which the device and the server take %v", what, took, device.Round(ms/10))
		if took[len(took)-1] > device+50*ms {
			t.Errorf("%s was heard after %v", what, took[len(took)-1])
		}
	}

	lo, hi, oldest := math.Inf(1), math.Inf(-1), 0.0
	checked := 0
	for _, s := range all {
		at, like := ear.place(ear.index(s.at), s.time)
		if like < 0.97 {
			continue // a fade
		}
		checked++
		lo, hi, oldest = min(lo, s.time-at), max(hi, s.time-at), max(oldest, s.time-s.now)
	}
	t.Logf("Time is between %.1f and %.1f ms ahead of what is heard, %d times of %d; CurrentTime at most %.0f ms behind it", lo*1000, hi*1000, checked, len(all), oldest*1000)
	if checked < len(all)/2 || lo < -0.025 || hi > 0.025 || oldest > 0.15 {
		t.Error("the time is not that of what is heard")
	}

	peak := func(from, to int) (v float64) {
		for _, x := range ear.b[from:to] {
			v = max(v, math.Abs(float64(x)))
		}
		return v / on.amp
	}
	i := ear.index(half)
	if v := peak(i, i+int(ear.rate/20)); v < 0.49 || v > 0.51 {
		t.Errorf("at half the volume %.3f is heard", v)
	}
	i = ear.index(seam)
	if j := ear.quiet(i, 0.05); ear.after(i, j) < 300*ms {
		t.Errorf("going around, silence after %v", ear.after(i, j))
	}
	if at, like := ear.place(ear.index(around.at), around.time); like < 0.95 || math.Abs(at-around.time) > 0.025 {
		t.Errorf("after going around %.3f is heard (%.2f alike), and the time is %.3f", at, like, around.time)
	}
	i = ear.quiet(ear.index(over)-int(ear.rate/5), 0.02)
	if d := ear.after(ear.index(over), i); d > 30*ms || d < -100*ms {
		t.Errorf("OnEnded came %v before the silence", d)
	}
}

// TestLiveShortSound plays sounds that end before the server says where its
// stream is, such as the click of a button: each is heard, the first one too.
func TestLiveShortSound(t *testing.T) {
	if os.Getenv("TELA_LIVE") == "" {
		t.Skip("a live test: set TELA_LIVE=1 on a machine with sound")
	}
	const ms = time.Millisecond
	on := openLive(t)
	sys := system.New(auto.Open)
	defer func() {
		sys.End()
		time.Sleep(200 * ms)
	}()
	for _, length := range []time.Duration{10 * ms, 60 * ms, 150 * ms} {
		f := Format{Rate: on.rate, Channels: 1}
		tone := make([]float32, f.Frames(length))
		for i := range tone {
			tone[i] = float32(on.amp * math.Sin(2*math.Pi*600*float64(i)/float64(on.rate)))
		}
		var file bytes.Buffer
		e, err := NewEncoder(&file, WAV, f)
		if err == nil {
			err = errors.Join(e.Write(tone), e.Close())
		}
		if err != nil {
			t.Fatal(err)
		}
		var p *Player
		ended := 0
		b := headless.New(headless.Options{})
		host, err := core.NewHost(b, core.Options{
			Services: map[any]any{system.Key: sys},
			Root: tela.C(func() tela.Node {
				p = UsePlayer(Bytes(file.Bytes()), OutputDevice(on.device), OnEnded(func() { ended++ }))
				return nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		drv, err := sys.Acquire("Tela tests", "dev.telaui.tests")
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		loud := 0 // samples
		channels := 1
		in, err := on.listen(drv, func(s []float32) {
			mu.Lock()
			defer mu.Unlock()
			for i := 0; i < len(s); i += channels {
				if math.Abs(float64(s[i])) > on.amp/10 {
					loud++
				}
			}
		})
		if err != nil {
			t.Skipf("nothing to listen with: %v", err)
		}
		channels = in.Format().Channels
		silence, err := drv.OpenOutput(device.Config{Device: on.device, Latency: 50 * ms, Name: "silence", Process: func([]float32) {}})
		if err != nil {
			t.Fatal(err)
		}
		silence.Start()
		in.Start()
		for i := range 3 {
			mu.Lock()
			loud = 0
			mu.Unlock()
			p.Seek(0)
			p.Play()
			for end := time.Now().Add(700 * ms); time.Now().Before(end); time.Sleep(5 * ms) {
				b.Wake()
				b.Advance(5 * ms)
				b.Drain(host)
			}
			mu.Lock()
			heard := time.Duration(float64(loud) / float64(in.Format().Rate) * float64(time.Second))
			mu.Unlock()
			// A sine is above a tenth of its peak 94% of the time.
			if heard < length*8/10 || ended != i+1 {
				t.Errorf("a sound of %v, time %d: %v of it was heard, ended %d times (error %v)", length, i+1, heard, ended, p.Err.Latest())
			}
		}
		host.Tree().Unmount()
		in.Close()
		silence.Close()
		sys.Release()
	}
}
