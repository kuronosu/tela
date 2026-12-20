// Command gen composes the six short pieces that examples/player plays, and
// encodes them with ffmpeg. They are original and the project's own (the
// project's license), made of a few oscillators with envelopes: a melody and
// chords for each, a soft beat for some. The generator is deterministic.
//
//	go run ./examples/player/gen -o examples/player/music
//
// It needs ffmpeg with libvorbis, libopus and libmp3lame on the PATH. The
// pieces are written in a mix of formats (Ogg Vorbis, Opus, MP3 and FLAC), so
// that the example plays all of them, with the title and the artist as tags.
// The video of the example, which reuses a piece of Golden Hour, has its own
// command, video.sh, in this folder.
package main

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/kuronosu/tela/audio"
)

const rate = 44100

func main() {
	out := flag.String("o", "music", "the folder for the encoded files")
	keep := flag.String("wav", "", "also keep the WAV files in this folder")
	flag.Parse()
	if err := run(*out, *keep); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(out, keep string) error {
	tmp, err := os.MkdirTemp("", "player-gen")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if keep != "" {
		tmp = keep
	}
	for _, d := range []string{out, tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for _, p := range pieces {
		wav := filepath.Join(tmp, p.slug+".wav")
		samples := p.render()
		fmt.Printf("%-16s %5.1f s  %s\n", p.title, float64(len(samples)/2)/rate, p.codec.ext)
		if err := writeWAV(wav, samples); err != nil {
			return err
		}
		args := append([]string{"-y", "-v", "error", "-i", wav, "-map_metadata", "-1", "-bitexact"}, p.codec.args...)
		args = append(args, "-metadata", "title="+p.title, "-metadata", "artist="+p.artist, "-metadata", "album=Tela examples",
			filepath.Join(out, p.slug+"."+p.codec.ext))
		cmd := exec.Command("ffmpeg", args...)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("ffmpeg for %s: %w (is ffmpeg with libvorbis, libopus and libmp3lame installed?)", p.title, err)
		}
	}
	return nil
}

func writeWAV(path string, samples []float32) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	e, err := audio.NewEncoder(f, audio.WAV, audio.Format{Rate: rate, Channels: 2}, audio.Bits(16))
	if err != nil {
		return err
	}
	return errors.Join(e.Write(samples), e.Close())
}

// codec is how a piece is encoded.
type codec struct {
	ext  string
	args []string
}

var (
	// The files are small, as the example's are: the bitrates are low, and
	// FLAC, which is not lossy, is mono at 11 kHz.
	opus   = codec{"opus", []string{"-c:a", "libopus", "-vbr", "constrained", "-b:a", "28k", "-application", "audio"}}
	vorbis = codec{"ogg", []string{"-c:a", "libvorbis", "-q:a", "0", "-ac", "1"}}
	mp3    = codec{"mp3", []string{"-c:a", "libmp3lame", "-b:a", "32k", "-ac", "1", "-id3v2_version", "3", "-write_id3v1", "0"}}
	flac   = codec{"flac", []string{"-c:a", "flac", "-compression_level", "12", "-ac", "1", "-ar", "11025"}}
)

// piece is a composition: a key, a progression of chords of one bar each, a
// melody of notes in the scale and which voices play.
type piece struct {
	slug, title, artist  string
	codec                codec
	bpm                  float64
	tonic                float64   // MIDI note
	scale                []float64 // semitones of the scale's degrees
	chords               []int     // the scale degree of each bar's chord, repeated
	bars                 int
	melody               []note // one phrase of two bars, repeated; steps are scale degrees
	lead                 voice
	pad, bass, arp, beat bool
	echo, swing          float64
}

// note is a melody note: its scale degree (0 is the tonic's, 7 the octave
// above), its start and length in beats from the phrase's start.
type note struct {
	degree      int
	start, beat float64
}

var (
	minor  = []float64{0, 2, 3, 5, 7, 8, 10}
	major  = []float64{0, 2, 4, 5, 7, 9, 11}
	dorian = []float64{0, 2, 3, 5, 7, 9, 10}
)

var pieces = []piece{
	{
		slug: "midnight-drive", title: "Midnight Drive", artist: "Neon Harbor", codec: opus,
		bpm: 104, tonic: 57, scale: minor, chords: []int{0, 5, 2, 6}, bars: 12,
		melody: []note{{7, 0, 1.5}, {9, 1.5, .5}, {8, 2, 1}, {6, 3, 1}, {7, 4, 1.5}, {4, 5.5, .5}, {6, 6, 2}},
		lead:   pluck, pad: true, bass: true, arp: true, beat: true, echo: .32,
	},
	{
		slug: "paper-planes", title: "Paper Planes", artist: "The Lanterns", codec: mp3,
		bpm: 92, tonic: 60, scale: major, chords: []int{0, 5, 3, 4}, bars: 10,
		melody: []note{{4, 0, 1}, {5, 1, .5}, {4, 1.5, .5}, {2, 2, 1.5}, {1, 3.5, .5}, {2, 4, 1}, {4, 5, 1}, {7, 6, 2}},
		lead:   bell, pad: true, bass: false, arp: true, echo: .4,
	},
	{
		slug: "slow-tide", title: "Slow Tide", artist: "Marlowe", codec: flac,
		bpm: 60, tonic: 50, scale: dorian, chords: []int{0, 3, 6, 4}, bars: 6,
		melody: []note{{4, 1, 2}, {5, 3, 1}, {4, 4, 1}, {2, 5, 3}},
		lead:   bell, pad: true, bass: true, echo: .45,
	},
	{
		slug: "golden-hour", title: "Golden Hour", artist: "Aster & Pine", codec: vorbis,
		bpm: 84, tonic: 55, scale: major, chords: []int{0, 4, 5, 3}, bars: 10,
		melody: []note{{2, 0, 1}, {4, 1, 1}, {5, 2, 1.5}, {4, 3.5, .5}, {2, 4, 1}, {1, 5, 1}, {0, 6, 2}},
		lead:   pluck, pad: true, bass: true, arp: true, echo: .3,
	},
	{
		slug: "static-bloom", title: "Static Bloom", artist: "Okabe", codec: opus,
		bpm: 112, tonic: 52, scale: minor, chords: []int{0, 0, 3, 4}, bars: 12,
		melody: []note{{7, 0, .5}, {9, .5, .5}, {11, 1, 1}, {9, 2, .5}, {7, 2.5, .5}, {4, 3, 1}, {5, 4, 2}, {2, 6, 2}},
		lead:   glass, pad: true, bass: true, arp: true, beat: true, echo: .28,
	},
	{
		slug: "low-orbit", title: "Low Orbit", artist: "Neon Harbor", codec: vorbis,
		bpm: 70, tonic: 42, scale: minor, chords: []int{0, 5, 0, 6}, bars: 8,
		melody: []note{{9, 0, 3}, {8, 3, 1}, {7, 4, 2}, {4, 6, 2}},
		lead:   bell, pad: true, bass: true, echo: .5,
	},
}

// voice is an instrument: the sample of a note at t seconds from its start,
// which lasts for d, at f Hz.
type voice func(t, d, f float64) float64

// env is an attack, a hold at the level that follows, and a release after d.
func env(t, d, attack, release float64) float64 {
	a := math.Min(t/attack, 1)
	if t > d {
		return a * math.Max(1-(t-d)/release, 0)
	}
	return a
}

func sine(f, t float64) float64 { return math.Sin(2 * math.Pi * f * t) }

// pluck is a plucked string: a few harmonics falling at their own speeds.
func pluck(t, d, f float64) float64 {
	return .6*sine(f, t)*math.Exp(-3*t) + .25*sine(2*f, t)*math.Exp(-5*t) + .12*sine(3*f, t)*math.Exp(-7*t)
}

// bell is a soft, bell-like tone: sine partials that are not whole multiples.
func bell(t, d, f float64) float64 {
	return .55*sine(f, t)*math.Exp(-1.6*t) + .2*sine(2.76*f, t)*math.Exp(-3*t) + .1*sine(5.4*f, t)*math.Exp(-5*t) +
		.15*sine(2*f, t)*math.Exp(-2.4*t)
}

// glass is a bright, short tone with a little vibrato.
func glass(t, d, f float64) float64 {
	v := f * (1 + .004*sine(5.5, t))
	return env(t, d, .005, .25) * (.4*sine(v, t) + .18*sine(2*v, t) + .08*sine(3*v, t)) * math.Exp(-1.2*t)
}

// padNote is a warm sustained tone: three slightly detuned voices.
func padNote(t, d, f float64) float64 {
	s := 0.0
	for _, c := range []float64{-.004, 0, .004} {
		g := f * (1 + c)
		s += sine(g, t) + .35*sine(2*g, t) + .12*sine(3*g, t)
	}
	return s / 3 * env(t, d, .45, 1.1)
}

func bassNote(t, d, f float64) float64 {
	return (sine(f, t) + .35*sine(2*f, t) + .1*sine(3*f, t)) * env(t, d, .01, .12) * math.Exp(-.9*t)
}

func hz(midi float64) float64 { return 440 * math.Pow(2, (midi-69)/12) }

// degree returns the MIDI note of a scale degree (negative ones and those past
// the octave go down and up an octave each seven).
func (p piece) degree(d int) float64 {
	oct := d / 7
	if d%7 < 0 {
		oct--
	}
	return p.tonic + 12*float64(oct) + p.scale[(d%7+7)%7]
}

// bus is a stereo buffer.
type bus struct{ l, r []float64 }

func newBus(n int) *bus { return &bus{make([]float64, n), make([]float64, n)} }

// play mixes a note of the voice into the bus, at a place between the speakers
// (-1 is left, 1 right).
func (b *bus) play(v voice, at, d, f, gain, pan float64) {
	start := int(at * rate)
	n := int((d + 2.5) * rate)
	gl, gr := gain*math.Sqrt((1-pan)/2), gain*math.Sqrt((1+pan)/2)
	for i := 0; i < n && start+i < len(b.l); i++ {
		if start+i < 0 {
			continue
		}
		s := v(float64(i)/rate, d, f)
		b.l[start+i] += s * gl
		b.r[start+i] += s * gr
	}
}

func (p piece) render() []float32 {
	rng := rand.New(rand.NewSource(int64(len(p.slug)*7919 + int(p.bpm))))
	beat := 60 / p.bpm
	bar := 4 * beat
	total := float64(p.bars)*bar + 3 // a tail for the echo
	dry, wet := newBus(int(total*rate)), newBus(int(total*rate))
	for b := 0; b < p.bars; b++ {
		t0 := float64(b) * bar
		root := p.chords[b%len(p.chords)]
		chord := []int{root, root + 2, root + 4}
		if p.pad {
			for i, d := range chord {
				dry.play(padNote, t0, bar+.2, hz(p.degree(d)+12*float64(min(i, 1)-1)), .13, float64(i-1)*.5)
			}
		}
		if p.bass {
			f := hz(p.degree(root) - 24)
			if p.beat {
				for i := 0; i < 8; i++ {
					at, d := t0+float64(i)*beat/2, beat/2
					if i%4 == 3 {
						f2 := hz(p.degree(root+4) - 24)
						dry.play(bassNote, at, d, f2, .3, 0)
						continue
					}
					dry.play(bassNote, at, d, f, .3, 0)
				}
			} else {
				dry.play(bassNote, t0, bar, f, .3, 0)
			}
		}
		if p.arp {
			for i := 0; i < 8; i++ {
				d := chord[(i*2)%3] + 7*(i/6)
				pan := math.Sin(float64(i) * 1.1)
				wet.play(pluck, t0+float64(i)*beat/2+p.swing*float64(i%2), beat, hz(p.degree(d)+12), .11, pan*.7)
			}
		}
		if p.beat {
			for i := 0; i < 4; i++ {
				dry.play(kick, t0+float64(i)*beat, .3, 0, .42, 0)
				wet.play(hat(rng.Int63()), t0+float64(i)*beat+beat/2, .05, 0, .07, .3)
			}
		}
	}
	// The melody starts after the first two bars and plays in phrases of two.
	for k := 2; k+2 <= p.bars; k += 2 {
		for _, n := range p.melody {
			at := float64(k)*bar + n.start*beat
			if at+n.beat*beat > float64(p.bars)*bar {
				continue
			}
			up := 0
			if k%4 == 0 && n.degree < 5 {
				up = 7 // the second time round, higher
			}
			wet.play(p.lead, at, n.beat*beat, hz(p.degree(n.degree+up)+12), .24, .15)
		}
	}
	// Echo of the wet bus, bouncing between the speakers, and a short diffusion.
	delay := int(beat * .75 * rate)
	for i := delay; i < len(wet.l); i++ {
		wet.r[i] += wet.l[i-delay] * p.echo
		wet.l[i] += wet.r[i-delay] * p.echo * .9
	}
	out := make([]float32, 2*len(dry.l))
	peak := 0.0
	l, r := make([]float64, len(dry.l)), make([]float64, len(dry.l))
	for i := range l {
		l[i], r[i] = dry.l[i]+wet.l[i], dry.r[i]+wet.r[i]
		peak = math.Max(peak, math.Max(math.Abs(l[i]), math.Abs(r[i])))
	}
	// Level it to a quarter of the scale from a peak, and soften the ends.
	gain := 0.5 / peak
	fade := int(.05 * rate)
	for i := range l {
		g := gain
		if i < fade {
			g *= float64(i) / float64(fade)
		}
		if j := len(l) - i; j < int(1.5*rate) {
			g *= float64(j) / (1.5 * rate)
		}
		out[2*i], out[2*i+1] = float32(l[i]*g), float32(r[i]*g)
	}
	// Trim to the music and its tail: the silence after the echo goes.
	end := len(l)
	for end > 0 && math.Abs(l[end-1]*gain) < 1e-4 {
		end--
	}
	return out[:2*end]
}

// kick is a soft bass drum: a sine that falls from 120 to 45 Hz.
func kick(t, d, _ float64) float64 {
	phase := 2 * math.Pi * (45*t + 75*(1-math.Exp(-30*t))/30)
	return math.Sin(phase) * math.Exp(-9*t)
}

// hat is a short burst of noise, high-passed by taking the difference of
// samples, made from a seed so that each is its own.
func hat(seed int64) voice {
	rng := rand.New(rand.NewSource(seed))
	prev := 0.0
	return func(t, d, _ float64) float64 {
		x := rng.Float64()*2 - 1
		y := x - prev
		prev = x
		return y * math.Exp(-60*t)
	}
}
