package cio

import (
	"bytes"
	"errors"
	"io"
	"math"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

type oneWay struct{ io.Reader }

func (oneWay) Seek(int64, int) (int64, error) { return 0, errors.New("no") }

func TestTime(t *testing.T) {
	for _, c := range []struct {
		v        int64
		num, den uint64
		want     time.Duration
	}{
		{1, 1, 1000, time.Millisecond},
		{-312, 1, 48000, -6500 * time.Microsecond},
		{5187, 1, 10240, 506542968},
		{3, 1000000, 1e9, 3 * time.Millisecond},
		{1, 1, 3, 333333333},
		{-1, 1, 3, -333333333},
		{math.MaxInt64, 1, 1, math.MaxInt64},
		{math.MinInt64 + 1, 1, 1, math.MinInt64},
		{1 << 40, 1 << 40, 1, math.MaxInt64},
		{5, 1, 0, 0},
	} {
		if got := Time(c.v, c.num, c.den); got != c.want {
			t.Errorf("Time(%d, %d, %d) = %d, want %d", c.v, c.num, c.den, got, c.want)
		}
	}
	for _, c := range []struct {
		d        time.Duration
		num, den uint64
		want     int64
	}{
		{time.Millisecond, 1, 1000, 1},
		{time.Millisecond - 1, 1, 1000, 0},
		{-time.Millisecond, 1, 1000, -1},
		{-1, 1, 1000, -1}, // toward minus infinity
		{506542968, 1, 10240, 5186},
		{time.Hour, 1 << 63, 1, 0},
		{math.MaxInt64, 1, 1 << 40, math.MaxInt64},
	} {
		if got := Ticks(c.d, c.num, c.den); got != c.want {
			t.Errorf("Ticks(%d, %d, %d) = %d, want %d", c.d, c.num, c.den, got, c.want)
		}
	}
}

func TestReader(t *testing.T) {
	data := make([]byte, 200<<10)
	for i := range data {
		data[i] = byte(i * 7)
	}
	for _, seekable := range []bool{true, false} {
		var src media.Source = bytes.NewReader(data)
		if !seekable {
			src = oneWay{bytes.NewReader(data)}
		}
		r := NewReader(src)
		if r.Seekable() != seekable || seekable && r.Size() != int64(len(data)) || !seekable && r.Size() != -1 {
			t.Fatalf("seekable %v: size %d", r.Seekable(), r.Size())
		}
		p, err := r.Bytes(10, 100)
		if err != nil || !bytes.Equal(p, data[:10]) {
			t.Fatalf("Bytes: %v", err)
		}
		if err := r.Skip(100 << 10); err != nil {
			t.Fatal(err)
		}
		if r.Pos() != 100<<10+10 {
			t.Errorf("position %d", r.Pos())
		}
		head, err := r.Peek(4)
		if err != nil || !bytes.Equal(head, data[r.Pos():r.Pos()+4]) || r.Pos() != 100<<10+10 {
			t.Errorf("Peek: %v", err)
		}
		big, err := r.Bytes(90<<10, 1<<20)
		if err != nil || !bytes.Equal(big, data[100<<10+10:190<<10+10]) {
			t.Errorf("a long read: %v", err)
		}
		// Past the end: nothing allocated for bytes that are not there.
		pos := r.Pos()
		if _, err := r.Bytes(1<<30, 1<<31); err != io.ErrUnexpectedEOF {
			t.Errorf("past the end: %v", err)
		}
		if _, err := r.Bytes(10, 5); !errors.Is(err, media.ErrFormat) {
			t.Errorf("above the limit: %v", err)
		}
		err = r.SeekTo(5)
		if seekable {
			if err != nil {
				t.Fatal(err)
			}
			b, _ := r.ReadByte()
			if b != data[5] {
				t.Errorf("after a seek back: %d", b)
			}
		} else if !errors.Is(err, media.ErrNoSeek) || seekable && r.Pos() != pos {
			t.Errorf("a seek back: %v", err)
		}
	}
}

func TestFilter(t *testing.T) {
	var f Filter
	f.Reset(100*time.Millisecond, 100*time.Millisecond, 1)
	var q []media.Packet
	in := []media.Packet{
		{Track: 2, PTS: 60 * time.Millisecond, Duration: 20 * time.Millisecond}, // ends before
		{Track: 1, Place: 60 * time.Millisecond, Key: true},                     // a key frame before
		{Track: 2, PTS: 90 * time.Millisecond, Duration: 20 * time.Millisecond}, // holds the time
		{Track: 3, PTS: 70 * time.Millisecond},                                  // held back
		{Track: 3, PTS: 95 * time.Millisecond},                                  // held back instead
		{Track: 1, PTS: 100 * time.Millisecond, Place: 100 * time.Millisecond, Key: true},
		{Track: 3, PTS: 120 * time.Millisecond}, // the held one comes first
		{Track: 1, PTS: 140 * time.Millisecond},
	}
	for _, p := range in {
		q = f.Push(q, p)
	}
	want := []time.Duration{90, 100, 95, 120, 140}
	if len(q) != len(want) {
		t.Fatalf("%d packets", len(q))
	}
	for i, p := range q {
		if p.PTS != want[i]*time.Millisecond {
			t.Errorf("packet %d at %v, want %v ms", i, p.PTS, want[i])
		}
	}
}

// TestFilterStaleHeld: a packet of known duration that ends before the
// time replaces the one of unknown duration held before it, so that the
// held one does not come out later, out of order.
func TestFilterStaleHeld(t *testing.T) {
	var f Filter
	f.Reset(100*time.Millisecond, 100*time.Millisecond, -1)
	var q []media.Packet
	for _, p := range []media.Packet{
		{Track: 2, PTS: 10 * time.Millisecond},                                  // held back
		{Track: 2, PTS: 50 * time.Millisecond, Duration: 20 * time.Millisecond}, // ends before: the held one goes too
		{Track: 2, PTS: 120 * time.Millisecond},
	} {
		q = f.Push(q, p)
	}
	if len(q) != 1 || q[0].PTS != 120*time.Millisecond {
		for _, p := range q {
			t.Logf("passed: %v", p.PTS)
		}
		t.Errorf("%d packets passed, want the one at 120 ms", len(q))
	}
}

// TestFilterSaturatedEnd checks that a packet whose end overflows is not
// taken for one that ends before the seek time.
func TestFilterSaturatedEnd(t *testing.T) {
	var f Filter
	f.Reset(100*time.Millisecond, 100*time.Millisecond, -1)
	q := f.Push(nil, media.Packet{Track: 2, PTS: time.Duration(math.MaxInt64 - 5), Duration: 20 * time.Millisecond})
	if len(q) != 1 {
		t.Errorf("%d packets passed, want the one that ends after the seek time", len(q))
	}
}

func TestIndex(t *testing.T) {
	var x Index
	for i := range MaxIndex + 10 {
		x.Add(int64(i), time.Duration(i))
	}
	if !x.Decimated() || len(x.Pos) > MaxIndex {
		t.Fatalf("%d entries, decimated %v", len(x.Pos), x.Decimated())
	}
	for i, p := range x.Pos {
		if i > 0 && p <= x.Pos[i-1] {
			t.Fatalf("entry %d out of order", i)
		}
	}
	i := x.Last(1000)
	if i < 0 || x.Time[i] > 1000 || x.Time[i] < 998 {
		t.Errorf("Last(1000) = %d", i)
	}
	if x.Last(-1) != -1 {
		t.Error("Last before the first")
	}
}
