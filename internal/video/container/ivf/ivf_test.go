package ivf_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/probetest"
	"github.com/kuronosu/tela/internal/video/container/ivf"
	"github.com/kuronosu/tela/internal/video/media"
)

type frame struct {
	pts  int64
	data []byte
}

// mux writes an IVF file: a time base of num/den seconds.
func mux(fourcc string, w, h int, den, num uint32, count uint32, frames []frame) []byte {
	var b bytes.Buffer
	hdr := make([]byte, 32)
	copy(hdr, "DKIF")
	binary.LittleEndian.PutUint16(hdr[6:], 32)
	copy(hdr[8:], fourcc)
	binary.LittleEndian.PutUint16(hdr[12:], uint16(w))
	binary.LittleEndian.PutUint16(hdr[14:], uint16(h))
	binary.LittleEndian.PutUint32(hdr[16:], den)
	binary.LittleEndian.PutUint32(hdr[20:], num)
	binary.LittleEndian.PutUint32(hdr[24:], count)
	b.Write(hdr)
	for _, f := range frames {
		var fh [12]byte
		binary.LittleEndian.PutUint32(fh[:], uint32(len(f.data)))
		binary.LittleEndian.PutUint64(fh[4:], uint64(f.pts))
		b.Write(fh[:])
		b.Write(f.data)
	}
	return b.Bytes()
}

// vp8 is a VP8 frame of n bytes: a key frame or not (the first bit of its
// tag is the inverse).
func vp8(key bool, n int, fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, max(n, 3))
	b[0] = 1
	if key {
		b[0] = 0
	}
	return b
}

// stream is 30 frames at 30 per second, a key frame every 10.
func stream() []frame {
	var fs []frame
	for i := range 30 {
		fs = append(fs, frame{int64(i), vp8(i%10 == 0, 20+i, byte(i))})
	}
	return fs
}

func open(t *testing.T, b []byte) media.Demuxer {
	t.Helper()
	d, err := ivf.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRead(t *testing.T) {
	d := open(t, mux("VP80", 320, 240, 30, 1, 30, stream()))
	tr := d.Tracks()
	if len(tr) != 1 || tr[0].Codec != media.VP8 || tr[0].Width != 320 || tr[0].Height != 240 || tr[0].Kind != media.KindVideo {
		t.Fatalf("tracks %+v", tr)
	}
	if d.Duration() != time.Second {
		t.Errorf("duration %v", d.Duration())
	}
	ps := probetest.ReadAll(t, d)
	if len(ps) != 30 {
		t.Fatalf("%d packets", len(ps))
	}
	for i, p := range ps {
		want := time.Duration(i) * time.Second / 30
		if p.PTS != want || p.DTS != want || p.Key != (i%10 == 0) || len(p.Data) != 20+i || p.Data[1] != byte(i) || p.Track != ivf.TrackID {
			t.Errorf("packet %d: %v %v key %v %d bytes", i, p.PTS, p.DTS, p.Key, len(p.Data))
		}
	}
}

func TestSeek(t *testing.T) {
	d := open(t, mux("VP80", 32, 32, 30, 1, 0, stream()))
	frameAt := func(i int) time.Duration { return time.Duration(i) * time.Second / 30 }
	for _, c := range []struct {
		at   time.Duration
		want int
	}{
		{frameAt(15), 10}, {frameAt(10), 10}, {frameAt(10) - 1, 0}, {0, 0}, {-time.Second, 0},
		{frameAt(29), 20}, {time.Hour, 20}, {frameAt(25), 20},
	} {
		got, err := d.Seek(c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got != frameAt(c.want) {
			t.Errorf("seek to %v reached %v, want %v", c.at, got, frameAt(c.want))
		}
		p, err := d.ReadPacket()
		if err != nil || p.PTS != frameAt(c.want) || !p.Key {
			t.Errorf("after the seek to %v: %v %v %v", c.at, p.PTS, p.Key, err)
		}
	}
}

func TestOneWay(t *testing.T) {
	d, err := ivf.Open(probetest.OneWay(bytes.NewReader(mux("VP80", 32, 32, 30, 1, 0, stream()))))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(probetest.ReadAll(t, d)); n != 30 {
		t.Errorf("%d packets", n)
	}
	if _, err := d.Seek(0); !errors.Is(err, media.ErrNoSeek) {
		t.Errorf("seek: %v", err)
	}
}

func TestDamaged(t *testing.T) {
	full := mux("VP90", 32, 32, 1000, 1, 0, stream())
	// Cut in the last frame: the frames before it.
	d := open(t, full[:len(full)-5])
	if n := len(probetest.ReadAll(t, d)); n != 29 {
		t.Errorf("a cut file: %d packets", n)
	}
	if _, err := ivf.Open(bytes.NewReader(full[:20])); !errors.Is(err, media.ErrFormat) {
		t.Errorf("a cut header: %v", err)
	}
	bad := bytes.Clone(full)
	copy(bad, "RIFF")
	if _, err := ivf.Open(bytes.NewReader(bad)); !errors.Is(err, media.ErrFormat) {
		t.Errorf("not IVF: %v", err)
	}
	zero := bytes.Clone(full)
	binary.LittleEndian.PutUint32(zero[16:], 0)
	if _, err := ivf.Open(bytes.NewReader(zero)); !errors.Is(err, media.ErrFormat) {
		t.Errorf("a time base of 0: %v", err)
	}
	// A frame that claims 4 GB: an error, and nothing allocated for it.
	huge := bytes.Clone(full)
	binary.LittleEndian.PutUint32(huge[32:], 0xfffffff0)
	d = open(t, huge)
	if _, err := d.ReadPacket(); !errors.Is(err, media.ErrFormat) {
		t.Errorf("a huge frame: %v", err)
	}
	// A frame that claims 60 MB in a small file: the end.
	big := bytes.Clone(full)
	binary.LittleEndian.PutUint32(big[32:], 60<<20)
	if n := probetest.Allocated(func() {
		d := open(t, big)
		if _, err := d.ReadPacket(); err != io.EOF {
			t.Errorf("a frame past the end: %v", err)
		}
	}); n > 1<<20 {
		t.Errorf("%d bytes allocated", n)
	}
}

func TestUnknownCodec(t *testing.T) {
	d := open(t, mux("H264", 32, 32, 30, 1, 0, nil))
	if tr := d.Tracks()[0]; tr.Codec != media.CodecUnknown || tr.CodecName != "H264" {
		t.Errorf("%+v", tr)
	}
}

func TestKey(t *testing.T) {
	// VP9: frame_marker 10, profile 0, show_existing 0, frame_type 0 = key.
	if !ivf.IsKey(media.VP9, []byte{0x82, 0x49, 0x83}) {
		t.Error("a VP9 key frame")
	}
	if ivf.IsKey(media.VP9, []byte{0x86}) { // frame_type 1
		t.Error("a VP9 inter frame")
	}
	if ivf.IsKey(media.VP9, []byte{0x88}) { // show_existing_frame
		t.Error("a VP9 shown frame")
	}
	if !ivf.IsKey(media.VP9, []byte{0xb1, 0x00}) { // profile 3, reserved bit, key
		t.Error("a VP9 profile 3 key frame")
	}
	// AV1: a temporal delimiter, then a frame header: show_existing 0,
	// frame_type 00, show_frame 1.
	td := []byte{0x12, 0x00}
	key := append(td, 0x32, 0x01, 0x10)
	inter := append(td, 0x32, 0x01, 0x30)
	if !ivf.IsKey(media.AV1, key) || ivf.IsKey(media.AV1, inter) {
		t.Error("AV1 frame types")
	}
	// A still picture: reduced_still_picture_header.
	still := append(td, 0x0a, 0x01, 0x18, 0x32, 0x01, 0xff)
	if !ivf.IsKey(media.AV1, still) {
		t.Error("an AV1 still picture")
	}
	for _, c := range []media.Codec{media.VP8, media.VP9, media.AV1, media.Opus} {
		if ivf.IsKey(c, nil) {
			t.Errorf("%v: nothing is a key frame", c)
		}
	}
}

// TestFFprobe compares a file made by
//
//	ffmpeg -f lavfi -i testsrc=size=64x48:rate=10:duration=2 -c:v libaom-av1 -cpu-used 8 -g 5 -b:v 50k av1.ivf
//
// with ffprobe's view of it (testdata/av1.ivf.ffprobe; see package
// probetest for the command).
func TestFFprobe(t *testing.T) {
	b, err := os.ReadFile("testdata/av1.ivf")
	if err != nil {
		t.Fatal(err)
	}
	p, err := probetest.Read("testdata/av1.ivf.ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	// IVF says no duration per frame; ffprobe takes the time base's.
	for i := range p.Packets {
		p.Packets[i].Duration = 0
	}
	d := open(t, b)
	if d.Duration() != p.Duration {
		t.Errorf("duration %v, ffprobe says %v", d.Duration(), p.Duration)
	}
	probetest.Check(t, d, p, true)
	probetest.CheckSeeks(t, d, p)
}

func FuzzOpen(f *testing.F) {
	f.Add(mux("VP80", 32, 32, 30, 1, 30, stream()))
	f.Add(mux("VP90", 32, 32, 30, 1, 0, stream()[:3]))
	if b, err := os.ReadFile("testdata/av1.ivf"); err == nil {
		f.Add(b)
	}
	at := []time.Duration{time.Second, 0, -1, time.Hour}
	f.Fuzz(func(t *testing.T, data []byte) {
		probetest.Exercise(t, data, ivf.Open, at)
	})
}

// TestLargeSeek seeks in 16 MB of frames of 16 KB: the index reads the
// start of each frame, not the frames.
func TestLargeSeek(t *testing.T) {
	var fs []frame
	for i := range 1000 {
		fs = append(fs, frame{int64(i), vp8(i%50 == 0, 16<<10, byte(i))})
	}
	b := mux("VP80", 32, 32, 25, 1, 0, fs)
	c := &probetest.Counter{R: bytes.NewReader(b)}
	d, err := ivf.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.Seek(39 * time.Second)
	if err != nil || got != 38*time.Second {
		t.Fatalf("seek: %v %v", got, err)
	}
	t.Logf("the seek read %d bytes of %d", c.N, len(b))
	if c.N > int64(len(b))/10 {
		t.Errorf("the seek read %d bytes of %d", c.N, len(b))
	}
	if p, err := d.ReadPacket(); err != nil || p.PTS != 38*time.Second || !p.Key {
		t.Errorf("after the seek: %v %v", p.PTS, err)
	}
}
