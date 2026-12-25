package video_test

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/video"
)

// joined is an MP4 of the first second of a file and the second one of another, each with
// its sample entries. A file of the ramp has the frame of the time in both. The boxes of
// the entries that MP4 files have are taken from them (their first of each kind).
func joined(t testing.TB, first, second []byte) []byte {
	t.Helper()
	box := func(typ string, parts ...[]byte) []byte {
		b := slices.Concat(parts...)
		return slices.Concat(binary.BigEndian.AppendUint32(nil, uint32(8+len(b))), []byte(typ), b)
	}
	words := func(v ...uint32) (b []byte) {
		for _, v := range v {
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return b
	}
	type sample struct {
		at    time.Duration // DTS
		cto   time.Duration
		data  []byte
		key   bool
		track int
		entry uint32
		off   uint32
	}
	var all []sample
	var entries [2][]byte
	for i, b := range [][]byte{first, second} {
		d, err := container.Open(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[int]int{}
		for _, tr := range d.Tracks() {
			switch tr.Kind {
			case media.KindVideo:
				kinds[tr.ID] = 0
			case media.KindAudio:
				kinds[tr.ID] = 1
			}
		}
		for {
			p, err := d.ReadPacket()
			if err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			if in := p.PTS >= time.Second; in == (i == 1) {
				all = append(all, sample{p.DTS, p.PTS - p.DTS, p.Data, p.Key, kinds[p.Track], uint32(i + 1), 0})
			}
		}
		for rest := b; ; {
			at := bytes.Index(rest, []byte("stsd"))
			if at < 0 {
				break
			}
			entry := rest[at+12:]
			entry = entry[:binary.BigEndian.Uint32(entry)]
			k := 1
			if slices.Contains([]string{"vp09", "av01", "avc1"}, string(entry[4:8])) {
				k = 0
			}
			entries[k] = append(entries[k], entry...)
			rest = rest[at+4:]
		}
	}
	slices.SortStableFunc(all, func(a, b sample) int { return cmp.Compare(a.at, b.at) })
	var mdat []byte
	for i := range all {
		all[i].off = 12 + 8 + uint32(len(mdat))
		mdat = append(mdat, all[i].data...)
	}
	const scale = 48000
	traks := box("mvhd", words(0, 0, 0, 1000, 2000), make([]byte, 80))
	for k, entry := range entries {
		var stts, ctts, stsc, stsz, stco, stss []byte
		n, keys := uint32(0), uint32(0)
		var own []sample
		for _, s := range all {
			if s.track == k {
				own = append(own, s)
			}
		}
		start := max(-own[0].at, 0)
		ticks := func(s sample) uint32 { return uint32((s.at+start).Seconds()*scale + 0.5) }
		for i, s := range own {
			next := uint32((2*time.Second + start).Seconds() * scale)
			if i+1 < len(own) {
				next = ticks(own[i+1])
			}
			n++
			stts = append(stts, words(1, next-ticks(s))...)
			ctts = append(ctts, words(1, uint32(s.cto.Seconds()*scale+0.5))...)
			stsc = append(stsc, words(n, 1, s.entry)...)
			stsz = append(stsz, words(uint32(len(s.data)))...)
			stco = append(stco, words(s.off)...)
			if s.key {
				keys++
				stss = append(stss, words(n)...)
			}
		}
		handler := []string{"vide", "soun"}[k]
		traks = append(traks, box("trak",
			box("tkhd", words(3, 0, 0, uint32(k+1), 0, 0), make([]byte, 52), words(64<<16, 48<<16)),
			box("edts", box("elst", words(0, 1, 2000, uint32(start.Seconds()*scale+0.5), 1<<16))),
			box("mdia", box("mdhd", words(0, 0, 0, scale, 2*scale, 0)), box("hdlr", words(0, 0), []byte(handler), make([]byte, 13)),
				box("minf", box("stbl", box("stsd", words(0, 2), entry), box("stts", words(0, n), stts),
					box("ctts", words(0, n), ctts), box("stsc", words(0, n), stsc),
					box("stsz", words(0, 0, n), stsz), box("stco", words(0, n), stco), box("stss", words(0, keys), stss)))))...)
	}
	return slices.Concat(box("ftyp", []byte("isom")), words(uint32(8+len(mdat))), []byte("mdat"), mdat, box("moov", traks))
}

func read(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// plays plays an MP4 of joined through its change, around the loop and to places on both
// sides of it, and returns the player.
func plays(t *testing.T, data []byte) *clip {
	t.Helper()
	c := mount(t, video.Bytes(data), []video.PlayerOption{video.Loop(true)})
	c.Play()
	for range 21 {
		c.app.Advance(220 * ms)
		if at := c.Time(); at < 1980*ms { // the first frame may be on screen already
			c.expectFrame(t, "playing", at)
		}
	}
	for _, at := range []float64{1.55, 0.35, 1, 0.95, 1.85} {
		c.Seek(at)
		c.app.Advance(100 * ms)
		c.expectFrame(t, "a seek", c.Time())
	}
	c.Pause()
	for _, at := range []float64{0.45, 1.25, 0.15} {
		c.Seek(at)
		c.app.Advance(50 * ms)
		if got := c.shown(t); got != int(at*10) {
			t.Errorf("paused at %v s: frame %d", at, got)
		}
	}
	c.app.ExpectIdle()
	for _, err := range c.errs {
		t.Error(err)
	}
	return c
}

// An MP4 whose video goes on in another codec, AV1 and then VP9. Its sound does too: Opus,
// and then AAC, which nothing decodes here and is silence.
func TestChangedCodec(t *testing.T) {
	c := plays(t, joined(t, read(t, mp4), read(t, aac)))
	if at := beeps(t, c); !slices.Equal(at, []int{5, 25}) { // around the loop
		t.Errorf("the beeps are at %v tenths of a second", at)
	}
}

// Its sound goes on where the other configuration is of the same format: here one with a
// gain of -6 dB.
func TestChangedSound(t *testing.T) {
	other := read(t, mp4)
	other[bytes.Index(other, []byte("dOps"))+4+8] = 0xfa
	c := plays(t, joined(t, read(t, mp4), other))
	if at := beeps(t, c); !slices.Equal(at, []int{5, 15, 25, 35}) {
		t.Errorf("the beeps are at %v tenths of a second", at)
	}
	s := c.app.Audio().Sounds()[0]
	first, second := s, s
	first.Samples, second.Samples = s.Samples[:s.Format.Rate], s.Samples[s.Format.Rate:2*s.Format.Rate]
	if ratio := second.Peak() / first.Peak(); ratio < 0.45 || ratio > 0.55 {
		t.Errorf("the second beep is %.2f times the first", ratio)
	}
}

// beeps are when the beeps of what the player played by itself start, in tenths of a second.
func beeps(t *testing.T, c *clip) (at []int) {
	t.Helper()
	s := c.app.Audio().Sounds()[0]
	n := s.Format.Rate / 10 * s.Format.Channels
	loud := false
	for i := 0; i < 40 && (i+1)*n <= len(s.Samples); i++ {
		peak := float32(0)
		for _, v := range s.Samples[i*n+n/4 : (i+1)*n-n/4] {
			peak = max(peak, v)
		}
		if peak > 0.1 && !loud {
			at = append(at, i)
		}
		loud = peak > 0.1
	}
	return at
}
