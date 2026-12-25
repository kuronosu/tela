//go:build darwin && !ios

package audiotoolbox

import (
	"io"
	"math"
	"os"
	"testing"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/video/aac"
)

// The samples are those of ffmpeg's decoder, from the start and after a seek.
func TestSystem(t *testing.T) {
	read := func(name string) *os.File {
		f, err := os.Open("../aac/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	rest := func(r interface{ Read([]float32) (int, error) }) (all []float32) {
		buf := make([]float32, 2*777)
		for {
			n, err := r.Read(buf)
			all = append(all, buf[:2*n]...)
			if err == io.EOF {
				return all
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	ref, err := flac.NewDecoder(read("chirp.flac"))
	if err != nil {
		t.Fatal(err)
	}
	want := rest(ref)
	f, err := aac.OpenFile(read("chirp.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, from := range []int{0, 13000, 0, 1000} {
		if err := f.SeekFrame(int64(from)); err != nil {
			t.Fatal(err)
		}
		got := rest(f)
		if len(got) != len(want)-2*from {
			t.Fatalf("from %d: %d samples, want %d", from, len(got), len(want)-2*from)
		}
		worst := 0.0
		for i, v := range got {
			worst = max(worst, math.Abs(float64(v-want[2*from+i])))
		}
		if worst > 1e-3 {
			t.Errorf("from %d: %v off", from, worst)
		}
	}
}
