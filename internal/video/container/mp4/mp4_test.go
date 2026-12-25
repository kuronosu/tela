package mp4_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/container/internal/probetest"
	"github.com/kuronosu/tela/internal/video/container/mp4"
	"github.com/kuronosu/tela/internal/video/media"
)

// video is n frames of 40 ms at a time scale of 1000, a key frame every 10.
func video(id uint32, n int) *mtrack {
	t := &mtrack{id: id, handler: "vide", timescale: 1000, lang: "eng", tkW: 128, tkH: 48,
		entry: visual("vp09", 64, 48, vpcC()), duration: uint64(40 * n)}
	for i := range n {
		t.samples = append(t.samples, msample{data: bytes.Repeat([]byte{byte(id), byte(i)}, 5+i%7), dur: 40, key: i%10 == 0})
	}
	return t
}

// sound is n Opus packets of 20 ms, whose first 312 samples are skipped.
func sound(id uint32, n int) *mtrack {
	t := &mtrack{id: id, handler: "soun", timescale: 48000, noCtts: true, noStss: true,
		entry: audio("Opus", 2, 48000, dOps(2, 312)), edits: []edit{{0, 312}}, duration: uint64(960 * n)}
	for i := range n {
		t.samples = append(t.samples, msample{data: bytes.Repeat([]byte{byte(id), byte(i)}, 3+i%5), dur: 960, key: true})
	}
	return t
}

// expect is what the demuxer should return for t: the time of each sample.
func expect(t *mtrack) []media.Packet {
	var mediaTime int64
	var empty time.Duration
	for _, e := range t.edits {
		if e.mediaTime == -1 {
			empty += time.Duration(e.dur) * time.Millisecond // movie scale 1000
			continue
		}
		mediaTime = e.mediaTime
		break
	}
	at := func(v int64) time.Duration {
		return time.Duration(v-mediaTime)*time.Second/time.Duration(t.timescale) + empty
	}
	var out []media.Packet
	var dts int64
	for _, s := range t.samples {
		cto := int64(s.cto)
		if t.noCtts {
			cto = 0
		}
		out = append(out, media.Packet{
			Track: int(t.id), PTS: at(dts + cto), DTS: at(dts),
			Duration: time.Duration(s.dur) * time.Second / time.Duration(t.timescale),
			Key:      s.key || t.noStss, Data: s.data,
		})
		dts += int64(s.dur)
	}
	return out
}

func open(t *testing.T, b []byte) media.Demuxer {
	t.Helper()
	d, err := mp4.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// same compares packets, ignoring the order of tracks: each track's own
// order must match.
func same(t *testing.T, got []media.Packet, want ...[]media.Packet) {
	t.Helper()
	byTrack := map[int][]media.Packet{}
	for _, p := range got {
		byTrack[p.Track] = append(byTrack[p.Track], p)
	}
	for _, w := range want {
		if len(w) == 0 {
			continue
		}
		g := byTrack[w[0].Track]
		if len(g) != len(w) {
			t.Errorf("track %d: %d packets, want %d", w[0].Track, len(g), len(w))
		}
		for i := range min(len(g), len(w)) {
			if g[i].PTS != w[i].PTS || g[i].DTS != w[i].DTS || g[i].Duration != w[i].Duration ||
				g[i].Key != w[i].Key || !bytes.Equal(g[i].Data, w[i].Data) {
				t.Errorf("track %d packet %d: %v %v %v key %v %x, want %v %v %v key %v %x", w[0].Track, i,
					g[i].PTS, g[i].DTS, g[i].Duration, g[i].Key, g[i].Data,
					w[i].PTS, w[i].DTS, w[i].Duration, w[i].Key, w[i].Data)
				return
			}
		}
	}
}

// inFileOrder checks that the packets come as their data sits in b.
func inFileOrder(t *testing.T, b []byte, ps []media.Packet) {
	t.Helper()
	last := -1
	for i, p := range ps {
		at := bytes.Index(b[max(last, 0):], p.Data)
		if at < 0 {
			t.Fatalf("packet %d is not after the one before", i)
		}
		last += at + 1
	}
}

func TestProgressive(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	v.samples[3].cto, v.samples[4].cto = 80, -40 // reordered, as B frames
	v.cttsV1 = true
	m := &movie{tracks: []*mtrack{v, a}, timescale: 1000, duration: 1200,
		udta: ilst(item("\xa9nam", "A title"), item("\xa9ART", "An artist"),
			box("trkn", box("data", u32(0), u32(0), u16(0), u16(3), u16(12), u16(0))))}
	b := m.bytes()
	d := open(t, b)
	tr := d.Tracks()
	if len(tr) != 2 {
		t.Fatalf("%d tracks", len(tr))
	}
	vt, at := tr[0], tr[1]
	if vt.ID != 1 || vt.Kind != media.KindVideo || vt.Codec != media.VP9 || vt.CodecName != "VP9" ||
		vt.Width != 64 || vt.Height != 48 || vt.DisplayWidth != 128 || vt.DisplayHeight != 48 ||
		vt.FrameRate != 25 || vt.Language != "en" || !vt.Default || vt.Duration != 1200*time.Millisecond ||
		!bytes.Equal(vt.CodecPrivate, vpcC()[8:]) {
		t.Errorf("video %+v", vt)
	}
	if at.ID != 2 || at.Kind != media.KindAudio || at.Codec != media.Opus || at.SampleRate != 48000 ||
		at.Channels != 2 || at.PreSkip != 312 || at.Language != "" || !bytes.Equal(at.CodecPrivate, dOps(2, 312)[8:]) {
		t.Errorf("audio %+v", at)
	}
	if d.Duration() != 1200*time.Millisecond {
		t.Errorf("duration %v", d.Duration())
	}
	tags := d.Tags()
	if tags["title"] != "A title" || tags["artist"] != "An artist" || tags["track"] != "3/12" {
		t.Errorf("tags %v", tags)
	}
	ps := probetest.ReadAll(t, d)
	same(t, ps, expect(v), expect(a))
	inFileOrder(t, b, ps)
	if ps[0].Track != 1 || ps[1].Track != 2 || ps[1].PTS != -312*time.Second/48000 {
		t.Errorf("the first packets: %+v %+v", ps[0], ps[1])
	}
}

func TestTables(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(v, a *mtrack, m *movie)
	}{
		{"chunks", func(v, a *mtrack, m *movie) { v.perChunk = []int{3, 3, 2, 5}; a.perChunk = []int{7, 1} }},
		{"stz2-16", func(v, a *mtrack, m *movie) { v.stz2 = 16; a.stz2 = 16 }},
		{"stz2-8", func(v, a *mtrack, m *movie) { v.stz2 = 8; a.stz2 = 8 }},
		{"stz2-4", func(v, a *mtrack, m *movie) {
			for i := range v.samples {
				v.samples[i].data = bytes.Repeat([]byte{byte(i)}, i%15)
			}
			v.stz2 = 4
		}},
		{"one size", func(v, a *mtrack, m *movie) {
			for i := range a.samples {
				a.samples[i].data = []byte{2, byte(i), 3}
			}
			a.constSize = true
			a.perChunk = []int{4}
		}},
		{"co64", func(v, a *mtrack, m *movie) { v.co64, a.co64 = true, true }},
		{"ctts v0", func(v, a *mtrack, m *movie) { v.samples[1].cto = 40 }},
		{"no stss", func(v, a *mtrack, m *movie) { v.noStss = true }},
		{"empty edit", func(v, a *mtrack, m *movie) { v.edits = []edit{{500, -1}, {1200, 0}} }},
		{"moov last", func(v, a *mtrack, m *movie) { m.moovLast = true }},
		{"varying durations", func(v, a *mtrack, m *movie) {
			for i := range v.samples {
				v.samples[i].dur = uint32(30 + i%3*10)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, a := video(1, 30), sound(2, 60)
			m := &movie{tracks: []*mtrack{v, a}, timescale: 1000}
			c.edit(v, a, m)
			b := m.bytes()
			ps := probetest.ReadAll(t, open(t, b))
			same(t, ps, expect(v), expect(a))
			inFileOrder(t, b, ps)
		})
	}
}

func TestOneWay(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	m := &movie{tracks: []*mtrack{v, a}, timescale: 1000}
	d, err := mp4.Open(probetest.OneWay(bytes.NewReader(m.bytes())))
	if err != nil {
		t.Fatal(err)
	}
	same(t, probetest.ReadAll(t, d), expect(v), expect(a))
	if _, err := d.Seek(0); !errors.Is(err, media.ErrNoSeek) {
		t.Errorf("seek: %v", err)
	}
	// The media before the movie box is kept, if it is not much.
	m.moovLast = true
	b := m.bytes()
	if d, err = mp4.Open(probetest.OneWay(bytes.NewReader(b))); err != nil {
		t.Fatal(err)
	}
	same(t, probetest.ReadAll(t, d), expect(v), expect(a))
	if _, err := d.Seek(0); !errors.Is(err, media.ErrNoSeek) {
		t.Errorf("seek in what was kept: %v", err)
	}
	if _, err := mp4.Open(probetest.OneWay(bytes.NewReader(b[:len(b)/2]))); !errors.Is(err, media.ErrFormat) {
		t.Errorf("without the movie box: %v", err)
	}
	mdat := bytes.Index(b, []byte("mdat")) - 4
	large := cat(b[:mdat], u32(64<<20+9), b[mdat+4:])
	v.trex, a.trex, m.mvex = trex(v.id, 0, 0, 0), trex(a.id, 0, 0, 0), true
	for name, b := range map[string][]byte{"64 MB": large, "fragments": m.bytes()} {
		r := &probetest.Counter{R: bytes.NewReader(b)}
		_, err := mp4.Open(probetest.OneWay(r))
		if !errors.Is(err, media.ErrNoSeek) || !strings.Contains(err.Error(), "+faststart") {
			t.Errorf("%s before the movie box: %v", name, err)
		}
	}
}

// seekCase is a seek and what follows it: the first video packet and the
// first audio packet.
type seekCase struct {
	at, reached, video, audio time.Duration
}

func checkSeeks(t *testing.T, d media.Demuxer, cases []seekCase) {
	t.Helper()
	for _, c := range cases {
		got, err := d.Seek(c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.reached {
			t.Errorf("seek to %v reached %v, want %v", c.at, got, c.reached)
		}
		ps := probetest.ReadAll(t, d)
		var firstV, firstA time.Duration
		seenV, seenA := false, false
		for _, p := range ps {
			if p.Track == 1 && !seenV {
				firstV, seenV = p.PTS, true
				if !p.Key {
					t.Errorf("seek to %v: the first video packet is not a key frame", c.at)
				}
			}
			if p.Track == 2 && !seenA {
				firstA, seenA = p.PTS, true
			}
		}
		if firstV != c.video || firstA != c.audio {
			t.Errorf("seek to %v: video from %v, audio from %v; want %v, %v", c.at, firstV, firstA, c.video, c.audio)
		}
	}
}

func ms(v int) time.Duration { return time.Duration(v) * time.Millisecond }

// The Opus packets start at -6.5 ms and last 20.
func opusAt(i int) time.Duration { return time.Duration(i*960-312) * time.Second / 48000 }

var seeks = []seekCase{
	{ms(600), ms(400), ms(400), opusAt(20)},
	{ms(400), ms(400), ms(400), opusAt(20)},
	{ms(399), 0, 0, opusAt(0)},
	{0, 0, 0, opusAt(0)},
	{-time.Second, 0, 0, opusAt(0)},
	{ms(1100), ms(800), ms(800), opusAt(40)},
	{time.Hour, ms(800), ms(800), opusAt(40)},
}

func TestSeek(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	a.perChunk = []int{5}
	m := &movie{tracks: []*mtrack{v, a}, timescale: 1000}
	checkSeeks(t, open(t, m.bytes()), seeks)

	// Without video, the audio at the time.
	d := open(t, (&movie{tracks: []*mtrack{sound(2, 60)}, timescale: 1000}).bytes())
	got, err := d.Seek(ms(500))
	if err != nil || got != ms(500) {
		t.Fatalf("seek %v %v", got, err)
	}
	if p, err := d.ReadPacket(); err != nil || p.PTS > ms(500) || p.PTS+p.Duration <= ms(500) {
		t.Errorf("after a seek to 500 ms: %v %v", p.PTS, err)
	}
}

// fragmented is the movie of video and sound in fragments of 400 ms; with
// tables, the first fragment is in the movie box, as ffmpeg's
// frag_keyframe writes it.
func fragmented(v, a *mtrack, tables bool, edit func(i int, tf []ftraf)) []byte {
	v.trex = trex(v.id, 0, 0, 0x10000)
	a.trex = trex(a.id, 960, 0, 0)
	allV, allA := v.samples, a.samples
	if tables {
		v.samples, a.samples = allV[:10], allA[:20]
		v.perChunk, a.perChunk = []int{10}, []int{20}
	} else {
		v.samples, a.samples = nil, nil
	}
	m := &movie{tracks: []*mtrack{v, a}, timescale: 1000, mvex: true}
	b := m.bytes()
	if !tables {
		// No mdat for an empty movie.
		b = b[:len(b)-8]
	}
	v.samples, a.samples = allV, allA
	first := 0
	if tables {
		first = 1
	}
	seq := uint32(1)
	for f := first; f*10 < len(allV); f++ {
		tf := []ftraf{
			{track: v, samples: allV[f*10 : min(f*10+10, len(allV))], tfdt: int64(f * 400)},
			{track: a, samples: allA[f*20 : min(f*20+20, len(allA))], tfdt: int64(f * 20 * 960)},
		}
		if edit != nil {
			edit(f, tf)
		}
		b = append(b, fragment(uint64(len(b)), seq, tf)...)
		seq++
	}
	return b
}

func TestFragments(t *testing.T) {
	for _, c := range []struct {
		name   string
		tables bool
		edit   func(i int, tf []ftraf)
	}{
		{"plain", false, nil},
		{"in the movie too", true, nil},
		{"no tfdt", false, func(i int, tf []ftraf) { tf[0].tfdt, tf[1].tfdt = -1, -1 }},
		{"base offsets", false, func(i int, tf []ftraf) { tf[0].baseOffset, tf[1].baseOffset = true, true }},
		{"base from the moof", false, func(i int, tf []ftraf) { tf[0].noDefault, tf[1].noDefault = true, true }},
		{"defaults", false, func(i int, tf []ftraf) {
			// Durations and flags from trex: sizes only, the first a key frame.
			tf[1].trunFlags = 0x001 | 0x200
			tf[0].trunFlags = 0x001 | 0x100 | 0x200
			tf[0].firstFlags = true
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, a := video(1, 30), sound(2, 60)
			b := fragmented(v, a, c.tables, c.edit)
			d := open(t, b)
			ps := probetest.ReadAll(t, d)
			wv, wa := expect(v), expect(a)
			same(t, ps, wv, wa)
			inFileOrder(t, b, ps)
			checkSeeks(t, open(t, b), seeks)
		})
	}
}

func TestFragmentsOneWay(t *testing.T) {
	for _, tables := range []bool{false, true} {
		v, a := video(1, 30), sound(2, 60)
		b := fragmented(v, a, tables, nil)
		d, err := mp4.Open(probetest.OneWay(bytes.NewReader(b)))
		if err != nil {
			t.Fatal(err)
		}
		same(t, probetest.ReadAll(t, d), expect(v), expect(a))
	}
}

func TestSidx(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	b := fragmented(v, a, false, nil)
	d := open(t, withSidx(b, 100, 400, false))
	if d.Duration() != ms(1300) {
		t.Errorf("duration %v", d.Duration())
	}
	same(t, probetest.ReadAll(t, d), expect(v), expect(a))
	// One before each fragment, as ffmpeg's -movflags dash: none is of the
	// whole file.
	d = open(t, withSidx(b, 0, 400, true))
	if d.Duration() != ms(1200) {
		t.Errorf("duration %v with an index before each fragment", d.Duration())
	}
	same(t, probetest.ReadAll(t, d), expect(v), expect(a))
	checkSeeks(t, d, seeks)
	d, err := mp4.Open(probetest.OneWay(bytes.NewReader(withSidx(b, 0, 400, true))))
	if err != nil || d.Duration() != 0 {
		t.Errorf("duration %v of a stream with an index before each fragment, %v", d.Duration(), err)
	}
}

// TestFragmentDuration finds how long a file lasts that does not say it, from
// its end.
func TestFragmentDuration(t *testing.T) {
	for _, c := range []struct {
		name   string
		tables bool
		size   int // of a video packet
		more   func(b []byte) []byte
		want   time.Duration
	}{
		{"last fragment", false, 10, nil, ms(1200)},
		{"after samples in the movie box", true, 10, nil, ms(1200)},
		{"long fragments", false, 10000, nil, ms(1200)},
		{"fragments of 1.5 MB", false, 150000, nil, ms(1200)},
		{"a last one of 17 MB", false, 1700000, nil, 0},
		{"fragments of 5 MB and their index", false, 500000, func(b []byte) []byte { return withMfra(b, 400) }, ms(1200)},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, a := video(1, 30), sound(2, 60)
			for i := range v.samples {
				size := c.size
				if i < 20 {
					size = min(size, 500000)
				}
				v.samples[i].data = bytes.Repeat([]byte{byte(i)}, size)
			}
			b := fragmented(v, a, c.tables, nil)
			if c.more != nil {
				b = c.more(b)
			}
			r := &probetest.Counter{R: bytes.NewReader(b)}
			d, err := mp4.Open(r)
			if err != nil {
				t.Fatal(err)
			}
			if d.Duration() != c.want {
				t.Errorf("duration %v, want %v", d.Duration(), c.want)
			}
			limit := int64(max(2*10*c.size, 64<<10)) + 256<<10
			if c.want == 0 {
				limit = 16<<20 + 256<<10
			} else if c.more != nil {
				limit = 200 << 10
			}
			if r.N > limit {
				t.Errorf("%d bytes read of %d", r.N, len(b))
			}
			same(t, probetest.ReadAll(t, d), expect(v), expect(a))
		})
	}
	// Without the time of the fragments, there is nothing to tell.
	v, a := video(1, 30), sound(2, 60)
	b := fragmented(v, a, false, func(i int, tf []ftraf) { tf[0].tfdt, tf[1].tfdt = -1, -1 })
	if d := open(t, b); d.Duration() != 0 {
		t.Errorf("duration %v without times", d.Duration())
	}
}

// TestSeekPoints seeks by what the file says of its fragments: to where the
// index of all of them goes, reading a few.
func TestSeekPoints(t *testing.T) {
	v, a := video(1, 2000), sound(2, 4000)
	for i := range v.samples {
		v.samples[i].data = bytes.Repeat([]byte{1, byte(i)}, 5<<10)
	}
	plain := fragmented(v, a, false, nil)
	for name, b := range map[string][]byte{"sidx": withSidx(plain, 0, 400, false), "mfra": withMfra(plain, 400)} {
		c := &probetest.Counter{R: bytes.NewReader(b)}
		d, err := mp4.Open(c)
		if err != nil {
			t.Fatal(err)
		}
		if d.Duration() != ms(80000) {
			t.Errorf("%s: duration %v", name, d.Duration())
		}
		all := open(t, plain)
		for _, at := range []int{0, 39, 400, 799, 800, 40100, 79999, 80000, 100000, 399} {
			c.N = 0
			got, err := d.Seek(ms(at))
			read := c.N
			want, err2 := all.Seek(ms(at))
			if err != nil || err2 != nil || got != want {
				t.Fatalf("%s: seek to %d ms: %v %v, want %v %v", name, at, got, err, want, err2)
			}
			for i := range 60 {
				p, err := d.ReadPacket()
				q, err2 := all.ReadPacket()
				if err != err2 || p.Track != q.Track || p.PTS != q.PTS || p.DTS != q.DTS || !bytes.Equal(p.Data, q.Data) {
					t.Fatalf("%s: after a seek to %d ms, packet %d is of %d at %v, want of %d at %v", name, at, i, p.Track, p.PTS, q.Track, q.PTS)
				}
			}
			if read > 100<<10 {
				t.Errorf("%s: the seek to %d ms read %d bytes of %d", name, at, read, len(b))
			}
		}
	}
	// An index that lies: the fragments are read.
	b := withSidx(plain, 30000, 400, false)
	d := open(t, b)
	if got, err := d.Seek(ms(70350)); err != nil || got != ms(70000) {
		t.Errorf("seek with a wrong index: %v %v", got, err)
	}
}

// TestSelect reads one track only, and the file only as far as it goes.
func TestSelect(t *testing.T) {
	v, a := video(1, 1000), sound(2, 100) // 40 s, 2 s
	for i := range v.samples {
		v.samples[i].data = bytes.Repeat([]byte{1, byte(i)}, 5<<10)
	}
	for name, b := range map[string][]byte{
		"tables":    (&movie{tracks: []*mtrack{v, a}, timescale: 1000}).bytes(),
		"fragments": fragmentedOf(v, a),
	} {
		c := &probetest.Counter{R: bytes.NewReader(b)}
		d, err := mp4.Open(c)
		if err != nil {
			t.Fatal(err)
		}
		d.(media.Selector).Select(2)
		ps := probetest.ReadAll(t, d)
		same(t, ps, expect(a))
		if len(ps) != len(a.samples) || c.N > int64(len(b))/10 {
			t.Errorf("%s: %d packets, %d bytes read of %d", name, len(ps), c.N, len(b))
		}
		if got, err := d.Seek(ms(1500)); err != nil || got != ms(1500) {
			t.Errorf("%s: seek: %v %v", name, got, err)
		}
		if p, err := d.ReadPacket(); err != nil || p.Track != 2 || p.PTS > ms(1500) || p.PTS+p.Duration <= ms(1500) {
			t.Errorf("%s: after the seek: %d %v %v", name, p.Track, p.PTS, err)
		}
	}
}

// fragmentedOf is fragmented for a sound shorter than the picture.
func fragmentedOf(v, a *mtrack) []byte {
	all := a.samples
	defer func() { a.samples = all }()
	a.samples = append(all[:len(all):len(all)], make([]msample, 2*len(v.samples)-len(all))...)
	return fragmented(v, a, false, func(i int, tf []ftraf) {
		tf[1].samples = all[min(i*20, len(all)):min(i*20+20, len(all))]
	})
}

// TestEdits reads tracks whose edits leave out a part of the media, and have
// gaps between them.
func TestEdits(t *testing.T) {
	v, a := video(1, 50), sound(2, 100) // 2 s, a key frame every 400 ms
	// 0 to 600 ms; a gap of 200 ms; 1300 to 1700 ms.
	v.edits = []edit{{600, 0}, {200, -1}, {400, 1300}}
	a.edits = []edit{{600, 0}, {200, -1}, {400, 1300 * 48}}
	type shown struct{ pts, frame int }
	var want []shown // of the picture, after 0 to 560 ms
	for i := range 15 {
		want = append(want, shown{40 * i, i})
	}
	const hidden = -1          // for media.Hidden, which is no int of 32 bits in ms
	for i := 30; i < 32; i++ { // from the key frame at 1200 ms
		want = append(want, shown{hidden, i})
	}
	want = append(want, shown{800, 32}) // from 1280 to 1320 ms
	for i := 33; i < 43; i++ {
		want = append(want, shown{800 + 40*i - 1300, i})
	}
	jump := 500 // of the places at the second edit
	check := func(what string, ps []media.Packet, want []shown) {
		t.Helper()
		var got []shown
		for _, p := range ps {
			if p.Track == 1 {
				frame := int(p.Data[1])
				if p.PTS != media.Hidden {
					got = append(got, shown{int(p.PTS / time.Millisecond), frame})
					continue
				}
				got = append(got, shown{hidden, frame})
				// Their place is before the first frame of the edit.
				if place := ms(40*frame - jump); p.Place != place {
					t.Errorf("%s: the place of the frame %d is %v, want %v", what, frame, p.Place, place)
				}
				continue
			}
			// The sound is that of its place in the media.
			at := time.Duration(int(p.Data[1])*20) * time.Millisecond
			switch {
			case p.PTS < ms(600):
				if p.PTS != at {
					t.Errorf("%s: the sound at %v plays at %v", what, at, p.PTS)
				}
			default:
				if p.PTS != at-ms(500) || p.PTS < ms(680) || p.PTS >= ms(1200) {
					t.Errorf("%s: the sound at %v plays at %v", what, at, p.PTS)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the picture is\n%v, want\n%v", what, got, want)
		}
	}
	progressive := (&movie{tracks: []*mtrack{v, a}, timescale: 1000}).bytes()
	fragments := fragmented(v, a, false, nil)
	for _, c := range []struct {
		name string
		b    []byte
		jump int
	}{
		{"progressive", progressive, 500},
		{"fragments", fragments, 0}, // which are read one after another
		{"fragments with an index", withMfra(fragments, 400), 0},
		{"both", fragmented(v, a, true, nil), 0}, // where the tracks do not say it
	} {
		jump = c.jump
		d := open(t, c.b)
		if tr := d.Tracks(); c.name != "both" && (tr[0].Duration != ms(1200) || tr[1].Duration != ms(1200)) || c.jump == 0 && d.Duration() != ms(1200) {
			t.Errorf("%s: the tracks last %v, %v, and the file %v", c.name, tr[0].Duration, tr[1].Duration, d.Duration())
		}
		check(c.name, probetest.ReadAll(t, d), want)
		for _, to := range []struct {
			at, reached time.Duration
			from        int
		}{
			{ms(100), 0, 0}, {ms(500), ms(400), 10}, {ms(700), ms(400), 10},
			{ms(800), ms(800), 15}, {ms(850), ms(800), 15}, {ms(1150), ms(1100), 25}, {time.Hour, ms(1100), 25}, {0, 0, 0},
		} {
			got, err := d.Seek(to.at)
			if err != nil || got != to.reached {
				t.Fatalf("seek to %v: %v %v, want %v", to.at, got, err, to.reached)
			}
			check(fmt.Sprint(c.name, " after a seek to ", to.at), probetest.ReadAll(t, d), want[to.from:])
		}
		// A source that cannot seek plays them too: they only go forward.
		one, err := mp4.Open(probetest.OneWay(bytes.NewReader(c.b)))
		if err != nil {
			t.Fatal(err)
		}
		check(c.name+" forward", probetest.ReadAll(t, one), want)
	}
	jump = 500

	// Edits that go back in the media: 1200 to 1400 ms, then 0 to 200 ms.
	v.edits = []edit{{200, 1200}, {200, 0}}
	b := (&movie{tracks: []*mtrack{v}, timescale: 1000}).bytes()
	want = nil
	for i := range 40 { // what is before the first edit has times before 0
		want = append(want, shown{40 * (i - 30), i % 35})
	}
	d := open(t, b)
	check("back", probetest.ReadAll(t, d), want)
	if got, err := d.Seek(ms(300)); err != nil || got != ms(200) {
		t.Errorf("seek after going back: %v %v", got, err)
	}
	check("back, after a seek", probetest.ReadAll(t, d), want[35:])
	one, err := mp4.Open(probetest.OneWay(bytes.NewReader(b)))
	for err == nil {
		_, err = one.ReadPacket()
	}
	if !errors.Is(err, media.ErrNoSeek) {
		t.Errorf("back in a source that cannot seek: %v", err)
	}
	// Of fragments, only what goes forward is taken: here the first, and all after it.
	want = want[:0]
	for i := range 50 {
		want = append(want, shown{40 * (i - 30), i})
	}
	d = open(t, fragmented(v, sound(2, 100), false, nil))
	check("back in fragments", slices.DeleteFunc(probetest.ReadAll(t, d), func(p media.Packet) bool { return p.Track == 2 }), want)
}

// TestEntries reads tracks with several sample entries.
func TestEntries(t *testing.T) {
	av1C := func(b ...byte) []byte { return box("av1C", u8(0x81), zeros(3), b) }
	for _, c := range []struct {
		name          string
		handler       string
		first, second []byte
		head          []byte // before the key frames of the second
		same          bool   // the decoder of the first goes on
	}{
		{"another size", "vide", visual("vp09", 64, 48, vpcC()), visual("vp09", 32, 24, vpcC()), nil, true},
		{"another sequence header", "vide", visual("av01", 64, 48, av1C(1, 2)), visual("av01", 64, 48, av1C(3, 4)), []byte{3, 4}, true},
		{"another codec", "vide", visual("vp09", 64, 48, vpcC()), visual("avc1", 64, 48, box("avcC", u8(1))), nil, false},
		{"another configuration", "vide", visual("avc1", 64, 48, box("avcC", u8(1))), visual("avc1", 64, 48, box("avcC", u8(2))), nil, false},
		{"another pre-skip", "soun", audio("Opus", 2, 48000, dOps(2, 312)), audio("Opus", 2, 48000, dOps(2, 0)), nil, true},
		{"other channels", "soun", audio("Opus", 2, 48000, dOps(2, 312)), audio("Opus", 1, 48000, dOps(1, 312)), nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := video(1, 30)
			v.handler, v.entry, v.entries = c.handler, c.first, [][]byte{c.second}
			v.perChunk, v.entryOf = []int{10}, []int{1, 2, 2}
			d := open(t, (&movie{tracks: []*mtrack{v}, timescale: 1000}).bytes())
			var config *media.Track // of the second
			check := func(from int) {
				t.Helper()
				for i := from; i < 30; i++ {
					p, err := d.ReadPacket()
					if err != nil {
						t.Fatal(err)
					}
					want := v.samples[i].data
					if i >= 10 && i%10 == 0 {
						want = cat(c.head, want)
					}
					if !bytes.Equal(p.Data, want) {
						t.Fatalf("packet %d is %x, want %x", i, p.Data, want)
					}
					if i == 10 && config == nil {
						config = p.Config
					}
					if i < 10 && p.Config != nil || i >= 10 && p.Config != config {
						t.Fatalf("packet %d is of %+v", i, p.Config)
					}
				}
			}
			check(0)
			if (config == nil) != c.same {
				t.Fatalf("the second entry is %+v", config)
			}
			for _, from := range []int{20, 0, 10} {
				if _, err := d.Seek(ms(40 * from)); err != nil {
					t.Fatal(err)
				}
				if v.handler == "vide" {
					check(from)
				}
			}
			// The track is that of the entry that it uses.
			v.entryOf = []int{2, 2, 2}
			d = open(t, (&movie{tracks: []*mtrack{v}, timescale: 1000}).bytes())
			v.entry, v.entries, v.entryOf = c.second, nil, nil
			want := open(t, (&movie{tracks: []*mtrack{v}, timescale: 1000}).bytes())
			if w := want.Tracks()[0]; config != nil && (config.ID != 1 || config.Codec != w.Codec || config.CodecName != w.CodecName ||
				config.Width != w.Width || config.Channels != w.Channels || !bytes.Equal(config.CodecPrivate, w.CodecPrivate)) {
				t.Errorf("the packets are of\n%+v, want\n%+v", config, w)
			}
			if got, want := fmt.Sprintf("%+v", d.Tracks()), fmt.Sprintf("%+v", want.Tracks()); got != want {
				t.Errorf("the track is\n%s, want\n%s", got, want)
			}
			if n := len(probetest.ReadAll(t, d)); n != 30 {
				t.Errorf("%d packets", n)
			}
		})
	}
}

func TestCodecs(t *testing.T) {
	esds := func(oti byte, dsi []byte) []byte {
		dc := cat(u8(oti), u8(0x15), zeros(3), u32(0), u32(0), u8(5), u8(byte(len(dsi))), dsi)
		es := cat(u16(1), u8(0), u8(4), u8(byte(len(dc))), dc)
		return fullBox("esds", 0, 0, u8(3), u8(byte(len(es))), es)
	}
	vorbisHeaders := []byte{2, 3, 4, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j'}
	for _, c := range []struct {
		entry   []byte
		handler string
		codec   media.Codec
		name    string
		private []byte
	}{
		{visual("avc1", 64, 48, box("avcC", u8(1))), "vide", media.H264, "H.264", []byte{1}},
		{visual("hvc1", 64, 48), "vide", media.HEVC, "H.265", nil},
		{visual("vp08", 64, 48, vpcC()), "vide", media.VP8, "VP8", vpcC()[8:]},
		{visual("av01", 64, 48, box("av1C", u8(0x81), u8(0), u8(0), u8(0))), "vide", media.AV1, "AV1", []byte{0x81, 0, 0, 0}},
		{audio("mp4a", 2, 44100, esds(0x40, []byte{0x12, 0x10})), "soun", media.AAC, "AAC", []byte{0x12, 0x10}},
		{audio("mp4a", 2, 44100, esds(0x6b, nil)), "soun", media.CodecUnknown, "MP3", nil},
		{audio("mp4a", 2, 44100, esds(0xdd, vorbisHeaders)), "soun", media.Vorbis, "Vorbis", vorbisHeaders},
		{audio("ac-3", 2, 48000), "soun", media.CodecUnknown, "AC-3", nil},
		{box("tx3g", zeros(8)), "sbtl", media.CodecUnknown, "MPEG-4 Timed Text", nil},
		{box("abcd", zeros(8)), "meta", media.CodecUnknown, "abcd", nil},
	} {
		tr := video(1, 3)
		tr.entry, tr.handler = c.entry, c.handler
		d := open(t, (&movie{tracks: []*mtrack{tr}, timescale: 1000}).bytes())
		got := d.Tracks()[0]
		if got.Codec != c.codec || got.CodecName != c.name || !bytes.Equal(got.CodecPrivate, c.private) {
			t.Errorf("%s: %v %q %x", c.name, got.Codec, got.CodecName, got.CodecPrivate)
		}
		if c.name == "Vorbis" && (got.SampleRate != 44100 || got.Channels != 2 || got.Kind != media.KindAudio) {
			t.Errorf("Vorbis: %+v", got)
		}
		if c.name == "MPEG-4 Timed Text" && got.Kind != media.KindSubtitle {
			t.Errorf("subtitles: %v", got.Kind)
		}
		if n := len(probetest.ReadAll(t, d)); n != 3 {
			t.Errorf("%s: %d packets", c.name, n)
		}
	}
}

func TestDamaged(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	b := (&movie{tracks: []*mtrack{v, a}, timescale: 1000}).bytes()
	// Cut: the packets before the cut.
	d := open(t, b[:len(b)-10])
	if n := len(probetest.ReadAll(t, d)); n == 0 || n >= 90 {
		t.Errorf("a cut file: %d packets", n)
	}
	for _, c := range []struct {
		name string
		b    []byte
	}{
		{"nothing", nil},
		{"no moov", box("ftyp", []byte("isom"))},
		{"cut moov", b[:200]},
		{"moof first", cat(box("ftyp", []byte("isom")), box("moof"))},
		{"bad size", cat(box("ftyp", []byte("isom")), u32(3), []byte("moov"))},
	} {
		if _, err := mp4.Open(bytes.NewReader(c.b)); !errors.Is(err, media.ErrFormat) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// TestHostile builds files whose sizes and counts lie, and checks that
// nothing large is allocated for them.
func TestHostile(t *testing.T) {
	ftyp := box("ftyp", []byte("isom"))
	stbl := func(boxes ...[]byte) []byte { return withTables(100, boxes...) }
	for _, c := range []struct {
		name string
		b    []byte
	}{
		{"a billion samples of one size", stbl(
			fullBox("stts", 0, 0, u32(1), u32(0xffffffff), u32(1)),
			fullBox("stsc", 0, 0, u32(1), u32(1), u32(0xffffffff), u32(1)),
			fullBox("stsz", 0, 0, u32(1), u32(0xffffffff)),
			fullBox("stco", 0, 0, u32(1), u32(0)))},
		{"a table that claims more entries", stbl(
			fullBox("stts", 0, 0, u32(0x10000000), u32(1), u32(1)))},
		{"a sample of 4 GB", stbl(
			fullBox("stts", 0, 0, u32(1), u32(1), u32(1)),
			fullBox("stsc", 0, 0, u32(1), u32(1), u32(1), u32(1)),
			fullBox("stsz", 0, 0, u32(0xfffffff0), u32(1)),
			fullBox("stco", 0, 0, u32(1), u32(0)))},
		{"a moov of 2 GB", cat(ftyp, u32(0x7fffffff), []byte("moov"), zeros(100))},
		{"a 64-bit moov", cat(ftyp, u32(1), []byte("moov"), u64(1<<40), zeros(100))},
		{"a fragment of a billion samples", func() []byte {
			v := video(1, 1)
			v.samples = nil
			v.trex = trex(1, 1, 1, 0)
			m := (&movie{tracks: []*mtrack{v}, timescale: 1000, mvex: true}).bytes()
			m = m[:len(m)-8]
			return cat(m, box("moof", box("traf", fullBox("tfhd", 0, 0x20000, u32(1)),
				fullBox("trun", 0, 0, u32(0xffffffff)))), box("mdat", zeros(10)))
		}()},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := probetest.Allocated(func() {
				d, err := mp4.Open(bytes.NewReader(c.b))
				if err != nil {
					if !errors.Is(err, media.ErrFormat) {
						t.Errorf("open: %v", err)
					}
					return
				}
				for range 1000 {
					if _, err := d.ReadPacket(); err != nil {
						if err != io.EOF && !errors.Is(err, media.ErrFormat) {
							t.Errorf("read: %v", err)
						}
						break
					}
				}
				_, _ = d.Seek(time.Hour)
			})
			if n > 2<<20 {
				t.Errorf("%d bytes allocated", n)
			}
		})
	}
}

// withTables is a file of one video track whose sample table is boxes
// (with its stsd), followed by an mdat of n zeros.
func withTables(n int, boxes ...[]byte) []byte {
	tr := video(1, 1)
	trak := tr.trak([]uint64{0})
	minf := box("minf", box("stbl", append([][]byte{fullBox("stsd", 0, 0, u32(1), tr.entry)}, boxes...)...))
	j := bytes.Index(trak, []byte("minf")) - 4
	mdia := bytes.Index(trak, []byte("mdia")) - 4
	inner := cat(trak[mdia+8:j], minf)
	return cat(box("ftyp", []byte("isom")), box("moov", fullBox("mvhd", 0, 0, zeros(8), u32(1000), u32(0), zeros(80)),
		box("trak", trak[8:mdia], box("mdia", inner))), box("mdat", zeros(n)))
}

// fragMovie is the movie box of a fragmented file whose tracks have no
// sample of their own.
func fragMovie(tracks ...*mtrack) []byte {
	for _, t := range tracks {
		t.samples = nil
	}
	b := (&movie{tracks: tracks, timescale: 1000, mvex: true}).bytes()
	return b[:len(b)-8] // no mdat
}

// TestFragmentBudget checks that what a fragmented file yields grows with
// its size: samples that take no byte of their movie fragment box take one
// of the media box that follows it at least, and the seek index holds a
// fragment's tracks only when it has them. Each case once took hundreds of
// MB for less than one.
func TestFragmentBudget(t *testing.T) {
	keys := func(n uint32) []byte { // a fragment of n key frames of trex's defaults
		return box("moof", box("traf", fullBox("tfhd", 0, 0x20000, u32(1)), fullBox("trun", 0, 0, u32(n))))
	}
	v := video(1, 1)
	v.trex = trex(1, 1, 0, 0) // 1 ms, no byte, a key frame
	movie := fragMovie(v)
	var tracks []*mtrack
	for i := range 128 {
		tr := video(uint32(i+1), 1)
		tr.trex = trex(uint32(i+1), 1, 0, 0)
		tracks = append(tracks, tr)
	}
	many := fragMovie(tracks...)
	repeat := func(b []byte, part []byte, n int) []byte {
		b = append([]byte(nil), b...)
		for range n {
			b = append(b, part...)
		}
		return b
	}
	for _, c := range []struct {
		name string
		b    []byte
		per  int // bytes allocated per byte of the file, at most
	}{
		{"fragments of no byte", cat(repeat(movie, keys(1<<18), 40), box("free", zeros(300<<10))), 16},
		{"fragments of no byte and small media", cat(repeat(movie, cat(keys(1<<18), box("mdat", zeros(16))), 40), box("free", zeros(300<<10))), 16},
		{"empty fragments of many tracks", repeat(many, box("moof"), 100000), 16},
		// The most samples a fragment may have, each of a byte of its media
		// box: a sample is some 50 bytes in memory, once for the index and
		// once for reading.
		{"a fragment of samples of a byte", cat(movie, keys(1<<18), box("mdat", zeros(1<<18))), 160},
	} {
		t.Run(c.name, func(t *testing.T) {
			packets := 0
			n := probetest.Allocated(func() {
				d := open(t, c.b)
				if _, err := d.Seek(time.Hour); err != nil {
					t.Fatal(err)
				}
				if _, err := d.Seek(0); err != nil {
					t.Fatal(err)
				}
				for {
					if _, err := d.ReadPacket(); err != nil {
						if err != io.EOF && !errors.Is(err, media.ErrFormat) {
							t.Errorf("read: %v", err)
						}
						break
					}
					packets++
					if packets > len(c.b) {
						break
					}
				}
			})
			t.Logf("%d bytes: %d packets, %d bytes allocated", len(c.b), packets, n)
			if packets > len(c.b) {
				t.Errorf("more packets than bytes: %d", packets)
			}
			if limit := uint64(8<<20 + c.per*len(c.b)); n > limit {
				t.Errorf("%d bytes allocated for %d", n, len(c.b))
			}
		})
	}
}

// TestFragmentDefaults reads runs whose samples all take tfhd's or trex's
// defaults: as many as the media box that follows holds.
func TestFragmentDefaults(t *testing.T) {
	v := video(1, 1)
	v.trex = trex(1, 40, 3, 0) // 40 ms, 3 bytes, a key frame
	movie := fragMovie(v)
	for _, c := range []struct {
		claim, want int
	}{{10, 10}, {1000, 10}} {
		run := func(off uint32) []byte {
			return box("moof", box("traf", fullBox("tfhd", 0, 0x20000, u32(1)),
				fullBox("tfdt", 1, 0, u64(0)), fullBox("trun", 0, 1, u32(uint32(c.claim)), u32(off))))
		}
		moof := run(uint32(len(run(0)) + 8))
		var data []byte
		for i := range 10 {
			data = append(data, 7, byte(i), 9)
		}
		b := cat(movie, moof, box("mdat", data))
		ps := probetest.ReadAll(t, open(t, b))
		if len(ps) != c.want {
			t.Fatalf("a run of %d: %d packets, want %d", c.claim, len(ps), c.want)
		}
		for i, p := range ps {
			if p.PTS != ms(40*i) || !p.Key || !bytes.Equal(p.Data, data[3*i:3*i+3]) {
				t.Errorf("packet %d: %v key %v %x", i, p.PTS, p.Key, p.Data)
			}
		}
		d := open(t, b)
		if got, err := d.Seek(ms(210)); err != nil || got != ms(200) {
			t.Errorf("seek: %v %v", got, err)
		}
		if p, err := d.ReadPacket(); err != nil || p.PTS != ms(200) {
			t.Errorf("after the seek: %v %v", p.PTS, err)
		}
	}
}

// keyTables is a track of n samples of 1 ms in one chunk, each a key frame
// shown cto ms after it is decoded.
func keyTables(n int, cto uint32) []byte {
	stss := binary.BigEndian.AppendUint32(nil, uint32(n))
	stsz := cat(u32(0), u32(uint32(n)))
	for i := range n {
		stss = binary.BigEndian.AppendUint32(stss, uint32(i+1))
		stsz = binary.BigEndian.AppendUint32(stsz, 1)
	}
	return withTables(n,
		fullBox("stts", 0, 0, u32(1), u32(uint32(n)), u32(1)),
		fullBox("ctts", 0, 0, u32(1), u32(uint32(n)), u32(cto)),
		fullBox("stss", 0, 0, stss),
		fullBox("stsc", 0, 0, u32(1), u32(1), u32(uint32(n)), u32(1)),
		fullBox("stsz", 0, 0, stsz),
		fullBox("stco", 0, 0, u32(1), u32(0)))
}

// TestSeekManyKeys seeks in a track whose key frames are all shown after
// the time sought: the search walks the tables once, not once per key
// frame (which took seconds for a file of half a megabyte).
func TestSeekManyKeys(t *testing.T) {
	const n = 60000
	d := open(t, keyTables(n, 1<<30))
	start := time.Now()
	got, err := d.Seek(ms(n))
	took := time.Since(start)
	// No key frame is shown by then: the first one.
	if err != nil || got != ms(1<<30) {
		t.Errorf("seek: %v %v", got, err)
	}
	// Generous: the walk takes a millisecond; the quadratic one took seconds.
	if took > time.Second {
		t.Errorf("the seek took %v", took)
	}
	p, err := d.ReadPacket()
	if err != nil || p.DTS != 0 || !p.Key {
		t.Errorf("after the seek: %v %v %v", p.DTS, p.Key, err)
	}
}

// TestSeekReordered compares the key frame each seek reaches with the one
// found by hand: the last key frame in decode order, among those decoded at
// or before the time, that is shown at or before it.
func TestSeekReordered(t *testing.T) {
	for _, stss := range []bool{true, false} {
		v := video(1, 60)
		v.noStss = !stss
		for i := range v.samples {
			v.samples[i].key = i%7 == 0 || i%11 == 3
			v.samples[i].cto = int32(i%4*40 - 40)
			if i%9 == 5 {
				v.samples[i].cto = 400
			}
		}
		b := (&movie{tracks: []*mtrack{v}, timescale: 1000}).bytes()
		want := func(at time.Duration) time.Duration {
			pts := func(i int) time.Duration { return ms(40*i + int(v.samples[i].cto)) }
			last := 0
			for i := range v.samples {
				if ms(40*i) <= at {
					last = i
				}
			}
			first := -1
			for i := last; i >= 0; i-- {
				if !stss && last-i >= 64 {
					return pts(i)
				}
				if v.samples[i].key || !stss {
					if pts(i) <= at {
						return pts(i)
					}
					first = i
				}
			}
			if !stss {
				return pts(0)
			}
			for i := range v.samples {
				if v.samples[i].key {
					return pts(i)
				}
			}
			return pts(first)
		}
		d := open(t, b)
		for at := ms(-50); at < ms(2600); at += ms(13) {
			got, err := d.Seek(at)
			if err != nil {
				t.Fatal(err)
			}
			if w := want(max(at, 0)); got != w {
				t.Errorf("stss %v: seek to %v reached %v, want %v", stss, at, got, w)
			}
		}
	}
}

// TestFragmentsAfterMovie reads fragments whose movie box follows the media
// of its own samples, and two movie fragment boxes in a row: the header read
// ahead of each is read again where it is.
func TestFragmentsAfterMovie(t *testing.T) {
	t.Run("movie after its media", func(t *testing.T) {
		v, a := video(1, 30), sound(2, 60)
		v.trex = trex(v.id, 0, 0, 0x10000)
		a.trex = trex(a.id, 960, 0, 0)
		allV, allA := v.samples, a.samples
		v.samples, a.samples = allV[:10], allA[:20]
		v.perChunk, a.perChunk = []int{10}, []int{20}
		b := (&movie{tracks: []*mtrack{v, a}, timescale: 1000, mvex: true, moovLast: true}).bytes()
		v.samples, a.samples = allV, allA
		for f := 1; f < 3; f++ {
			b = append(b, fragment(uint64(len(b)), uint32(f), []ftraf{
				{track: v, samples: allV[f*10 : f*10+10], tfdt: int64(f * 400)},
				{track: a, samples: allA[f*20 : f*20+20], tfdt: int64(f * 20 * 960)},
			})...)
		}
		same(t, probetest.ReadAll(t, open(t, b)), expect(v), expect(a))
		checkSeeks(t, open(t, b), seeks)
	})
	t.Run("two fragments in a row", func(t *testing.T) {
		// The first fragment as usual, then the movie fragment boxes of the
		// second and the third in a row, then their media boxes. Their
		// trafs give the absolute base of their data.
		v, a := video(1, 30), sound(2, 60)
		head := fragmented(v, a, false, nil)
		first := bytes.Index(head, []byte("moof"))
		head = head[:first+bytes.Index(head[first+4:], []byte("moof"))] // up to the second moof
		tf := func(f int) []ftraf {
			return []ftraf{
				{track: v, samples: v.samples[f*10 : f*10+10], tfdt: int64(f * 400), baseOffset: true},
				{track: a, samples: a.samples[f*20 : f*20+20], tfdt: int64(f * 20 * 960), baseOffset: true},
			}
		}
		media := func(trafs []ftraf) []byte {
			var b []byte
			for _, tf := range trafs {
				for _, s := range tf.samples {
					b = append(b, s.data...)
				}
			}
			return box("mdat", b)
		}
		// fragment(pos) writes the moof at pos and its data right after: a
		// moof whose data is at x is that of fragment(x - its length - 8).
		data1, data2 := media(tf(1)), media(tf(2))
		n1, n2 := len(fragment(0, 2, tf(1)))-len(data1), len(fragment(0, 3, tf(2)))-len(data2)
		at1 := len(head) + n1 + n2 + 8
		at2 := at1 + len(data1)
		moof1 := fragment(uint64(at1-n1-8), 2, tf(1))[:n1]
		moof2 := fragment(uint64(at2-n2-8), 3, tf(2))[:n2]
		b := cat(head, moof1, moof2, data1, data2)
		same(t, probetest.ReadAll(t, open(t, b)), expect(v), expect(a))
		checkSeeks(t, open(t, b), seeks)
	})
}

// TestSeekNoKeyFrame seeks in fragments that flag no key frame: the seek
// reaches the time asked, and the first packets hold it.
func TestSeekNoKeyFrame(t *testing.T) {
	v, a := video(1, 30), sound(2, 60)
	b := fragmented(v, a, false, func(i int, tf []ftraf) { tf[0].trunFlags = 0x001 | 0x100 | 0x200 })
	d := open(t, b)
	for _, at := range []time.Duration{ms(800), ms(820), ms(390), 0} {
		got, err := d.Seek(at)
		if err != nil || got != at {
			t.Fatalf("seek to %v: %v %v", at, got, err)
		}
		seen := map[int]bool{}
		for _, p := range probetest.ReadAll(t, d) {
			if !seen[p.Track] {
				seen[p.Track] = true
				if p.PTS > at || p.PTS+p.Duration <= at {
					t.Errorf("seek to %v: track %d from %v to %v", at, p.Track, p.PTS, p.PTS+p.Duration)
				}
			}
		}
	}
}

// TestSaturatedTimes gives times at the limit of time.Duration: an empty
// edit longer than it, a decode time at the end of the int64 range. Times
// stay there instead of turning negative.
func TestSaturatedTimes(t *testing.T) {
	t.Run("empty edits", func(t *testing.T) {
		v := video(1, 10)
		// Three empty edits of 2^32 s: more than time.Duration holds.
		v.edits = []edit{{0xffffffff, -1}, {0xffffffff, -1}, {0xffffffff, -1}, {400, 0}}
		d := open(t, (&movie{tracks: []*mtrack{v}, timescale: 1}).bytes())
		for _, p := range probetest.ReadAll(t, d) {
			if p.PTS < 0 || p.DTS < 0 {
				t.Errorf("packet at %v, decoded at %v", p.PTS, p.DTS)
			}
		}
		if got, err := d.Seek(time.Second); err != nil || got < 0 {
			t.Errorf("seek: %v %v", got, err)
		}
	})
	t.Run("fragments", func(t *testing.T) {
		v, a := video(1, 30), sound(2, 60)
		for i := range v.samples {
			v.samples[i].cto = 100
		}
		b := fragmented(v, a, false, func(i int, tf []ftraf) { tf[0].tfdt = math.MaxInt64 - 50 + int64(i) })
		d := open(t, b)
		for _, p := range probetest.ReadAll(t, d) {
			if p.Track == 1 && (p.PTS < 0 || p.DTS < 0) {
				t.Errorf("a video packet at %v, decoded at %v", p.PTS, p.DTS)
			}
		}
		for _, at := range []time.Duration{0, time.Hour} {
			if got, err := d.Seek(at); err != nil || got < 0 {
				t.Errorf("seek to %v: %v %v", at, got, err)
			}
			if p, err := d.ReadPacket(); err != nil || p.Track == 1 && p.PTS < 0 {
				t.Errorf("after a seek to %v: %v %v", at, p.PTS, err)
			}
		}
	})
}

// TestFFprobe compares two files with ffprobe's view of them
// (testdata/*.ffprobe; see package probetest for the command). They were
// made by
//
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -f lavfi -i sine=frequency=440:sample_rate=48000:duration=2 -c:v libaom-av1 -cpu-used 8 -g 5 -b:v 50k -c:a libopus -b:a 24k -metadata title="AV1 test" av1-opus.mp4
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -f lavfi -i sine=frequency=440:sample_rate=48000:duration=2 -c:v libvpx-vp9 -g 5 -b:v 50k -c:a libopus -b:a 24k -movflags +frag_keyframe+empty_moov+default_base_moof+global_sidx vp9-opus-frag.mp4
//
// ffmpeg reads MP4 in the order of time, not of the file, so only each
// track's order is compared.
func TestFFprobe(t *testing.T) {
	for _, c := range []struct {
		file     string
		duration time.Duration
	}{
		{"av1-opus.mp4", 2 * time.Second},
		{"vp9-opus-frag.mp4", 2006542968}, // ffprobe: 2.006543
	} {
		t.Run(c.file, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + c.file)
			if err != nil {
				t.Fatal(err)
			}
			p, err := probetest.Read("testdata/" + c.file + ".ffprobe")
			if err != nil {
				t.Fatal(err)
			}
			d := open(t, b)
			if c.duration != 0 && d.Duration() != c.duration {
				t.Errorf("duration %v, want %v", d.Duration(), c.duration)
			}
			probetest.Check(t, d, p, false)
			probetest.CheckSeeks(t, d, p)
		})
	}
	d := open(t, mustRead(t, "testdata/av1-opus.mp4"))
	if d.Tags()["title"] != "AV1 test" {
		t.Errorf("tags %v", d.Tags())
	}
	if tr := d.Tracks(); tr[1].PreSkip != 312 || tr[0].FrameRate != 10 {
		t.Errorf("tracks %+v", tr)
	}
}

func mustRead(t *testing.T, name string) []byte {
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func FuzzOpen(f *testing.F) {
	v, a := video(1, 12), sound(2, 10)
	f.Add((&movie{tracks: []*mtrack{v, a}, timescale: 1000, udta: ilst(item("\xa9nam", "x"))}).bytes())
	v, a = video(1, 12), sound(2, 10)
	v.perChunk, v.stz2, v.co64 = []int{3, 2}, 8, true
	f.Add((&movie{tracks: []*mtrack{v, a}, timescale: 1000, moovLast: true}).bytes())
	f.Add(fragmented(video(1, 25), sound(2, 50), false, nil))
	f.Add(fragmented(video(1, 25), sound(2, 50), true, func(i int, tf []ftraf) { tf[0].tfdt = -1 }))
	for _, name := range []string{"av1-opus.mp4", "vp9-opus-frag.mp4"} {
		if b, err := os.ReadFile("testdata/" + name); err == nil {
			f.Add(b)
		}
	}
	f.Add(withSidx(fragmented(video(1, 50), sound(2, 100), false, nil), 0, 400, false))
	f.Add(withMfra(fragmented(video(1, 50), sound(2, 100), true, nil), 400))
	v, a = video(1, 50), sound(2, 100)
	v.edits, a.edits = []edit{{600, 0}, {200, -1}, {400, 1300}}, []edit{{600, 0}, {200, -1}, {400, 1300 * 48}}
	v.entries, v.entryOf = [][]byte{v.entry, visual("avc1", 64, 48)}, []int{1, 1, 1, 1, 2, 2, 2, 2, 3}
	f.Add((&movie{tracks: []*mtrack{v, a}, timescale: 1000}).bytes())
	f.Add(fragmented(v, a, true, nil))
	at := []time.Duration{ms(500), 0, time.Hour}
	f.Fuzz(func(t *testing.T, data []byte) {
		probetest.Exercise(t, data, mp4.Open, at)
	})
}

// TestLargeSeek seeks in 20 MB of fragments: the index reads the movie
// fragment boxes, not the media.
func TestLargeSeek(t *testing.T) {
	v, a := video(1, 2000), sound(2, 4000)
	for i := range v.samples {
		v.samples[i].data = bytes.Repeat([]byte{1, byte(i)}, 5<<10)
	}
	b := fragmented(v, a, false, nil)
	c := &probetest.Counter{R: bytes.NewReader(b)}
	d, err := mp4.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	c.N = 0
	got, err := d.Seek(ms(70350))
	if err != nil || got != ms(70000) {
		t.Fatalf("seek: %v %v", got, err)
	}
	if c.N > int64(len(b))/20 {
		t.Errorf("the seek read %d bytes of %d", c.N, len(b))
	}
	t.Logf("the seek read %d bytes of %d", c.N, len(b))
	if p, err := d.ReadPacket(); err != nil || p.Track != 1 || p.PTS != ms(70000) || !p.Key {
		t.Errorf("after the seek: %v %v", p.PTS, err)
	}
}

// matrix is a transformation matrix with its four numbers that turn.
func matrix(a, b, c, d int32) []byte {
	return cat(u32(uint32(a)), u32(uint32(b)), zeros(4), u32(uint32(c)), u32(uint32(d)), zeros(12), u32(1<<30))
}

// The matrix of a track turns it, and then that of the movie does, as in ffmpeg and
// in Chromium.
func TestTurn(t *testing.T) {
	const one = 1 << 16
	none, quarter := matrix(one, 0, 0, one), matrix(0, one, -one, 0) // clockwise
	for _, c := range []struct {
		name         string
		track, movie []byte
		want         orient.Turn
	}{
		{"none", none, none, orient.Turn{}},
		{"zeros", nil, nil, orient.Turn{}},
		{"90", quarter, none, orient.Turn{Swap: true, FlipX: true}},
		{"180", matrix(-one, 0, 0, -one), none, orient.Turn{FlipX: true, FlipY: true}},
		{"270", matrix(0, -one, one, 0), nil, orient.Turn{Swap: true, FlipY: true}},
		{"mirrored", matrix(-one, 0, 0, one), none, orient.Turn{FlipX: true}},
		{"mirrored and 90", matrix(0, one, one, 0), none, orient.Turn{Swap: true}},
		{"twice as large", matrix(0, 2*one, -2*one, 0), none, orient.Turn{Swap: true, FlipX: true}},
		{"45", matrix(46341, 46341, -46341, 46341), none, orient.Turn{}},
		{"the movie's", none, quarter, orient.Turn{Swap: true, FlipX: true}},
		{"both", quarter, quarter, orient.Turn{FlipX: true, FlipY: true}},
	} {
		v := video(1, 3)
		v.matrix = c.track
		m := &movie{tracks: []*mtrack{v}, timescale: 1000, duration: 120, matrix: c.movie}
		tr := open(t, m.bytes()).Tracks()[0]
		if tr.Turn != c.want || tr.Width != 64 || tr.Height != 48 || tr.DisplayWidth != 128 || tr.DisplayHeight != 48 || tr.Duration != 120*time.Millisecond {
			t.Errorf("%s: %+v, want %+v", c.name, tr, c.want)
		}
	}
}
