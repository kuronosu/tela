package opus

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// vectorsFetch is the message of the skip: how to get the test vectors of
// RFC 8251. They are not vendored, 70 MB, like the cases of resvg in
// internal/svg.
const vectorsFetch = `the Opus test vectors are not in the user cache. Fetch them with:

	d="${XDG_CACHE_HOME:-$HOME/.cache}/tela/opus-vectors"   # os.UserCacheDir()/tela/opus-vectors (macOS: ~/Library/Caches)
	curl -Lo /tmp/opus-vectors.tar.gz https://www.ietf.org/proceedings/98/slides/materials-98-codec-opus-newvectors-00.tar.gz
	echo "6b26a22f9ba87b2b836906a9bb7afec5f8e54d49553b1200382520ee6fedfa55  /tmp/opus-vectors.tar.gz" | sha256sum -c
	mkdir -p "$d" && tar -xzf /tmp/opus-vectors.tar.gz -C "$d" --strip-components=1

(the directory must contain testvector01.bit and the others)`

// minQuality is the quality that every vector must have. The conformance
// asks for 0.
const minQuality = 95

// TestVectors decodes the test vectors of RFC 8251, in stereo and mixed to
// mono, and compares them with the reference as its opus_compare does. As
// the script of the RFC, it takes either of the two references, with and
// without the phase inversion of the stereo.
func TestVectors(t *testing.T) {
	cache, err := os.UserCacheDir()
	dir := filepath.Join(cache, "tela", "opus-vectors")
	if err == nil {
		_, err = os.Stat(filepath.Join(dir, "testvector01.bit"))
	}
	if err != nil {
		t.Skip(vectorsFetch)
	}
	samples := func(t *testing.T, name string) []int16 {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		s := make([]int16, len(b)/2)
		for i := range s {
			s[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
		}
		return s
	}
	for v := 1; v <= 12; v++ {
		if testing.Short() && v != 1 && v != 2 && v != 5 {
			continue // one of CELT, one of SILK, one of both
		}
		for channels := 1; channels <= 2; channels++ {
			t.Run(fmt.Sprintf("%02d/%d", v, channels), func(t *testing.T) {
				t.Parallel()
				name := fmt.Sprintf("testvector%02d", v)
				bits, err := os.ReadFile(filepath.Join(dir, name+".bit"))
				if err != nil {
					t.Fatal(err)
				}
				var s stream
				head := append([]byte("OpusHead\x01"), byte(channels), 0, 0, 0, 0, 0, 0, 0, 0, 0)
				if _, err := s.Header(0, head); err != nil {
					t.Fatal(err)
				}
				var got []int16
				buf := make([]float32, maxFrames*channels)
				for len(bits) >= 8 { // the length and the final state, then the packet
					n := int(binary.BigEndian.Uint32(bits))
					packet := bits[8 : 8+n]
					bits = bits[8+n:]
					frames, _ := s.Duration(packet, 0)
					dst := buf[:frames*channels]
					s.Decode(dst, packet)
					for _, v := range dst {
						got = append(got, int16(math.RoundToEven(float64(min(max(v*32768, -32768), 32767)))))
					}
				}
				if s.parts[0].dec.panics > 0 {
					t.Error("pion panicked")
				}
				best := math.Inf(-1)
				for _, ref := range []string{name + ".dec", name + "m.dec"} {
					want := samples(t, ref)
					if len(want)/2 != len(got)/channels {
						t.Fatalf("%d frames, %s has %d", len(got)/channels, ref, len(want)/2)
					}
					if best = max(best, compare(want, got, channels)); best >= minQuality {
						break
					}
				}
				t.Logf("the quality is %.1f", best)
				if best < minQuality {
					t.Errorf("want %d or more", minQuality)
				}
			})
		}
	}
}
