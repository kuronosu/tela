package codectest

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// PlaneSize is the size of the plane i of a frame, in samples.
func PlaneSize(f media.Frame, i int) (w, h int) {
	w, h = f.Width, f.Height
	if i > 0 {
		if f.Chroma == media.Chroma420 || f.Chroma == media.Chroma422 {
			w = (w + 1) >> 1
		}
		if f.Chroma == media.Chroma420 || f.Chroma == media.Chroma440 {
			h = (h + 1) >> 1
		}
	}
	return w, h
}

// Write writes the planes of a frame, cropped to their size and one after the
// other, as ffmpeg's rawvideo and the md5 of libvpx do: 8-bit samples as
// bytes, deeper ones as 16 bits, little endian (the layout of the decoders
// on the platforms Tela runs on).
func Write(w io.Writer, f media.Frame) {
	bytes := 1
	if f.BitDepth > 8 {
		bytes = 2
	}
	planes := 3
	if f.Chroma == media.ChromaMono {
		planes = 1
	}
	for i := range planes {
		pw, ph := PlaneSize(f, i)
		for y := range ph {
			w.Write(f.Planes[i][y*f.Stride[i] : y*f.Stride[i]+pw*bytes])
		}
	}
}

// Hash is the md5 of a frame, in hex.
func Hash(f media.Frame) string {
	h := md5.New()
	Write(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

// Decode feeds the packets to a decoder, flushes it, and calls each with the
// frames in the order the decoder gives them; it releases them afterwards.
// It checks what every decoder promises: the presentation times do not go
// back, and each is the time of a packet.
func Decode(t testing.TB, d media.Decoder, pkts []media.Packet, each func(media.Frame)) {
	t.Helper()
	times := map[time.Duration]bool{}
	for _, p := range pkts {
		times[p.PTS] = true
	}
	var last time.Duration
	n := 0
	handle := func(frames []media.Frame) {
		for _, f := range frames {
			if f.PTS < last || !times[f.PTS] {
				t.Errorf("frame %d: PTS %v after %v, and not the time of a packet", n, f.PTS, last)
			}
			last = f.PTS
			each(f)
			f.Done()
			n++
		}
	}
	for i, p := range pkts {
		frames, err := d.Decode(p)
		handle(frames)
		if err != nil {
			t.Fatalf("packet %d: %v", i, err)
		}
	}
	frames, err := d.Flush()
	handle(frames)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
}

// Cache is the directory of the test vectors of a family (os.UserCacheDir()/
// tela/<name>), or "" when it has none.
func Cache(name string) string {
	c, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(c, "tela", name)
}

// Vectors returns the directory of the vectors of a family if it holds the
// files and their .md5 files, or skips the test with the commands that fetch them: the vectors are
// not vendored (as those of internal/audio/opus), they are downloaded from base
// into the user's cache.
func Vectors(t *testing.T, name, base string, files []string) string {
	t.Helper()
	dir := Cache(name)
	missing := dir == ""
	if !missing {
		for _, f := range files {
			for _, name := range []string{f, f + ".md5"} {
				if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
					missing = true
				}
			}
		}
	}
	if missing {
		t.Skipf(`the %s test vectors are not (all) in the user cache. Fetch them with:

	d="${XDG_CACHE_HOME:-$HOME/.cache}/tela/%s"   # os.UserCacheDir()/tela/%s (macOS: ~/Library/Caches)
	mkdir -p "$d" && cd "$d"
	for f in %s; do
		curl -fsSO %s/$f && curl -fsSO %s/$f.md5
	done`, name, name, name, strings.Join(files, " "), base, base)
	}
	return dir
}

// ExpectedHashes reads a .md5 file of the vectors: a line per frame, the hash
// and the name of the frame's file.
func ExpectedHashes(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		if fields := strings.Fields(s.Text()); len(fields) >= 1 {
			out = append(out, fields[0])
		}
	}
	return out, s.Err()
}

// Vector reads the packets of a vector (IVF, or WebM or Matroska) and the
// codec private data of its track.
func Vector(path string) ([]media.Packet, []byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if strings.HasSuffix(path, ".ivf") {
		_, pkts, err := ReadIVF(b)
		return pkts, nil, err
	}
	m, err := ReadMatroska(b)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return m.Packets, m.CodecPrivate, nil
}
