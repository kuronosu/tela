package audiotoolbox

import (
	"bytes"
	"io"
	"math"
	"os"
	"testing"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

func TestDiagnose(t *testing.T) {
	aac.SetSystem(Sound)
	defer aac.SetSystem(nil)
	b, err := os.ReadFile("../aac/testdata/he.flac")
	if err != nil {
		t.Fatal(err)
	}
	fd, err := flac.NewDecoder(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var want []float32
	buf := make([]float32, 2*777)
	for {
		n, err := fd.Read(buf)
		want = append(want, buf[:2*n]...)
		if err != nil {
			if err != io.EOF {
				t.Fatal(err)
			}
			break
		}
	}
	b, _ = os.ReadFile("../aac/testdata/he.m4a")
	c, err := container.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	track := c.Tracks()[0]
	var ps []media.Packet
	for {
		p, err := c.ReadPacket()
		if err != nil {
			break
		}
		ps = append(ps, p)
	}
	t.Logf("%d packets, file's config %x", len(ps), track.CodecPrivate)
	for _, config := range [][]byte{track.CodecPrivate, {0x2b, 0x92, 0x08, 0x00}, {0x13, 0x90, 0x56, 0xe5, 0xa0}} {
		track.CodecPrivate = config
		d, err := aac.New(track)
		if err != nil {
			t.Log(err)
			continue
		}
		var got []float32
		first := true
		take := func(bs []aac.Block, err error) {
			if err != nil {
				t.Log(err)
			}
			for _, b := range bs {
				if first {
					t.Logf("%x: first block at %v, %d samples, %d Hz, %d channels", config, b.At, len(b.Samples), b.Rate, b.Channels)
					first = false
				}
				got = append(got, b.Samples...)
			}
		}
		for _, p := range ps {
			take(d.Decode(p))
		}
		take(d.Flush())
		d.Close()
		rms := func(shift int) float64 {
			sum, n := 0.0, 0
			for i := range want {
				if j := i + 2*shift; j >= 0 && j < len(got) {
					v := float64(got[j] - want[i])
					sum += v * v
					n++
				}
			}
			return math.Sqrt(sum / float64(max(n, 1)))
		}
		best, at := math.Inf(1), 0
		for s := -5000; s <= 5000; s++ {
			if v := rms(s); v < best {
				best, at = v, s
			}
		}
		t.Logf("%x: %d samples, want %d; rms %.4f at 0, best %.4f at %d", config, len(got), len(want), rms(0), best, at)
	}
}
