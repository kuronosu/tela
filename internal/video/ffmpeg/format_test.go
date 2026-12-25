package ffmpeg

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container/matroska"
)

// What the process reads is what Tela's own demuxer reads.
func TestMatroska(t *testing.T) {
	private := []byte{0x11, 0x90}
	b := input{codec: "A_AAC", private: private, rate: 48000, channels: 6}.header()
	b = cluster(b, 1e7, true, []byte("a "), []byte("key"))
	b = cluster(b, 1e7+333333, false, []byte("another"))
	d, err := matroska.Open(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if ts := d.Tracks(); len(ts) != 1 || ts[0].SampleRate != 48000 || ts[0].Channels != 6 || !bytes.Equal(ts[0].CodecPrivate, private) {
		t.Fatalf("%+v", ts)
	}
	for _, want := range []struct {
		at   time.Duration
		data string
	}{{time.Second, "a key"}, {time.Second + 33333300, "another"}} {
		p, err := d.ReadPacket()
		if err != nil || p.PTS != want.at || string(p.Data) != want.data {
			t.Errorf("%v %q, %v, want %v", p.PTS, p.Data, err, want)
		}
	}
	if _, err := d.ReadPacket(); err != io.EOF {
		t.Errorf("at the end: %v", err)
	}
}

// tiny.nut is of
//
//	ffmpeg -f lavfi -i testsrc=s=8x6:r=25:d=0.2 -pix_fmt yuv420p -c:v rawvideo \
//	  -enc_time_base 1:10000000 -flags bitexact -fflags bitexact -write_index 0 tiny.nut
func TestNUT(t *testing.T) {
	b, err := os.ReadFile("testdata/tiny.nut")
	if err != nil {
		t.Fatal(err)
	}
	read := func(b []byte) (at []int64, err error) {
		n := newNUT(bytes.NewReader(b))
		for {
			size, pts, head, err := n.next()
			if err != nil {
				return at, err
			}
			if _, err := io.CopyN(io.Discard, n.r, int64(size-len(head))); err != nil {
				return at, unexpected(err)
			}
			if size != 72 {
				return at, errNUT
			}
			at = append(at, pts)
		}
	}
	at, err := read(b)
	if err != io.EOF || len(at) != 5 {
		t.Fatalf("%v, %v", at, err)
	}
	for i, pts := range at {
		if pts != int64(i)*400_000 {
			t.Errorf("the times are %v", at)
			break
		}
	}
	// Cut or damaged it is an error, or something else, and never a panic.
	for i := range b {
		if at, err := read(b[:i]); len(at) == 5 && i < len(b)-1 && !errors.Is(err, io.EOF) || err == nil {
			t.Errorf("cut at %d: %v, %v", i, at, err)
		}
		for _, x := range []byte{0x01, 0x55, 0x80, 0xff} {
			c := bytes.Clone(b)
			c[i] ^= x
			_, _ = read(c)
		}
	}
}
