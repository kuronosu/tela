//go:build darwin || linux

package coreaudio

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
	"time"
)

func layout(tag, bitmap uint32, labels ...uint32) []byte {
	b := binary.NativeEndian.AppendUint32(nil, tag)
	b = binary.NativeEndian.AppendUint32(b, bitmap)
	b = binary.NativeEndian.AppendUint32(b, uint32(len(labels)))
	for _, l := range labels {
		b = binary.NativeEndian.AppendUint32(b, l)
		b = append(b, make([]byte, 16)...)
	}
	return b
}

func TestParseLayout(t *testing.T) {
	for _, c := range []struct {
		name string
		b    []byte
		want []uint32
	}{
		{"nothing", nil, nil},
		{"descriptions", layout(0, 0, 1, 2, 3, 4, 33, 34), []uint32{1, 2, 3, 4, 33, 34}},
		{"cut", layout(0, 0, 1, 2, 3)[:60], []uint32{1, 2}},
		{"bitmap", layout(1<<16, 0x3F), []uint32{1, 2, 3, 4, 5, 6}},
		{"stereo", layout(101<<16|2, 0), []uint32{1, 2}},
		{"5.1", layout(121<<16|6, 0), []uint32{1, 2, 3, 4, 5, 6}},
		{"another tag", layout(200<<16|2, 0), nil},
	} {
		if got := parseLayout(c.b); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	for tag, labels := range layoutSpeakers {
		if int(tag&0xFFFF) != len(labels) { // AudioChannelLayoutTag_GetNumberOfChannels
			t.Errorf("tag %d<<16|%d has %d labels", tag>>16, tag&0xFFFF, len(labels))
		}
	}
	for n, labels := range streamSpeakers {
		if labels != nil && len(labels) != n {
			t.Errorf("%d labels for %d channels", len(labels), n)
		}
	}
}

func TestCountChannels(t *testing.T) {
	list := func(channels ...uint32) []byte {
		b := binary.NativeEndian.AppendUint64(nil, uint64(len(channels)))
		for _, c := range channels {
			b = binary.NativeEndian.AppendUint64(b, uint64(c))
			b = binary.NativeEndian.AppendUint64(b, 0)
		}
		return b
	}
	for _, c := range []struct {
		b    []byte
		want int
	}{{nil, 0}, {list(), 0}, {list(2), 2}, {list(2, 1, 6), 9}, {list(2, 2)[:24], 2}} {
		if got := countChannels(c.b); got != c.want {
			t.Errorf("%v: %d, want %d", c.b, got, c.want)
		}
	}
}

func TestOutputRoutes(t *testing.T) {
	two := hardware{channels: 2, stereo: [2]int{0, 1}}
	one := hardware{channels: 1, stereo: [2]int{0, 1}}
	interfaceOf8 := hardware{channels: 8, stereo: [2]int{2, 3}}
	surround := hardware{channels: 6, stereo: [2]int{0, 1}, speakers: []uint32{1, 2, 3, 4, 5, 6}}
	film := hardware{channels: 6, stereo: [2]int{0, 1}, speakers: []uint32{1, 3, 2, 5, 6, 4}}
	full := hardware{channels: 8, stereo: [2]int{0, 1}, speakers: []uint32{1, 2, 3, 4, 5, 6, 33, 34}}
	const none = -1
	for _, c := range []struct {
		name     string
		channels int
		h        hardware
		routes   []int32
		in, out  []float32 // a frame, and it mixed; nil if it is not
	}{
		{"mono on stereo", 1, two, []int32{0, 0}, nil, nil},
		{"mono on mono", 1, one, []int32{0}, nil, nil},
		{"stereo on stereo", 2, two, []int32{0, 1}, nil, nil},
		{"stereo on mono", 2, one, []int32{0}, []float32{1, 0.5}, []float32{0.75, 0}},
		{"stereo on an interface", 2, interfaceOf8, []int32{none, none, 0, 1, none, none, none, none}, nil, nil},
		{"mono on an interface", 1, interfaceOf8, []int32{none, none, 0, 0, none, none, none, none}, nil, nil},
		{"5.1 on 5.1", 6, surround, []int32{0, 1, 2, 3, 4, 5}, nil, nil},
		{"5.1 on film order", 6, film, []int32{0, 2, 1, 4, 5, 3}, nil, nil},
		{"5.1 on stereo", 6, two, []int32{0, 1}, []float32{1, 2, 10, 99, 100, 200}, []float32{1 + 7.0710678 + 70.710678, 2 + 7.0710678 + 141.42136, 10, 99, 100, 200}},
		{"5.1 on an interface", 6, interfaceOf8, []int32{none, none, 0, 1, none, none, none, none}, []float32{1, 1, 0, 0, 0, 0}, []float32{1, 1, 0, 0, 0, 0}},
		{"quad on 7.1", 4, full, []int32{0, 1, none, none, none, none, 2, 3}, nil, nil},
		{"7.1 on 7.1", 8, full, []int32{0, 1, 2, 3, 6, 7, 4, 5}, nil, nil},
		{"7.1 on 5.1", 8, surround, []int32{0, 1, 2, 3, 6, 7}, []float32{1, 2, 3, 4, 10, 20, 100, 200}, []float32{1 + 7.0710678, 2 + 14.142136, 3, 4, 10, 20, 100, 200}},
		{"6.1 on 5.1", 7, surround, []int32{0, 1, 2, 3, 5, 6}, []float32{1, 2, 3, 4, 10, 100, 200}, []float32{6, 7, 3, 4, 10, 100, 200}},
		{"3 on 5.1", 3, surround, []int32{0, 1, 2, none, none, none}, nil, nil},
	} {
		routes, mix := outputRoutes(c.channels, &c.h)
		if !slices.Equal(routes, c.routes) {
			t.Errorf("%s: the routes are %v, want %v", c.name, routes, c.routes)
		}
		if (mix != nil) != (c.in != nil) {
			t.Errorf("%s: mixed: %v", c.name, mix)
			continue
		}
		if mix != nil {
			b := append(slices.Clone(c.in), c.in...) // two frames
			mix.apply(b)
			for i, v := range b {
				if math.Abs(float64(v-c.out[i%len(c.out)])) > 1e-4 {
					t.Errorf("%s: mixed to %v, want %v", c.name, b, c.out)
					break
				}
			}
		}
	}
	for channels := 1; channels <= 8; channels++ {
		for _, h := range []hardware{one, two, interfaceOf8, surround, film, full, {channels: 3, stereo: [2]int{7, -1}}} {
			routes, _ := outputRoutes(channels, &h)
			for _, r := range routes {
				if r < -1 || int(r) >= channels {
					t.Errorf("%d channels on %d: %v", channels, h.channels, routes)
				}
			}
		}
	}
}

func TestInputRoutes(t *testing.T) {
	for _, c := range []struct {
		channels, device int
		want             []int32
	}{
		{1, 1, []int32{0}}, {2, 1, []int32{0, 0}}, {1, 2, []int32{0}}, {2, 2, []int32{0, 1}}, {3, 2, []int32{0, 1, -1}},
	} {
		if got := inputRoutes(c.channels, &hardware{channels: c.device}); !slices.Equal(got, c.want) {
			t.Errorf("%d channels of %d: %v, want %v", c.channels, c.device, got, c.want)
		}
	}
}

func TestCycleFrames(t *testing.T) {
	const ms = time.Millisecond
	for _, c := range []struct {
		rate     int
		ask      time.Duration
		doubled  int
		min, max uint32
		want     uint32
	}{
		{48000, 0, 0, 15, 4096, 256}, {44100, 0, 0, 15, 4096, 256}, {96000, 0, 0, 15, 4096, 512},
		{16000, 0, 0, 15, 4096, 64}, {48000, 0, 1, 15, 4096, 512}, {48000, 0, 9, 15, 4096, 2048},
		{48000, 0, 0, 512, 4096, 512}, {48000, 0, 0, 15, 128, 128}, {48000, 0, 0, 0, 0, 256},
		{48000, 5 * ms, 0, 15, 4096, 128}, {48000, 50 * ms, 0, 15, 4096, 512}, {48000, 1000 * ms, 0, 15, 4096, 1024},
	} {
		h := hardware{rate: c.rate, bufferMin: c.min, bufferMax: c.max}
		if got := cycleFrames(&h, c.ask, c.doubled); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}
