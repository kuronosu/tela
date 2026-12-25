package container_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/container/internal/probetest"
	"github.com/kuronosu/tela/internal/video/container/ivf"
	"github.com/kuronosu/tela/internal/video/media"
)

var files = []struct {
	path   string
	format container.Format
}{
	{"matroska/testdata/vp9-opus.webm", container.Matroska},
	{"matroska/testdata/vp8.webm", container.Matroska},
	{"matroska/testdata/vp8-vorbis-nocues.mkv", container.Matroska},
	{"mp4/testdata/av1-opus.mp4", container.MP4},
	{"mp4/testdata/vp9-opus-frag.mp4", container.MP4},
	{"ivf/testdata/av1.ivf", container.IVF},
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestOpen opens each file by its content, from a source that can seek
// and from one that cannot, and from the middle of a larger source.
func TestOpen(t *testing.T) {
	for _, f := range files {
		b := read(t, f.path)
		if got := container.Sniff(b[:12]); got != f.format {
			t.Errorf("%s: sniffed as %v", f.path, got)
		}
		want := len(probetest.ReadAll(t, mustOpen(t, bytes.NewReader(b))))
		if want == 0 {
			t.Fatalf("%s: no packet", f.path)
		}
		d, err := container.Open(probetest.OneWay(bytes.NewReader(b)))
		switch {
		case f.path == "mp4/testdata/av1-opus.mp4":
			// ffmpeg writes the movie box after the media unless asked not to.
			if !errors.Is(err, media.ErrNoSeek) {
				t.Errorf("%s from a source that cannot seek: %v", f.path, err)
			}
		case err != nil:
			t.Errorf("%s from a source that cannot seek: %v", f.path, err)
		default:
			if n := len(probetest.ReadAll(t, d)); n != want {
				t.Errorf("%s from a source that cannot seek: %d packets, want %d", f.path, n, want)
			}
		}
		// A source that starts in the middle of a larger one.
		r := bytes.NewReader(append(bytes.Repeat([]byte{0xee}, 100), b...))
		if _, err := r.Seek(100, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		d = mustOpen(t, r)
		if n := len(probetest.ReadAll(t, d)); n != want {
			t.Errorf("%s at an offset: %d packets, want %d", f.path, n, want)
		}
		if _, err := d.Seek(0); err != nil {
			t.Errorf("%s at an offset: seek: %v", f.path, err)
		}
		if n := len(probetest.ReadAll(t, d)); n != want {
			t.Errorf("%s at an offset, after a seek: %d packets, want %d", f.path, n, want)
		}
	}
	for _, b := range [][]byte{nil, []byte("RIFF\x00\x00\x00\x00WAVEfmt "), []byte("OggS"), bytes.Repeat([]byte{0}, 100)} {
		if _, err := container.Open(bytes.NewReader(b)); !errors.Is(err, media.ErrFormat) {
			t.Errorf("%q: %v", b, err)
		}
	}
}

func mustOpen(t *testing.T, src media.Source) media.Demuxer {
	t.Helper()
	d, err := container.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestKeyFrames checks that the bitstream's key frames that IVF reads are
// those that the other containers flag.
func TestKeyFrames(t *testing.T) {
	for _, path := range []string{"matroska/testdata/vp9-opus.webm", "matroska/testdata/vp8.webm", "mp4/testdata/av1-opus.mp4"} {
		d := mustOpen(t, bytes.NewReader(read(t, path)))
		codec := map[int]media.Codec{}
		for _, tr := range d.Tracks() {
			if tr.Kind == media.KindVideo {
				codec[tr.ID] = tr.Codec
			}
		}
		keys := 0
		for _, p := range probetest.ReadAll(t, d) {
			c, ok := codec[p.Track]
			if !ok {
				continue
			}
			if got := ivf.IsKey(c, p.Data); got != p.Key {
				t.Errorf("%s: a frame at %v: key %v, the container says %v", path, p.PTS, got, p.Key)
			}
			if p.Key {
				keys++
			}
		}
		if keys < 2 {
			t.Errorf("%s: %d key frames", path, keys)
		}
	}
}

// Run this one and those of the containers with -fuzzminimizetime 2s: the fuzzer stalls
// while it makes a large input smaller.
func FuzzOpen(f *testing.F) {
	for _, file := range files {
		if b, err := os.ReadFile(file.path); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		probetest.Exercise(t, data, container.Open, []time.Duration{time.Second, 0})
	})
}
