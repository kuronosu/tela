package matroska_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/container/internal/probetest"
	"github.com/kuronosu/tela/internal/video/container/matroska"
	"github.com/kuronosu/tela/internal/video/media"
)

func ms(v int) time.Duration { return time.Duration(v) * time.Millisecond }

// delay is the CodecDelay of the Opus track of the clip.
const delay = 6500 * time.Microsecond

// clip is 2 s of video at 25 frames per second, a key frame every 10, and
// Opus in packets of 20 ms laced four to a block: one cluster a second,
// so that key frames fall inside clusters. The video alternates
// SimpleBlocks and BlockGroups; the audio's lacing changes with the
// cluster.
type clip struct {
	f     file
	video []media.Packet
	audio []media.Packet
	all   []media.Packet // in file order
}

func vframe(i int) []byte { return bytes.Repeat([]byte{1, byte(i)}, 4+i%5) }
func aframe(i int) []byte { return bytes.Repeat([]byte{2, byte(i)}, 3+i%3) }

func makeClip(lacings ...int) *clip {
	if lacings == nil {
		lacings = []int{xiph, ebml}
	}
	c := &clip{}
	c.f = file{
		duration: 2000,
		title:    "A clip",
		tracks: [][]byte{
			videoTrack(1, "V_VP9", 64, 48, uintEl(idDefaultDur, 40e6), strEl(idLanguage, "eng"),
				el(idVideo, uintEl(idPixelW, 64), uintEl(idPixelH, 48), uintEl(idDisplayW, 128), uintEl(idDisplayH, 48))),
			audioTrack(2, "A_OPUS", 48000, 2, uintEl(idDefaultDur, 20e6), el(idCodecPriv, opusHead(2, 312)),
				uintEl(idCodecDelay, 6500000), uintEl(idFlagDefault, 0)),
		},
	}
	// The second Video element is the one read; the first stays for the
	// codec's sake. Drop it for clarity.
	c.f.tracks[0] = el(idTrackEntry, uintEl(idTrackNumber, 1), uintEl(idTrackUID, 101), uintEl(idTrackType, 1),
		strEl(idCodecID, "V_VP9"), uintEl(idDefaultDur, 40e6), strEl(idLanguage, "eng"),
		el(idVideo, uintEl(idPixelW, 64), uintEl(idPixelH, 48), uintEl(idDisplayW, 128), uintEl(idDisplayH, 48)))
	for cl := range 2 {
		var blocks [][]byte
		base := cl * 1000
		lacing := lacings[cl%len(lacings)]
		// Interleave: a video frame, then the audio up to its time.
		ai := cl * 50
		for vi := cl * 25; vi < cl*25+25; vi++ {
			at := vi * 40
			key := vi%10 == 0
			if vi%2 == 0 {
				blocks = append(blocks, simpleBlock(1, int16(at-base), key, noLacing, vframe(vi)))
			} else {
				blocks = append(blocks, blockGroup(1, int16(at-base), 40, !key, noLacing, vframe(vi)))
			}
			p := media.Packet{Track: 1, PTS: ms(at), DTS: ms(at), Duration: ms(40), Key: key, Data: vframe(vi)}
			c.video = append(c.video, p)
			c.all = append(c.all, p)
			for ai < cl*50+50 && ai*20 < at+40 {
				var frames [][]byte
				for k := range 4 {
					f := aframe(ai + k)
					if lacing == fixed {
						f = bytes.Repeat([]byte{2, byte(ai + k)}, 3)
					}
					frames = append(frames, f)
					at := ms((ai+k)*20) - delay
					p := media.Packet{Track: 2, PTS: at, DTS: at, Duration: ms(20), Key: true, Data: f}
					c.audio = append(c.audio, p)
					c.all = append(c.all, p)
				}
				blocks = append(blocks, simpleBlock(2, int16(ai*20-base), true, lacing, frames...))
				ai += 4
			}
		}
		c.f.clusters = append(c.f.clusters, cluster{time: uint64(base), blocks: blocks})
	}
	return c
}

// withCues adds a cue point at each video key frame.
func (c *clip) withCues() *clip {
	for i := 0; i < 50; i += 10 {
		c.f.cues = append(c.f.cues, cue{time: uint64(i * 40), track: 1, cluster: i / 25})
	}
	return c
}

func open(t *testing.T, b []byte) media.Demuxer {
	t.Helper()
	d, err := matroska.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func same(t *testing.T, got, want []media.Packet) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%d packets, want %d", len(got), len(want))
	}
	for i := range min(len(got), len(want)) {
		g, w := got[i], want[i]
		if g.Track != w.Track || g.PTS != w.PTS || g.DTS != w.DTS || g.Duration != w.Duration || g.Key != w.Key || !bytes.Equal(g.Data, w.Data) {
			t.Errorf("packet %d: track %d %v %v %v key %v %x; want track %d %v %v %v key %v %x", i,
				g.Track, g.PTS, g.DTS, g.Duration, g.Key, g.Data, w.Track, w.PTS, w.DTS, w.Duration, w.Key, w.Data)
			return
		}
	}
}

func TestRead(t *testing.T) {
	c := makeClip().withCues()
	c.f.tags = tags(map[string]string{"TITLE": "Tagged", "ARTIST": "Someone"}, 101, map[string]string{"DURATION": "00:00:02.000000000"})
	c.f.tagsAtEnd = true
	d := open(t, c.f.bytes())
	tr := d.Tracks()
	if len(tr) != 2 {
		t.Fatalf("%d tracks", len(tr))
	}
	v, a := tr[0], tr[1]
	if v.ID != 1 || v.Kind != media.KindVideo || v.Codec != media.VP9 || v.CodecName != "VP9" || v.Width != 64 ||
		v.Height != 48 || v.DisplayWidth != 128 || v.DisplayHeight != 48 || v.FrameRate != 25 || v.Language != "en" ||
		!v.Default || v.Duration != 2*time.Second {
		t.Errorf("video %+v", v)
	}
	if a.ID != 2 || a.Kind != media.KindAudio || a.Codec != media.Opus || a.SampleRate != 48000 || a.Channels != 2 ||
		a.PreSkip != 312 || a.Default || a.Language != "" || !bytes.Equal(a.CodecPrivate, opusHead(2, 312)) {
		t.Errorf("audio %+v", a)
	}
	if d.Duration() != 2*time.Second {
		t.Errorf("duration %v", d.Duration())
	}
	if tags := d.Tags(); tags["title"] != "Tagged" || tags["artist"] != "Someone" || len(tags) != 2 {
		t.Errorf("tags %v", tags)
	}
	same(t, probetest.ReadAll(t, d), c.all)

	// The title of the Info without Tags.
	c.f.tags = nil
	if tags := open(t, c.f.bytes()).Tags(); tags["title"] != "A clip" {
		t.Errorf("tags %v", tags)
	}
}

// TestTagDuration reads the DURATION tag of a track, and gives no duration
// for one whose fields do not fit in a time.Duration.
func TestTagDuration(t *testing.T) {
	for _, c := range []struct {
		tag  string
		want time.Duration
	}{
		{"01:02:03.5", time.Hour + 2*time.Minute + 3500*time.Millisecond},
		{"00:00:02.000000000", 2 * time.Second},
		{"00:00:1.25", 1250 * time.Millisecond},
		{"1000000:00:00", 1e6 * time.Hour},
		{"1000001:00:00", 0},
		{"00:9223372036854775807:00", 0},
		{"00:153722867280912931:00", 0},
		{"1000000:1000000:00", 1e6*time.Hour + 1e6*time.Minute},
		{"1000000:1000000:999999999.5", 1e6*time.Hour + 1e6*time.Minute + 999999999500*time.Millisecond},
		{"00:1000001:00", 0},
		{"00:00:9223372036.854775807", 0},
		{"00:00:1e300", 0},
		{"00:00:NaN", 0},
		{"00:00:Inf", 0},
		{"00:-1:00", 0},
	} {
		c0 := makeClip()
		c0.f.tags = tags(nil, 101, map[string]string{"DURATION": c.tag})
		if got := open(t, c0.f.bytes()).Tracks()[0].Duration; got != c.want {
			t.Errorf("DURATION %q: %v, want %v", c.tag, got, c.want)
		}
	}
}

func TestLacings(t *testing.T) {
	for _, l := range []int{xiph, ebml, fixed} {
		c := makeClip(l)
		same(t, probetest.ReadAll(t, open(t, c.f.bytes())), c.all)
	}
	// Without a DefaultDuration, the frames of a lace share the time of
	// the block, or split its BlockDuration.
	f := file{tracks: [][]byte{audioTrack(1, "A_VORBIS", 44100, 1, el(idCodecPriv, []byte{2, 1, 1, 'a', 'b', 'c'}))},
		clusters: []cluster{{time: 100, blocks: [][]byte{
			simpleBlock(1, 0, true, xiph, []byte("one"), []byte("two"), []byte("three")),
			blockGroup(1, 50, 30, false, ebml, []byte("aa"), []byte("bbbb"), bytes.Repeat([]byte("c"), 300)),
		}}}}
	d := open(t, f.bytes())
	if tr := d.Tracks()[0]; tr.Codec != media.Vorbis || tr.SampleRate != 44100 || tr.Channels != 1 || !bytes.Equal(tr.CodecPrivate, []byte{2, 1, 1, 'a', 'b', 'c'}) {
		t.Errorf("track %+v", tr)
	}
	same(t, probetest.ReadAll(t, d), []media.Packet{
		{Track: 1, PTS: ms(100), DTS: ms(100), Key: true, Data: []byte("one")},
		{Track: 1, PTS: ms(100), DTS: ms(100), Key: true, Data: []byte("two")},
		{Track: 1, PTS: ms(100), DTS: ms(100), Key: true, Data: []byte("three")},
		{Track: 1, PTS: ms(150), DTS: ms(150), Duration: ms(10), Key: true, Data: []byte("aa")},
		{Track: 1, PTS: ms(160), DTS: ms(160), Duration: ms(10), Key: true, Data: []byte("bbbb")},
		{Track: 1, PTS: ms(170), DTS: ms(170), Duration: ms(10), Key: true, Data: bytes.Repeat([]byte("c"), 300)},
	})
}

func TestUnknownSizes(t *testing.T) {
	c := makeClip()
	c.f.unknownSeg = true
	for i := range c.f.clusters {
		c.f.clusters[i].unknown = true
	}
	b := c.f.bytes()
	same(t, probetest.ReadAll(t, open(t, b)), c.all)
	d, err := matroska.Open(probetest.OneWay(bytes.NewReader(b)))
	if err != nil {
		t.Fatal(err)
	}
	same(t, probetest.ReadAll(t, d), c.all)
	if _, err := d.Seek(0); !errors.Is(err, media.ErrNoSeek) {
		t.Errorf("seek: %v", err)
	}
	checkSeeks(t, open(t, b), c)
}

func TestTimestampScale(t *testing.T) {
	// Ticks of 0.1 ms.
	f := file{scale: 100000, tracks: [][]byte{videoTrack(1, "V_VP8", 32, 32)}, clusters: []cluster{
		{time: 10000, blocks: [][]byte{
			simpleBlock(1, 0, true, noLacing, []byte{0}),
			blockGroup(1, 400, 400, true, noLacing, []byte{1}),
			simpleBlock(1, -5, false, noLacing, []byte{2}),
		}},
	}}
	same(t, probetest.ReadAll(t, open(t, f.bytes())), []media.Packet{
		{Track: 1, PTS: ms(1000), DTS: ms(1000), Key: true, Data: []byte{0}},
		{Track: 1, PTS: ms(1040), DTS: ms(1040), Duration: ms(40), Data: []byte{1}},
		{Track: 1, PTS: ms(1000) - 500*time.Microsecond, DTS: ms(1000) - 500*time.Microsecond, Data: []byte{2}},
	})
}

// checkSeeks seeks around every key frame of the clip.
func checkSeeks(t *testing.T, d media.Demuxer, c *clip) {
	t.Helper()
	for _, s := range []struct{ at, want time.Duration }{
		{ms(0), 0}, {-time.Second, 0}, {ms(399), 0}, {ms(400), ms(400)}, {ms(500), ms(400)},
		{ms(950), ms(800)}, {ms(1000), ms(800)}, {ms(1199), ms(800)}, {ms(1200), ms(1200)},
		{ms(1900), ms(1600)}, {time.Hour, ms(1600)},
	} {
		got, err := d.Seek(s.at)
		if err != nil {
			t.Fatal(err)
		}
		if got != s.want {
			t.Errorf("seek to %v reached %v, want %v", s.at, got, s.want)
		}
		ps := probetest.ReadAll(t, d)
		// What follows is the video from the key frame on and the audio
		// from the packet that holds it.
		var want []media.Packet
		for _, p := range c.all {
			if p.Track == 1 && p.PTS >= s.want || p.Track == 2 && p.PTS+p.Duration > s.want {
				want = append(want, p)
			}
		}
		if len(ps) == 0 || ps[0].Track == 1 && !ps[0].Key {
			t.Errorf("seek to %v: %d packets", s.at, len(ps))
			continue
		}
		byTrack := func(ps []media.Packet, tr int) (out []media.Packet) {
			for _, p := range ps {
				if p.Track == tr {
					out = append(out, p)
				}
			}
			return out
		}
		for tr := 1; tr <= 2; tr++ {
			g, w := byTrack(ps, tr), byTrack(want, tr)
			if len(g) != len(w) || len(g) > 0 && g[0].PTS != w[0].PTS {
				t.Errorf("seek to %v: track %d has %d packets, want %d", s.at, tr, len(g), len(w))
			}
		}
	}
}

func TestSeek(t *testing.T) {
	c := makeClip().withCues()
	checkSeeks(t, open(t, c.f.bytes()), c)
	// Cues before the clusters.
	c.f.cuesFirst = true
	checkSeeks(t, open(t, c.f.bytes()), c)
	// Cues that list only the first key frame of each cluster: the others
	// are found by scanning.
	c.f.cues = []cue{{0, 1, 0}, {1200, 1, 1}}
	checkSeeks(t, open(t, c.f.bytes()), c)
	// No Cues.
	c.f.cues = nil
	checkSeeks(t, open(t, c.f.bytes()), c)
}

// TestSeekSparseKeys seeks in clusters of one frame each with no Cues, and
// key frames far apart, as a recording of MediaRecorder or WebRTC may have
// them: the seek finds the last key frame at or before the time however far
// back it is, reading the headers of the blocks and not their data.
func TestSeekSparseKeys(t *testing.T) {
	f := file{tracks: [][]byte{videoTrack(1, "V_VP9", 64, 48)}}
	for i := range 200 {
		f.clusters = append(f.clusters, cluster{time: uint64(i * 40), blocks: [][]byte{
			simpleBlock(1, 0, i == 0 || i == 70, noLacing, bytes.Repeat([]byte{byte(i)}, 16<<10))}})
	}
	b := f.bytes()
	c := &probetest.Counter{R: bytes.NewReader(b)}
	d, err := matroska.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct{ at, want time.Duration }{
		{ms(150 * 40), ms(70 * 40)},
		{ms(199 * 40), ms(70 * 40)},
		{ms(70 * 40), ms(70 * 40)},
		{ms(70*40 - 1), 0},
		{ms(30 * 40), 0},
		{time.Hour, ms(70 * 40)},
	} {
		c.N = 0
		got, err := d.Seek(s.at)
		if err != nil || got != s.want {
			t.Errorf("seek to %v: %v %v, want %v", s.at, got, err, s.want)
			continue
		}
		t.Logf("seek to %v read %d bytes of %d", s.at, c.N, len(b))
		if c.N > int64(len(b))/4 {
			t.Errorf("seek to %v read %d bytes of %d", s.at, c.N, len(b))
		}
		if p, err := d.ReadPacket(); err != nil || p.PTS != s.want || !p.Key {
			t.Errorf("after the seek to %v: %v %v %v", s.at, p.PTS, p.Key, err)
		}
	}
}

func TestSeekAudio(t *testing.T) {
	c := makeClip()
	c.f.tracks = c.f.tracks[1:]
	for i := range c.f.clusters {
		var blocks [][]byte
		for _, b := range c.f.clusters[i].blocks {
			// The SimpleBlocks of track 2: the byte after the size.
			if b[0] == idSimpleBlock && (b[1]&0x80 != 0 && b[2] == 0x82 || b[1]&0x40 != 0 && b[3] == 0x82) {
				blocks = append(blocks, b)
			}
		}
		c.f.clusters[i].blocks = blocks
	}
	d := open(t, c.f.bytes())
	got, err := d.Seek(ms(1010) - delay)
	if err != nil || got != ms(1010)-delay {
		t.Fatalf("seek %v %v", got, err)
	}
	p, err := d.ReadPacket()
	if err != nil || p.PTS != ms(1000)-delay || p.Duration != ms(20) {
		t.Errorf("after the seek: %v %v %v", p.PTS, p.Duration, err)
	}
}

func TestEncodings(t *testing.T) {
	strip := el(idEncodings, el(idEncoding, uintEl(idEncScope, 1),
		el(idCompression, uintEl(idCompAlgo, 3), el(idCompSetting, []byte{0xaa, 0xbb}))))
	f := file{docType: "matroska", tracks: [][]byte{videoTrack(1, "V_VP8", 32, 32, strip)},
		clusters: []cluster{{blocks: [][]byte{simpleBlock(1, 0, true, noLacing, []byte{1, 2})}}}}
	p, err := open(t, f.bytes()).ReadPacket()
	if err != nil || !bytes.Equal(p.Data, []byte{0xaa, 0xbb, 1, 2}) {
		t.Errorf("header stripping: %x %v", p.Data, err)
	}
	enc := el(idEncodings, el(idEncoding, uintEl(0x5033, 1)))
	f.tracks = [][]byte{videoTrack(1, "V_VP8", 32, 32, enc)}
	if tr := open(t, f.bytes()).Tracks()[0]; tr.Codec != media.CodecUnknown || tr.CodecName != "VP8 (encrypted)" {
		t.Errorf("encrypted: %+v", tr)
	}
}

// TestPreSkipOfZlib reads the pre-skip of an Opus track in a CodecPrivate that
// is compressed.
func TestPreSkipOfZlib(t *testing.T) {
	f := file{tracks: [][]byte{audioTrack(1, "A_OPUS", 48000, 2, el(idCodecPriv, deflate(opusHead(2, 312))),
		encoding(2, 0, nil))}, clusters: []cluster{{}}}
	tr := open(t, f.bytes()).Tracks()[0]
	if tr.PreSkip != 312 || !bytes.Equal(tr.CodecPrivate, opusHead(2, 312)) {
		t.Errorf("pre-skip %d, CodecPrivate %x", tr.PreSkip, tr.CodecPrivate)
	}
}

func deflate(b []byte) []byte {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write(b)
	_ = w.Close()
	return z.Bytes()
}

// encoding is the ContentEncodings of a track: algo 3 is header stripping
// with settings, 0 zlib; scope 1 is the frames, 2 the CodecPrivate.
func encoding(scope, algo uint64, settings []byte) []byte {
	comp := [][]byte{uintEl(idCompAlgo, algo)}
	if settings != nil {
		comp = append(comp, el(idCompSetting, settings))
	}
	return el(idEncodings, el(idEncoding, uintEl(idEncScope, scope), uintEl(0x5033, 0), el(idCompression, comp...)))
}

// TestEncodingsLaced undoes the header stripping and the zlib compression of
// each frame of laced blocks.
func TestEncodingsLaced(t *testing.T) {
	frames := [][]byte{[]byte("one"), []byte("two!"), {}, []byte("four")}
	for _, c := range []struct {
		name string
		enc  []byte
		in   func([]byte) []byte
		out  func([]byte) []byte
	}{
		{"stripping", encoding(1, 3, []byte{0x0b, 0x77}), func(f []byte) []byte { return f },
			func(f []byte) []byte { return cat([]byte{0x0b, 0x77}, f) }},
		{"zlib", encoding(1, 0, nil), deflate, func(f []byte) []byte { return f }},
	} {
		for _, lacing := range []int{xiph, ebml} {
			var in [][]byte
			for _, f := range frames {
				in = append(in, c.in(f))
			}
			f := file{tracks: [][]byte{audioTrack(1, "A_OPUS", 48000, 2, c.enc)},
				clusters: []cluster{{blocks: [][]byte{simpleBlock(1, 0, true, lacing, in...)}}}}
			got := probetest.ReadAll(t, open(t, f.bytes()))
			if len(got) != len(frames) {
				t.Fatalf("%s, lacing %d: %d packets", c.name, lacing, len(got))
			}
			for i, p := range got {
				if !bytes.Equal(p.Data, c.out(frames[i])) {
					t.Errorf("%s, lacing %d: frame %d is %x", c.name, lacing, i, p.Data)
				}
			}
		}
	}
	// A frame that zlib cannot inflate is dropped, the others stay.
	f := file{tracks: [][]byte{audioTrack(1, "A_OPUS", 48000, 2, encoding(1, 0, nil))},
		clusters: []cluster{{blocks: [][]byte{simpleBlock(1, 0, true, xiph, deflate([]byte("a")), []byte("junk"), deflate([]byte("c")))}}}}
	got := probetest.ReadAll(t, open(t, f.bytes()))
	if len(got) != 2 || string(got[0].Data) != "a" || string(got[1].Data) != "c" {
		t.Errorf("a damaged frame: %d packets", len(got))
	}
}

// TestEncodingsBudget: the frames of a block after header stripping or zlib
// have a budget, and so have the CodecPrivates of the tracks after zlib, so
// that a small file cannot make the demuxer allocate far more than it holds.
func TestEncodingsBudget(t *testing.T) {
	// 256 empty frames in a few bytes, each given 1 MB of stripped header.
	empty := make([][]byte, 256)
	for i := range empty {
		empty[i] = []byte{}
	}
	// 256 frames of 1 MB of zeros, 1 KB each with zlib.
	zeros := make([][]byte, 256)
	z := deflate(make([]byte, 1<<20))
	for i := range zeros {
		zeros[i] = z
	}
	for _, c := range []struct {
		name  string
		enc   []byte
		block []byte
	}{
		{"stripping", encoding(1, 3, bytes.Repeat([]byte{7}, 1<<20)), simpleBlock(1, 0, true, fixed, empty...)},
		{"zlib", encoding(1, 0, nil), simpleBlock(1, 0, true, xiph, zeros...)},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := file{tracks: [][]byte{audioTrack(1, "A_OPUS", 48000, 2, c.enc)},
				clusters: []cluster{{blocks: [][]byte{c.block, simpleBlock(1, 0, true, noLacing, []byte{1})}}}}
			b := f.bytes()
			var err error
			n := probetest.Allocated(func() {
				d := open(t, b)
				_, err = d.ReadPacket()
			})
			if !errors.Is(err, media.ErrFormat) {
				t.Errorf("read: %v", err)
			}
			t.Logf("a file of %d KB: %d KB allocated", len(b)>>10, n>>10)
			if n > 8<<20 {
				t.Errorf("a file of %d KB: %d MB allocated", len(b)>>10, n>>20)
			}
		})
	}

	// 16 tracks, each with a CodecPrivate of 4 MB of zeros, 4 KB with zlib.
	t.Run("CodecPrivate", func(t *testing.T) {
		priv := deflate(make([]byte, 4<<20))
		f := file{clusters: []cluster{{blocks: [][]byte{simpleBlock(1, 0, true, noLacing, []byte{1})}}}}
		for i := range 16 {
			f.tracks = append(f.tracks, audioTrack(uint64(i+1), "A_OPUS", 48000, 2, el(idCodecPriv, priv), encoding(2, 0, nil)))
		}
		b := f.bytes()
		var err error
		n := probetest.Allocated(func() {
			var d media.Demuxer
			if d, err = matroska.Open(bytes.NewReader(b)); err == nil {
				_ = d.Tracks()
			}
		})
		if !errors.Is(err, media.ErrFormat) {
			t.Errorf("open: %v", err)
		}
		t.Logf("a file of %d KB: %d MB allocated", len(b)>>10, n>>20)
		if n > 40<<20 {
			t.Errorf("a file of %d KB: %d MB allocated", len(b)>>10, n>>20)
		}
		// Within the budget, the CodecPrivates are inflated.
		f.tracks = f.tracks[:2]
		for _, tr := range open(t, f.bytes()).Tracks() {
			if len(tr.CodecPrivate) != 4<<20 {
				t.Errorf("track %d: a CodecPrivate of %d bytes", tr.ID, len(tr.CodecPrivate))
			}
		}
	})
}

func TestCodecs(t *testing.T) {
	for _, c := range []struct {
		entry []byte
		codec media.Codec
		name  string
		kind  media.Kind
	}{
		{videoTrack(1, "V_MPEG4/ISO/AVC", 32, 32), media.H264, "H.264", media.KindVideo},
		{videoTrack(1, "V_AV1", 32, 32), media.AV1, "AV1", media.KindVideo},
		{videoTrack(1, "V_VP8", 32, 32), media.VP8, "VP8", media.KindVideo},
		{audioTrack(1, "A_AAC/MPEG4/LC", 44100, 2), media.AAC, "AAC", media.KindAudio},
		{audioTrack(1, "A_WHATEVER", 44100, 2), media.CodecUnknown, "A_WHATEVER", media.KindAudio},
		{el(idTrackEntry, uintEl(idTrackNumber, 1), uintEl(idTrackType, 0x11), strEl(idCodecID, "S_TEXT/UTF8")),
			media.CodecUnknown, "SubRip", media.KindSubtitle},
	} {
		f := file{docType: "matroska", tracks: [][]byte{c.entry}}
		tr := open(t, f.bytes()).Tracks()[0]
		if tr.Codec != c.codec || tr.CodecName != c.name || tr.Kind != c.kind {
			t.Errorf("%s: %v %q %v", c.name, tr.Codec, tr.CodecName, tr.Kind)
		}
	}
	// A display size in an aspect ratio.
	f := file{tracks: [][]byte{el(idTrackEntry, uintEl(idTrackNumber, 1), uintEl(idTrackType, 1), strEl(idCodecID, "V_VP9"),
		el(idVideo, uintEl(idPixelW, 640), uintEl(idPixelH, 480), uintEl(idDisplayW, 16), uintEl(idDisplayH, 9), uintEl(idDisplayUnit, 3)))}}
	if tr := open(t, f.bytes()).Tracks()[0]; tr.DisplayWidth != 853 || tr.DisplayHeight != 480 {
		t.Errorf("aspect ratio: %dx%d", tr.DisplayWidth, tr.DisplayHeight)
	}
}

func TestDamaged(t *testing.T) {
	c := makeClip()
	b := c.f.bytes()
	// Cut: the packets before the cut.
	got := probetest.ReadAll(t, open(t, b[:len(b)-30]))
	if len(got) == 0 || len(got) >= len(c.all) {
		t.Errorf("a cut file: %d packets", len(got))
	}
	same(t, got, c.all[:len(got)])
	for _, x := range []struct {
		name string
		b    []byte
	}{
		{"nothing", nil},
		{"not EBML", []byte("RIFF....WAVE")},
		{"another document", (&file{docType: "mka2", tracks: c.f.tracks}).bytes()},
		{"no tracks", (&file{}).bytes()[:60]},
		{"no segment", el(idEBML, strEl(idDocType, "webm"))},
	} {
		if _, err := matroska.Open(bytes.NewReader(x.b)); !errors.Is(err, media.ErrFormat) {
			t.Errorf("%s: %v", x.name, err)
		}
	}
	// Cut in an element before the clusters, read from a source that
	// cannot seek: a file with no packet (a fuzzer's find).
	cut := cat(el(idEBML, strEl(idDocType, "webm")), elUnknown(idSegment, el(idTracks, c.f.tracks[1]),
		idBytes(idVoid), size(1000), make([]byte, 10)))
	d, err := matroska.Open(probetest.OneWay(bytes.NewReader(cut)))
	if err != nil {
		t.Fatalf("cut before the clusters: %v", err)
	}
	if _, err := d.ReadPacket(); err != io.EOF {
		t.Errorf("cut before the clusters: %v", err)
	}
	// Blocks of an unknown track, with bad lacing, too short: dropped.
	f := file{tracks: c.f.tracks[1:], clusters: []cluster{{blocks: [][]byte{
		simpleBlock(9, 0, true, noLacing, []byte("x")),
		el(idSimpleBlock, []byte{0x82, 0, 0, 0x82, 5, 1, 2}), // Xiph, 6 frames in 2 bytes
		el(idSimpleBlock, []byte{0x82, 0, 0, 0x86, 2, 1, 2}), // EBML, cut sizes
		el(idSimpleBlock, []byte{0x82, 0, 0, 0x84, 1, 1, 2, 3}),
		el(idSimpleBlock, []byte{0x82}),
		simpleBlock(2, 0, true, noLacing, []byte("ok")),
	}}}}
	got = probetest.ReadAll(t, open(t, f.bytes()))
	if len(got) != 1 || string(got[0].Data) != "ok" {
		t.Errorf("damaged blocks: %d packets", len(got))
	}
}

// TestResync reads a file damaged in its first Cluster: what is before the
// damage, and the next Cluster.
func TestResync(t *testing.T) {
	const at = 10 // the block that is damaged
	c := makeClip()
	c.f.clusters[0].blocks = c.f.clusters[0].blocks[:at]
	want := probetest.ReadAll(t, open(t, c.f.bytes()))
	for _, x := range []struct {
		name    string
		unknown bool // the sizes of the Clusters
		bad     []byte
	}{
		{"zeros", false, make([]byte, 40)},
		{"zeros, sizes unknown", true, make([]byte, 40)},
		{"a size past the Cluster", false, cat(idBytes(idSimpleBlock), size(3000), []byte{0x81, 0, 0, 0x80})},
		{"a size past the file", true, cat(idBytes(idSimpleBlock), size(1<<40), []byte{0x81, 0, 0, 0x80})},
		{"a size unknown", true, cat(idBytes(idSimpleBlock), unknown, []byte{0x81, 0, 0, 0x80})},
		{"a part of a Cluster", true, cat([]byte{0}, idBytes(idCluster), []byte{0x40, 0, 0, 0})},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := makeClip()
			for i := range c.f.clusters {
				c.f.clusters[i].unknown = x.unknown
			}
			c.f.clusters[0].blocks[at] = x.bad
			b := c.f.bytes()
			d := open(t, b)
			same(t, probetest.ReadAll(t, d), want)
			for _, to := range []int{0, 1500, 1999} {
				got, err := d.Seek(ms(to))
				if want := ms(to / 400 * 400); err != nil || got != want {
					t.Errorf("seek to %d ms: %v %v, want %v", to, got, err, want)
				}
			}
			d, err := matroska.Open(probetest.OneWay(bytes.NewReader(b)))
			if err != nil {
				t.Fatal(err)
			}
			same(t, probetest.ReadAll(t, d), want)
		})
	}
	// The size of the Cluster itself.
	b := makeClip().f.bytes()
	i := bytes.Index(b, idBytes(idCluster)) + 4
	for _, n := range []uint16{100, 0x3ff0} {
		binary.BigEndian.PutUint16(b[i:], 0x4000|n)
		got := probetest.ReadAll(t, open(t, b))
		c := makeClip()
		next := c.all[slices.IndexFunc(c.all, func(p media.Packet) bool { return p.PTS == ms(1000) }):]
		if len(got) < len(next) {
			t.Fatalf("a Cluster of %d bytes: %d packets", n, len(got))
		}
		same(t, got[len(got)-len(next):], next)
	}
}

// TestLastDuration finds how long a file lasts that does not say it.
func TestLastDuration(t *testing.T) {
	c := makeClip()
	c.f.duration, c.f.unknownSeg, c.f.clusters[1].unknown = 0, true, true
	last := c.audio[len(c.audio)-1]
	if d := open(t, c.f.bytes()); d.Duration() != last.PTS+last.Duration {
		t.Errorf("duration %v, want %v", d.Duration(), last.PTS+last.Duration)
	} else {
		same(t, probetest.ReadAll(t, d), c.all)
	}
	if d, err := matroska.Open(probetest.OneWay(bytes.NewReader(c.f.bytes()))); err != nil || d.Duration() != 0 {
		t.Errorf("duration %v of a source that cannot seek, %v", d.Duration(), err)
	}
	// Only what is in the end of the file is read.
	for _, c := range []struct {
		frame, last int // the sizes of a frame, and of those of the last Cluster
		want        time.Duration
		limit       int64
	}{
		{4 << 10, 4 << 10, ms(20000), 400 << 10}, // the last frame lasts as long as the one before
		{50 << 10, 50 << 10, ms(20000), 2700 << 10},
		{4 << 10, 700 << 10, 0, 17 << 20},
	} {
		f := file{tracks: [][]byte{videoTrack(1, "V_VP9", 32, 32)}}
		for cl := range 20 {
			var blocks [][]byte
			for i := range 25 {
				n := c.frame
				if cl == 19 {
					n = c.last
				}
				blocks = append(blocks, simpleBlock(1, int16(i*40), i%5 == 0, noLacing, make([]byte, n)))
			}
			f.clusters = append(f.clusters, cluster{time: uint64(cl * 1000), blocks: blocks})
		}
		b := f.bytes()
		r := &probetest.Counter{R: bytes.NewReader(b)}
		d, err := matroska.Open(r)
		if err != nil {
			t.Fatal(err)
		}
		if d.Duration() != c.want || r.N > c.limit {
			t.Errorf("duration %v, want %v, with %d bytes read of %d", d.Duration(), c.want, r.N, len(b))
		}
		t.Logf("%d bytes read of %d", r.N, len(b))
	}
}

// TestSelect reads the sound only.
func TestSelect(t *testing.T) {
	c := makeClip().withCues()
	d := open(t, c.f.bytes())
	d.(media.Selector).Select(2)
	same(t, probetest.ReadAll(t, d), c.audio)
	if got, err := d.Seek(ms(1500)); err != nil || got != ms(1500) {
		t.Errorf("seek: %v %v", got, err)
	}
	if p, err := d.ReadPacket(); err != nil || p.Track != 2 || p.PTS > ms(1500) || p.PTS+p.Duration <= ms(1500) {
		t.Errorf("after the seek: %d %v %v", p.Track, p.PTS, err)
	}
	f := file{tracks: [][]byte{videoTrack(1, "V_VP9", 32, 32), audioTrack(2, "A_OPUS", 48000, 2)}, duration: 10000}
	for i := range 10 {
		f.clusters = append(f.clusters, cluster{time: uint64(i * 1000), blocks: [][]byte{
			simpleBlock(1, 0, true, noLacing, make([]byte, 1<<20)), simpleBlock(2, 0, true, noLacing, []byte("sound"))}})
	}
	b := f.bytes()
	r := &probetest.Counter{R: bytes.NewReader(b)}
	d, err := matroska.Open(r)
	if err != nil {
		t.Fatal(err)
	}
	d.(media.Selector).Select(2)
	if n := len(probetest.ReadAll(t, d)); n != 10 || r.N > int64(len(b))/10 {
		t.Errorf("%d packets, %d bytes read of %d", n, r.N, len(b))
	}
}

func TestHostile(t *testing.T) {
	head := el(idEBML, strEl(idDocType, "webm"))
	tracks := el(idTracks, audioTrack(1, "A_OPUS", 48000, 2))
	for _, x := range []struct {
		name string
		b    []byte
	}{
		{"a block of 4 GB", cat(head, elUnknown(idSegment, tracks, elUnknown(idCluster,
			idBytes(idSimpleBlock), size(0xfffffff0), []byte{0x81, 0, 0, 0x80})))},
		{"a block of 60 MB", cat(head, elUnknown(idSegment, tracks, elUnknown(idCluster,
			idBytes(idSimpleBlock), size(60<<20), []byte{0x81, 0, 0, 0x80})))},
		{"Tracks of 1 TB", cat(head, elUnknown(idSegment, idBytes(idTracks), size(1<<40), tracks))},
		{"a SeekHead to far away", cat(head, elUnknown(idSegment,
			el(idSeekHead, el(idSeek, el(idSeekID, idBytes(idTags)), uintEl(idSeekPos, 1<<50))), tracks))},
		{"Cues of 1 TB", cat(head, elUnknown(idSegment, tracks, idBytes(idCues), size(1<<40)))},
	} {
		t.Run(x.name, func(t *testing.T) {
			n := probetest.Allocated(func() {
				d, err := matroska.Open(bytes.NewReader(x.b))
				if err != nil {
					if !errors.Is(err, media.ErrFormat) {
						t.Errorf("open: %v", err)
					}
					return
				}
				for range 100 {
					if _, err := d.ReadPacket(); err != nil {
						if err != io.EOF && !errors.Is(err, media.ErrFormat) {
							t.Errorf("read: %v", err)
						}
						break
					}
				}
				_, _ = d.Seek(time.Second)
			})
			if n > 1<<20 {
				t.Errorf("%d bytes allocated", n)
			}
		})
	}
}

// TestFFprobe compares three files with ffprobe's view of them
// (testdata/*.ffprobe; see package probetest for the command). They were
// made by
//
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -f lavfi -i sine=frequency=440:sample_rate=48000:duration=2 -c:v libvpx-vp9 -g 5 -b:v 50k -c:a libopus -b:a 24k -metadata title="Test pattern" -metadata artist="Tela" vp9-opus.webm
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -c:v libvpx -g 4 -b:v 50k vp8.webm
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -f lavfi -i sine=frequency=440:sample_rate=44100:duration=2 -c:v libvpx -g 5 -b:v 50k -c:a libvorbis -q:a 0 -f matroska - > vp8-vorbis-nocues.mkv
//
// The last one, written to a pipe, has a Segment of unknown size, no Cues and
// no duration.
func TestFFprobe(t *testing.T) {
	for _, c := range []struct {
		file     string
		duration time.Duration
	}{
		{"vp9-opus.webm", ms(2008)},
		{"vp8.webm", 2 * time.Second},
		{"vp8-vorbis-nocues.mkv", 2000097506}, // of its last blocks; ffprobe tells none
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
			if d.Duration() != c.duration {
				t.Errorf("duration %v, want %v", d.Duration(), c.duration)
			}
			probetest.Check(t, d, p, true)
			probetest.CheckSeeks(t, d, p)
		})
	}
	d := open(t, mustRead(t, "testdata/vp9-opus.webm"))
	if tags := d.Tags(); tags["title"] != "Test pattern" || tags["artist"] != "Tela" {
		t.Errorf("tags %v", tags)
	}
	if tr := d.Tracks(); tr[1].PreSkip != 312 || tr[0].FrameRate != 10 || tr[0].Duration != 2*time.Second {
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
	c := makeClip().withCues()
	c.f.tags = tags(map[string]string{"TITLE": "x"}, 101, map[string]string{"DURATION": "00:00:02.000000000"})
	f.Add(c.f.bytes())
	c = makeClip(fixed)
	c.f.unknownSeg = true
	c.f.clusters[1].unknown = true
	f.Add(c.f.bytes())
	c = makeClip()
	c.f.duration, c.f.clusters[0].unknown = 0, true
	c.f.clusters[0].blocks[10] = cat([]byte{0}, idBytes(idCluster), []byte{0x40, 0, 0, 0})
	f.Add(c.f.bytes())
	for _, name := range []string{"vp9-opus.webm", "vp8.webm", "vp8-vorbis-nocues.mkv"} {
		if b, err := os.ReadFile("testdata/" + name); err == nil {
			f.Add(b)
		}
	}
	at := []time.Duration{ms(500), 0, time.Hour}
	f.Fuzz(func(t *testing.T, data []byte) {
		probetest.Exercise(t, data, matroska.Open, at)
	})
}

// TestLargeSeek seeks in 20 MB of clusters without Cues: the scan reads
// the headers of the clusters, and of the blocks of one.
func TestLargeSeek(t *testing.T) {
	f := file{tracks: [][]byte{videoTrack(1, "V_VP9", 32, 32)}}
	for cl := range 200 {
		var blocks [][]byte
		for i := range 25 {
			blocks = append(blocks, simpleBlock(1, int16(i*40), i%5 == 0, noLacing, bytes.Repeat([]byte{byte(i)}, 4<<10)))
		}
		f.clusters = append(f.clusters, cluster{time: uint64(cl * 1000), blocks: blocks})
	}
	b := f.bytes()
	c := &probetest.Counter{R: bytes.NewReader(b)}
	d, err := matroska.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	c.N = 0
	got, err := d.Seek(ms(150390))
	if err != nil || got != ms(150200) {
		t.Fatalf("seek: %v %v", got, err)
	}
	t.Logf("the seek read %d bytes of %d", c.N, len(b))
	if c.N > int64(len(b))/20 {
		t.Errorf("the seek read %d bytes of %d", c.N, len(b))
	}
	if p, err := d.ReadPacket(); err != nil || p.PTS != ms(150200) || !p.Key {
		t.Errorf("after the seek: %v %v", p.PTS, err)
	}
}

// What ffmpeg writes for its -display_rotation and -display_hflip, and what
// Chromium shows for it.
func TestProjection(t *testing.T) {
	deg := func(typ uint64, yaw, pitch, roll float64) []byte {
		return el(idProjection, uintEl(idProjType, typ), floatEl(idProjYaw, yaw), floatEl(idProjPitch, pitch), floatEl(idProjRoll, roll))
	}
	for _, c := range []struct {
		name string
		el   []byte
		want orient.Turn
	}{
		{"none", nil, orient.Turn{}},
		{"0", deg(0, 0, 0, 0), orient.Turn{}},
		{"90", deg(0, 0, 0, 90), orient.Turn{Swap: true, FlipY: true}},
		{"-90", deg(0, 0, 0, -90), orient.Turn{Swap: true, FlipX: true}},
		{"270", deg(0, 0, 0, 270), orient.Turn{Swap: true, FlipX: true}},
		{"180", deg(0, 0, 0, 180), orient.Turn{FlipX: true, FlipY: true}},
		{"-180", deg(0, 0, 0, -180), orient.Turn{FlipX: true, FlipY: true}},
		{"mirrored", deg(0, 180, 0, 0), orient.Turn{FlipX: true}},
		{"mirrored and 90", deg(0, 180, 0, 90), orient.Turn{Swap: true}},
		{"mirrored and -90", deg(0, 180, 0, -90), orient.Turn{Swap: true, FlipX: true, FlipY: true}},
		{"30", deg(0, 0, 0, 30), orient.Turn{}},
		{"not a number", deg(0, 0, 0, math.NaN()), orient.Turn{}},
		{"huge", deg(0, 0, 0, 90e300), orient.Turn{}},
		{"looking up", deg(0, 0, 90, 90), orient.Turn{}},
		{"a sphere", deg(1, 0, 0, 90), orient.Turn{}},
	} {
		f := file{tracks: [][]byte{el(idTrackEntry, uintEl(idTrackNumber, 1), uintEl(idTrackType, 1), strEl(idCodecID, "V_VP9"),
			el(idVideo, uintEl(idPixelW, 64), uintEl(idPixelH, 48), c.el))}}
		if tr := open(t, f.bytes()).Tracks()[0]; tr.Turn != c.want || tr.Width != 64 || tr.Height != 48 {
			t.Errorf("%s: %+v, want %+v", c.name, tr, c.want)
		}
	}
}
