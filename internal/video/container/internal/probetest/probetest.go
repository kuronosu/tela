// Package probetest compares what a demuxer reads with what ffprobe said of
// the same file, for the tests of the containers. Its input is the output
// of
//
//	ffprobe -v error -show_entries stream=index,codec_name,time_base,width,height,sample_rate,channels,duration_ts:format=duration:packet=stream_index,pts,dts,duration,size,flags -of compact FILE > FILE.ffprobe
//
// kept next to the file, so that the tests do not need ffprobe.
package probetest

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// Stream is a stream as ffprobe lists it.
type Stream struct {
	Codec                               string
	Num, Den                            int64
	Width, Height, SampleRate, Channels int
}

// Packet is a packet as ffprobe lists it, its times in the stream's units
// (Duration -1 when ffprobe gives none).
type Packet struct {
	Stream             int
	PTS, DTS, Duration int64
	Size               int
	Key                bool
}

// Probe is ffprobe's output for one file.
type Probe struct {
	Streams []Stream
	// Duration is the format's, -1 when ffprobe gave none.
	Duration time.Duration
	Packets  []Packet
}

// Read reads FILE.ffprobe.
func Read(path string) (*Probe, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	p := &Probe{Duration: -1}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "|")
		kv := map[string]string{}
		for _, f := range fields[1:] {
			if k, v, ok := strings.Cut(f, "="); ok {
				kv[k] = v
			}
		}
		num := func(k string) int64 {
			v, _ := strconv.ParseInt(kv[k], 10, 64)
			return v
		}
		switch fields[0] {
		case "stream":
			s := Stream{Codec: kv["codec_name"], Width: int(num("width")), Height: int(num("height")),
				SampleRate: int(num("sample_rate")), Channels: int(num("channels"))}
			a, b, _ := strings.Cut(kv["time_base"], "/")
			s.Num, _ = strconv.ParseInt(a, 10, 64)
			s.Den, _ = strconv.ParseInt(b, 10, 64)
			p.Streams = append(p.Streams, s)
		case "format":
			if v, err := strconv.ParseFloat(kv["duration"], 64); err == nil {
				p.Duration = time.Duration(v*1e6) * time.Microsecond
			}
		case "packet":
			pk := Packet{
				Stream: int(num("stream_index")), PTS: num("pts"), DTS: num("dts"),
				Duration: num("duration"), Size: int(num("size")),
				Key: strings.HasPrefix(kv["flags"], "K"),
			}
			if kv["duration"] == "N/A" {
				pk.Duration = -1
			}
			p.Packets = append(p.Packets, pk)
		}
	}
	return p, sc.Err()
}

// Time is v in the units of s, rounded toward zero.
func (s Stream) Time(v int64) time.Duration {
	r := new(big.Int).Mul(big.NewInt(v), big.NewInt(s.Num*1e9))
	return time.Duration(r.Quo(r, big.NewInt(s.Den)).Int64())
}

// Near is whether d is v in the units of s, as ffprobe rounds it: less
// than a unit away.
func (s Stream) Near(d time.Duration, v int64) bool {
	return s.close(d, s.Time(v))
}

// close is whether a and b are at most a unit of s apart.
func (s Stream) close(a, b time.Duration) bool {
	unit := s.Time(1) + 1
	return a-b >= -unit && a-b <= unit
}

// ReadAll reads every packet of d.
func ReadAll(t testing.TB, d media.Demuxer) []media.Packet {
	t.Helper()
	var out []media.Packet
	for {
		p, err := d.ReadPacket()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("packet %d: %v", len(out), err)
		}
		out = append(out, p)
	}
}

// Check compares the tracks and the packets of d, from its start, with
// ffprobe's. Packets are compared track by track; with fileOrder also in
// the order they come (ffprobe's MP4 reader orders them by time instead).
func Check(t testing.TB, d media.Demuxer, p *Probe, fileOrder bool) {
	t.Helper()
	tracks := d.Tracks()
	if len(tracks) != len(p.Streams) {
		t.Fatalf("%d tracks, ffprobe sees %d", len(tracks), len(p.Streams))
	}
	for i, s := range p.Streams {
		tr := tracks[i]
		if got := strings.ToLower(tr.Codec.String()); got != s.Codec {
			t.Errorf("track %d: codec %s, ffprobe says %s", i, got, s.Codec)
		}
		if tr.Width != s.Width || tr.Height != s.Height {
			t.Errorf("track %d: %dx%d, ffprobe says %dx%d", i, tr.Width, tr.Height, s.Width, s.Height)
		}
		if tr.SampleRate != s.SampleRate || tr.Channels != s.Channels {
			t.Errorf("track %d: %d Hz %d channels, ffprobe says %d Hz %d channels",
				i, tr.SampleRate, tr.Channels, s.SampleRate, s.Channels)
		}
	}
	index := map[int]int{}
	for i, tr := range tracks {
		index[tr.ID] = i
	}
	got := ReadAll(t, d)
	if len(got) != len(p.Packets) {
		t.Errorf("%d packets, ffprobe sees %d", len(got), len(p.Packets))
	}
	byTrack := make([][]media.Packet, len(tracks))
	for _, g := range got {
		i, ok := index[g.Track]
		if !ok {
			t.Fatalf("a packet of track %d, which is not listed", g.Track)
		}
		byTrack[i] = append(byTrack[i], g)
	}
	want := make([][]Packet, len(tracks))
	for _, w := range p.Packets {
		want[w.Stream] = append(want[w.Stream], w)
	}
	for i := range tracks {
		s := p.Streams[i]
		if len(byTrack[i]) != len(want[i]) {
			t.Errorf("track %d: %d packets, ffprobe sees %d", i, len(byTrack[i]), len(want[i]))
		}
		for j := range min(len(byTrack[i]), len(want[i])) {
			g, w := byTrack[i][j], want[i][j]
			if !s.Near(g.PTS, w.PTS) || !s.Near(g.DTS, w.DTS) || w.Duration >= 0 && !s.Near(g.Duration, w.Duration) ||
				len(g.Data) != w.Size || g.Key != w.Key {
				t.Errorf("track %d packet %d: pts %v dts %v duration %v %d bytes key %v; ffprobe: %v %v %v %d bytes key %v",
					i, j, g.PTS, g.DTS, g.Duration, len(g.Data), g.Key,
					s.Time(w.PTS), s.Time(w.DTS), s.Time(w.Duration), w.Size, w.Key)
			}
		}
	}
	if fileOrder {
		for j := range min(len(got), len(p.Packets)) {
			if index[got[j].Track] != p.Packets[j].Stream {
				t.Errorf("packet %d is of track %d, ffprobe reads one of %d there",
					j, index[got[j].Track], p.Packets[j].Stream)
				break
			}
		}
	}
}

// OneWay is a source that cannot seek: its Seek fails.
func OneWay(r io.Reader) media.Source { return oneWay{r} }

type oneWay struct{ io.Reader }

func (oneWay) Seek(int64, int) (int64, error) { return 0, errors.New("probetest: cannot seek") }

// Allocated is how many bytes f allocates.
func Allocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// Exercise opens data with open, reads its packets, seeks to a few times
// and reads again, as the fuzz tests do: it fails on a panic, on an error
// that is not the container's, and when it allocates far more than the
// input could justify.
func Exercise(t *testing.T, data []byte, open func(media.Source) (media.Demuxer, error), at []time.Duration) {
	t.Helper()
	// An input that takes this long loops: the panic names it.
	wd := time.AfterFunc(10*time.Second, func() { panic(fmt.Sprintf("probetest: an input takes more than 10 s: %x", data)) })
	defer wd.Stop()
	n := Allocated(func() {
		for i, src := range []media.Source{bytes.NewReader(data), OneWay(bytes.NewReader(data)), bytes.NewReader(data)} {
			d, err := open(src)
			if err != nil {
				if !errors.Is(err, media.ErrFormat) && !errors.Is(err, media.ErrNoSeek) && !errors.Is(err, media.ErrUnsupported) {
					t.Fatalf("open: %v", err)
				}
				continue
			}
			if tr := d.Tracks(); i == 2 && len(tr) > 0 {
				media.Select(d, tr[len(tr)-1].ID)
			}
			_ = d.Tags()
			_ = d.Duration()
			read := func() {
				for range 2000 {
					p, err := d.ReadPacket()
					if err != nil {
						if err != io.EOF && !errors.Is(err, media.ErrFormat) && !errors.Is(err, media.ErrNoSeek) && !errors.Is(err, media.ErrUnsupported) {
							t.Fatalf("read: %v", err)
						}
						return
					}
					if len(p.Data) > len(data) {
						t.Fatalf("a packet of %d bytes from %d", len(p.Data), len(data))
					}
				}
			}
			read()
			for _, a := range at {
				if _, err := d.Seek(a); err != nil {
					if !errors.Is(err, media.ErrFormat) && !errors.Is(err, media.ErrNoSeek) {
						t.Fatalf("seek: %v", err)
					}
					continue
				}
				read()
			}
			_ = d.Close()
		}
	})
	if limit := uint64(8<<20 + 400*len(data)); n > limit {
		t.Fatalf("%d bytes allocated for an input of %d", n, len(data))
	}
}

// CheckSeeks seeks d to times around each key frame of the first video
// stream ffprobe lists (or of the first stream) and checks where it lands:
// that key frame, the first packet of the video track it, and every other
// track's first packet the one that holds the time.
func CheckSeeks(t testing.TB, d media.Demuxer, p *Probe) {
	t.Helper()
	tracks := d.Tracks()
	v := 0
	for i, tr := range tracks {
		if tr.Kind == media.KindVideo {
			v = i
			break
		}
	}
	var keys []time.Duration
	for _, pk := range p.Packets {
		if pk.Stream == v && pk.Key {
			keys = append(keys, p.Streams[v].Time(pk.PTS))
		}
	}
	for i, k := range keys {
		for _, at := range []time.Duration{k, k + 30*time.Millisecond} {
			if i+1 < len(keys) && at >= keys[i+1] {
				continue
			}
			got, err := d.Seek(at)
			if err != nil {
				t.Fatalf("seek to %v: %v", at, err)
			}
			if !p.Streams[v].close(got, k) {
				t.Errorf("seek to %v reached %v, want %v", at, got, k)
			}
			k = got
			first := map[int]media.Packet{}
			for _, pk := range ReadAll(t, d) {
				if _, ok := first[pk.Track]; !ok {
					first[pk.Track] = pk
				}
			}
			for j, tr := range tracks {
				pk, ok := first[tr.ID]
				if !ok {
					continue
				}
				if j == v && (!p.Streams[v].close(pk.PTS, k) || !pk.Key) {
					t.Errorf("seek to %v: video from %v (key %v)", at, pk.PTS, pk.Key)
				}
				if j != v && tracks[v].Kind == media.KindVideo && pk.PTS > k {
					t.Errorf("seek to %v: track %d from %v, after %v", at, j, pk.PTS, k)
				}
			}
		}
	}
}

// Counter is a source that counts the bytes read from it.
type Counter struct {
	R io.ReadSeeker
	N int64
}

func (c *Counter) Read(p []byte) (int, error) {
	n, err := c.R.Read(p)
	c.N += int64(n)
	return n, err
}

func (c *Counter) Seek(off int64, whence int) (int64, error) { return c.R.Seek(off, whence) }
