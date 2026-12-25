package videotoolbox

import (
	"os"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

type spy struct {
	mac
	sets bool
	t    *testing.T
	seen *int
}

func (s spy) describe(st sysdec.Stream) (ref, error) {
	if s.sets {
		st.Box = nil
	}
	return s.mac.describe(st)
}

func (s spy) read(p ref, f func(pixels) error) error {
	return s.mac.read(p, func(h pixels) error {
		if *s.seen++; *s.seen <= 2 {
			s.t.Logf("  came %dx%d strides %v format %x", h.width, h.height, h.stride, h.format)
		}
		return f(h)
	})
}

func TestDiagnose(t *testing.T) {
	size := map[string][2]int{"baseline": {130, 74}, "high": {130, 74}, "corner": {124, 70}, "interlaced": {130, 76}}
	for _, name := range []string{"baseline", "high", "corner", "interlaced"} {
		for _, sets := range []bool{false, true} {
			track, ps := sysdectest.Read(t, "../sysdec/testdata/h264-"+name+".mp4")
			want, err := os.ReadFile("testdata/" + name + ".yuv")
			if err != nil {
				t.Fatal(err)
			}
			w, h := size[name][0], size[name][1]
			t.Logf("%s, sets %v: %+v", name, sets, track.Width)
			d, err := driver(spy{t: t, sets: sets, seen: new(int)}).Platform().New(track)
			if err != nil {
				t.Log(err)
				continue
			}
			n := 0
			codectest.Decode(t, d, ps, func(f media.Frame) {
				if n < 3 {
					one := want[n*(w*h*3/2):][:w*h*3/2]
					planes := [][]byte{one[:w*h], one[w*h:][:w*h/4], one[w*h*5/4:]}
					for i, plane := range planes {
						pw, ph := w, h
						if i > 0 {
							pw, ph = w/2, h/2
						}
						at := func(dx, dy int) (mean float64, most int) {
							c := 0
							for y := max(0, -dy); y < min(ph, ph-dy); y++ {
								for x := max(0, -dx); x < min(pw, pw-dx); x++ {
									v := int(f.Planes[i][y*f.Stride[i]+x]) - int(plane[(y+dy)*pw+x+dx])
									v = max(v, -v)
									mean += float64(v)
									most = max(most, v)
									c++
								}
							}
							return mean / float64(c), most
						}
						mean, most := at(0, 0)
						best, bx, by := mean, 0, 0
						for dy := -18; dy <= 18; dy++ {
							for dx := -18; dx <= 18; dx++ {
								if m, _ := at(dx, dy); m < best {
									best, bx, by = m, dx, dy
								}
							}
						}
						t.Logf("  %d plane %d %dx%d: off mean %.3f most %d; best %.3f at %d,%d; got %v want %v", n, i, f.Width, f.Height, mean, most, best, bx, by, f.Planes[i][f.Stride[i]*20+20:][:8], plane[pw*20+20:][:8])
					}
				}
				n++
			})
			d.Close()
		}
	}
	for _, name := range []string{"high", "interlaced"} {
		track, ps := sysdectest.Read(t, "../sysdec/testdata/h264-"+name+".mp4")
		var keys []int
		for i, p := range ps {
			if p.Key {
				keys = append(keys, i)
			}
		}
		t.Logf("%s: keys %v of %d", name, keys, len(ps))
		d, err := driver(mac{}).Platform().New(track)
		if err != nil {
			t.Log(err)
			continue
		}
		for round := range 3 {
			for i, p := range slices.Concat(ps, ps) {
				if (i == 2 || i == 3) && round < 2 {
					continue
				}
				frames, err := d.Decode(p)
				for _, f := range frames {
					f.Done()
				}
				if err != nil {
					t.Logf("  round %d packet %d: %v", round, i, err)
				}
			}
			d.Reset()
		}
		d.Close()
	}
}
