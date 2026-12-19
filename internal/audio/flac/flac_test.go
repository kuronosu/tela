package flac

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// noSeek hides the Seek method of a reader.
type noSeek struct{ io.Reader }

// slowSeek is a seeker that returns at most n bytes per Read.
type slowSeek struct {
	*bytes.Reader
	n int
}

func (s slowSeek) Read(p []byte) (int, error) {
	if len(p) > s.n {
		p = p[:s.n]
	}
	return s.Reader.Read(p)
}

type slowReader struct {
	r io.Reader
	n int
}

func (s slowReader) Read(p []byte) (int, error) {
	if len(p) > s.n {
		p = p[:s.n]
	}
	return s.r.Read(p)
}

type fixture struct {
	name     string
	hash     string
	rate, ch int
	frames   int
}

func fixtures(t testing.TB) []fixture {
	f, err := os.Open(filepath.Join("testdata", "ffmpeg.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []fixture
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) != 5 {
			continue
		}
		rate, _ := strconv.Atoi(p[2])
		ch, _ := strconv.Atoi(p[3])
		fr, _ := strconv.Atoi(p[4])
		out = append(out, fixture{p[0], p[1], rate, ch, fr})
	}
	if len(out) == 0 {
		t.Fatal("no fixtures")
	}
	return out
}

func readFile(t testing.TB, name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decodeAll(t testing.TB, d pcm.Decoder, bufFrames int) []float32 {
	t.Helper()
	ch := d.Format().Channels
	buf := make([]float32, bufFrames*ch)
	var out []float32
	for {
		n, err := d.Read(buf)
		out = append(out, buf[:n*ch]...)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Fatal("Read returned 0 frames and no error")
		}
	}
}

func hashOf(s []float32) string {
	h := sha256.New()
	var b [4]byte
	for _, x := range s {
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(x))
		h.Write(b[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestFixtures(t *testing.T) {
	for _, fx := range fixtures(t) {
		data := readFile(t, fx.name)
		sources := map[string]func() io.Reader{
			"seeker":   func() io.Reader { return bytes.NewReader(data) },
			"stream":   func() io.Reader { return noSeek{bytes.NewReader(data)} },
			"slow":     func() io.Reader { return noSeek{slowReader{bytes.NewReader(data), 7}} },
			"slowseek": func() io.Reader { return slowSeek{bytes.NewReader(data), 11} },
		}
		for sn, mk := range sources {
			for _, bf := range []int{1, 7, 100, 4096, 70000} {
				if bf == 1 && sn != "seeker" && sn != "stream" {
					continue
				}
				d, err := NewDecoder(mk())
				if err != nil {
					t.Fatalf("%s %s: %v", fx.name, sn, err)
				}
				f := d.Format()
				if f.Rate != fx.rate || f.Channels != fx.ch {
					t.Fatalf("%s: format %+v, want %d Hz %d ch", fx.name, f, fx.rate, fx.ch)
				}
				got := decodeAll(t, d, bf)
				if len(got) != fx.frames*fx.ch {
					t.Fatalf("%s %s %d: %d frames, want %d", fx.name, sn, bf, len(got)/fx.ch, fx.frames)
				}
				if h := hashOf(got); h != fx.hash {
					t.Fatalf("%s %s %d: hash %s, want %s", fx.name, sn, bf, h, fx.hash)
				}
				if d.Length() != int64(fx.frames) {
					t.Fatalf("%s: Length %d, want %d", fx.name, d.Length(), fx.frames)
				}
			}
		}
		if err := Verify(bytes.NewReader(data)); err != nil {
			t.Fatalf("%s: Verify: %v", fx.name, err)
		}
	}
}
