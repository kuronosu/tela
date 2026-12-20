package codec

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

func TestPTS(t *testing.T) {
	var q PTS
	for i := range 5 {
		q.Push(time.Duration(i)*time.Second, i == 3)
	}
	if got, _ := q.At(1); got != time.Second {
		t.Errorf("At(1) = %v", got)
	}
	if got, flag := q.At(3); got != 3*time.Second || !flag {
		t.Errorf("At(3) = %v, %v", got, flag)
	}
	if got, _ := q.At(3); got != 3*time.Second { // two pictures of one call
		t.Errorf("At(3) again = %v", got)
	}
	q.Reset() // a seek: the counter of the decoder goes on, from 5
	q.Push(10*time.Second, false)
	if got, _ := q.At(5); got != 10*time.Second {
		t.Errorf("after Reset, At(5) = %v", got)
	}
	if got, _ := q.At(99); got != 0 {
		t.Errorf("At(99) = %v, want 0", got)
	}
}

func TestWrap(t *testing.T) {
	lib, unsupported := errors.New("bad"), errors.New("no")
	if err := Wrap("x", lib, unsupported); !errors.Is(err, media.ErrFormat) || errors.Is(err, media.ErrUnsupported) || !errors.Is(err, lib) {
		t.Errorf("format: %v", err)
	}
	if err := Wrap("x", unsupported, unsupported); !errors.Is(err, media.ErrUnsupported) || errors.Is(err, media.ErrFormat) {
		t.Errorf("unsupported: %v", err)
	}
	if Wrap("x", nil, unsupported) != nil {
		t.Error("nil")
	}
}

func TestThreads(t *testing.T) {
	if n := Threads(4); n < 1 || n > 4 {
		t.Errorf("Threads(4) = %d", n)
	}
}
