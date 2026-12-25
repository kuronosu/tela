package videotoolbox

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// gaps sets gaps_in_frame_num_value_allowed_flag in the SPS of a High stream of x264.
func gaps(sps []byte) []byte {
	b := bytes.Clone(sps)
	pos := 8 + 24
	bit := func() int { v := int(b[pos>>3]>>(7-pos&7)) & 1; pos++; return v }
	ue := func() {
		n := 0
		for bit() == 0 {
			n++
		}
		pos += n
	}
	for range 4 { // the id, the chroma and the two depths
		ue()
	}
	pos += 2
	for range 4 { // the frame number, the order and its size, the references
		ue()
	}
	b[pos>>3] |= 1 << (7 - pos&7)
	return b
}

// How to start at a key frame that is no IDR.
func TestDiagnoseOpen(t *testing.T) {
	track, ps := sysdectest.Read(t, "../sysdec/testdata/h264-high.mp4")
	params, err := nal.Parse(track)
	if err != nil {
		t.Fatal(err)
	}
	want := map[time.Duration]string{}
	d, err := Video().New(track)
	if err != nil {
		t.Fatal(err)
	}
	codectest.Decode(t, d, ps, func(f media.Frame) { want[f.PTS] = codectest.Hash(f) })
	d.Close()
	for _, key := range []int{5, 13} {
		for _, first := range []int{0, 1, 2} { // nothing, the IDR, the IDR not to be shown
			for _, gap := range []bool{false, true} {
				for _, drop := range []string{"none", "leading", "leading that no other needs"} {
					s := sysdec.Stream{Params: params, Codec: track.Codec}
					if gap {
						s.Sets = [][]byte{gaps(params.Sets[0]), params.Sets[1]}
					}
					c, err := open(mac{}, s)
					if err != nil {
						t.Logf("key %d, first %d, gaps %v, drop %s: %v", key, first, gap, drop, err)
						continue
					}
					d := c.(*decoder)
					send := func(p media.Packet) {
						d.last++
						d.mu.Lock()
						d.queue = append(d.queue, &packet{n: d.last, at: int64(p.PTS), params: s.Params})
						d.owed[d.last] = true
						d.mu.Unlock()
						if err := d.sys.decode(d.session, d.format, d.last, p.Data); err != nil {
							d.done(d.last, 0, err)
						}
					}
					if first > 0 {
						p := ps[0]
						p.PTS = -time.Second
						send(p)
					}
					for _, p := range ps[key:] {
						if p.PTS < ps[key].PTS {
							needed := false
							nal.Each(p.Data, 4, func(u []byte) bool {
								needed = needed || u[0]&31 == 1 && u[0]>>5 != 0
								return true
							})
							if drop == "leading" || drop != "none" && !needed {
								continue
							}
						}
						send(p)
						if first == 2 { // one at a time
							d.sys.finish(d.session)
						}
					}
					d.sys.finish(d.session)
					time.Sleep(20 * time.Millisecond)
					var out []string
					bad := 0
					d.mu.Lock()
					for _, p := range d.queue {
						at := time.Duration(p.at)
						what := "no picture"
						var st *status
						switch {
						case errors.As(p.err, &st):
							what = fmt.Sprint(st.code)
						case p.image != 0:
							f, err := d.copy(p)
							if err != nil {
								what = err.Error()
							} else if at < 0 || codectest.Hash(f.Frame) == want[at] {
								what = ""
							} else {
								what = "other"
							}
						}
						if what != "" {
							out = append(out, fmt.Sprintf("%v %s", at, what))
							if at >= ps[key].PTS {
								bad++
							}
						}
					}
					d.mu.Unlock()
					t.Logf("key %d, first %d, gaps %v, drop %s: %d bad: %s", key, first, gap, drop, bad, strings.Join(out, ", "))
					d.stop()
				}
			}
		}
	}
}

// What the frames are that are others long after the damage.
func TestDiagnoseSeed(t *testing.T) {
	track, all := sysdectest.Read(t, "../sysdec/testdata/h264-interlaced.mp4")
	want := map[string]time.Duration{}
	pics := map[time.Duration][]byte{}
	d, err := Video().New(track)
	if err != nil {
		t.Fatal(err)
	}
	luma := func(f media.Frame) []byte {
		var b []byte
		for y := range f.Height {
			b = append(b, f.Planes[0][y*f.Stride[0]:][:f.Width]...)
		}
		return b
	}
	codectest.Decode(t, d, all, func(f media.Frame) { want[codectest.Hash(f)] = f.PTS; pics[f.PTS] = luma(f) })
	d.Close()
	for _, slow := range []bool{false, true} {
		r := rand.New(rand.NewPCG(7, 1))
		var ps []media.Packet
		for i, p := range all {
			if i > 0 && i < 5 {
				p.Data = bytes.Clone(p.Data)
				from := r.IntN(len(p.Data))
				for j := from; j < min(len(p.Data), from+20); j++ {
					p.Data[j] = byte(r.Uint32())
				}
				t.Logf("packet %d of %d bytes damaged from %d", i, len(p.Data), from)
			}
			ps = append(ps, p)
		}
		for n := range time.Duration(4) {
			for _, p := range all {
				p.PTS += (n + 1) * 10 * time.Second
				ps = append(ps, p)
			}
		}
		d, err := Video().New(track)
		if err != nil {
			t.Fatal(err)
		}
		show := func(frames []media.Frame, err error) {
			if err != nil {
				t.Logf("slow %v: %v", slow, err)
			}
			for _, f := range frames {
				at := f.PTS % (10 * time.Second)
				if was, ok := want[codectest.Hash(f)]; !ok || was != at {
					sum, most, n := 0, 0, 0
					for i, v := range luma(f) {
						if e := max(int(v), int(pics[at][i])) - min(int(v), int(pics[at][i])); e > 0 {
							sum, most, n = sum+e, max(most, e), n+1
						}
					}
					t.Logf("slow %v: %v is that of %v (%v); %d samples off, by %d at most, %.3f on average", slow, f.PTS, was, ok, n, most, float64(sum)/float64(len(pics[at])))
				}
				f.Done()
			}
		}
		for _, p := range ps {
			show(d.Decode(p))
			if slow {
				time.Sleep(20 * time.Millisecond)
			}
		}
		show(d.Flush())
		d.Close()
	}
}
