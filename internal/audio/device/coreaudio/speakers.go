//go:build darwin || linux

package coreaudio

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// AudioChannelLabels (CoreAudioBaseTypes.h).
const (
	speakerLeft       = 1
	speakerRight      = 2
	speakerCenter     = 3
	speakerLFE        = 4
	speakerSideLeft   = 5 // LeftSurround
	speakerSideRight  = 6
	speakerBackCenter = 9 // CenterSurround
	speakerBackLeft   = 33
	speakerBackRight  = 34
)

// streamSpeakers are the labels of the channels of a stream (device.Config's
// Format).
var streamSpeakers = [...][]uint32{
	2: {speakerLeft, speakerRight},
	3: {speakerLeft, speakerRight, speakerCenter},
	4: {speakerLeft, speakerRight, speakerBackLeft, speakerBackRight},
	5: {speakerLeft, speakerRight, speakerCenter, speakerBackLeft, speakerBackRight},
	6: {speakerLeft, speakerRight, speakerCenter, speakerLFE, speakerBackLeft, speakerBackRight},
	7: {speakerLeft, speakerRight, speakerCenter, speakerLFE, speakerBackCenter, speakerSideLeft, speakerSideRight},
	8: {speakerLeft, speakerRight, speakerCenter, speakerLFE, speakerBackLeft, speakerBackRight, speakerSideLeft, speakerSideRight},
}

// layoutSpeakers are the labels of the layout tags a device may be set up
// with; the others come with descriptions.
var layoutSpeakers = map[uint32][]uint32{
	101<<16 | 2: {1, 2},                     // Stereo
	102<<16 | 2: {1, 2},                     // StereoHeadphones
	108<<16 | 4: {1, 2, 5, 6},               // Quadraphonic
	113<<16 | 3: {1, 2, 3},                  // MPEG_3_0_A
	117<<16 | 5: {1, 2, 3, 5, 6},            // MPEG_5_0_A
	118<<16 | 5: {1, 2, 5, 6, 3},            // MPEG_5_0_B
	121<<16 | 6: {1, 2, 3, 4, 5, 6},         // MPEG_5_1_A
	122<<16 | 6: {1, 2, 5, 6, 3, 4},         // MPEG_5_1_B
	123<<16 | 6: {1, 3, 2, 5, 6, 4},         // MPEG_5_1_C
	124<<16 | 6: {3, 1, 2, 5, 6, 4},         // MPEG_5_1_D
	125<<16 | 7: {1, 2, 3, 4, 5, 6, 9},      // MPEG_6_1_A
	128<<16 | 8: {1, 2, 3, 4, 5, 6, 33, 34}, // MPEG_7_1_C
	185<<16 | 4: {1, 2, 33, 34},             // WAVE_4_0_B
	186<<16 | 5: {1, 2, 3, 33, 34},          // WAVE_5_0_B
	187<<16 | 6: {1, 2, 3, 4, 33, 34},       // WAVE_5_1_B
	188<<16 | 7: {1, 2, 3, 4, 9, 5, 6},      // WAVE_6_1
	189<<16 | 8: {1, 2, 3, 4, 33, 34, 5, 6}, // WAVE_7_1
}

// countChannels sums the channels of an AudioBufferList: the number of
// AudioBuffers and, from byte 8 and 16 bytes each, mNumberChannels first.
func countChannels(b []byte) (n int) {
	if len(b) < 4 {
		return 0
	}
	for i := range int(binary.NativeEndian.Uint32(b)) {
		at := 8 + 16*i
		if at+4 > len(b) {
			break
		}
		n += int(binary.NativeEndian.Uint32(b[at:]))
	}
	return n
}

// parseLayout returns the labels of an AudioChannelLayout: mChannelLayoutTag,
// mChannelBitmap, mNumberChannelDescriptions and, 20 bytes each,
// AudioChannelDescriptions that start with mChannelLabel.
func parseLayout(b []byte) []uint32 {
	if len(b) < 12 {
		return nil
	}
	u32 := binary.NativeEndian.Uint32
	switch tag := u32(b); tag {
	case 0: // UseChannelDescriptions
		n := min(int(u32(b[8:])), (len(b)-12)/20)
		labels := make([]uint32, n)
		for i := range labels {
			labels[i] = u32(b[12+20*i:])
		}
		return labels
	case 1 << 16: // UseChannelBitmap: bit n is the label n+1, as far as those here go
		var labels []uint32
		for m := u32(b[4:]); m != 0; m &= m - 1 {
			labels = append(labels, uint32(bits.TrailingZeros32(m))+1)
		}
		return labels
	default:
		return layoutSpeakers[tag]
	}
}

// downmix mixes the channels that the device has no speaker for into the
// first two, in place, with the gains of the web's (Web Audio API, "Up-mixing
// and down-mixing").
type downmix struct {
	// The gain of each channel of the stream in the left and the right ones.
	left, right []float32
}

func (m *downmix) equal(o *downmix) bool {
	if m == nil || o == nil {
		return m == o
	}
	return slices.Equal(m.left, o.left) && slices.Equal(m.right, o.right)
}

func (m *downmix) apply(samples []float32) {
	c := len(m.left)
	for ; len(samples) >= c; samples = samples[c:] {
		var l, r float32
		for i, v := range samples[:c] {
			l += v * m.left[i]
			r += v * m.right[i]
		}
		samples[0], samples[1] = l, r
	}
}

// outputRoutes says which channel of the stream each channel of the device
// plays, and what to mix before. CoreAudio on its own plays the first channel
// on the first one, and so on: one channel on the left only, and the center
// of a film nowhere (kAudioConverterChannelMap's documentation).
func outputRoutes(channels int, h *hardware) ([]int32, *downmix) {
	routes := make([]int32, max(h.channels, 1))
	for i := range routes {
		routes[i] = -1
	}
	at := func(i int) int {
		if i < 0 || i >= len(routes) {
			return 0
		}
		return i
	}
	left, right := at(h.stereo[0]), at(h.stereo[1])
	find := func(label uint32) int {
		if len(h.speakers) != len(routes) {
			return -1
		}
		return slices.Index(h.speakers, label)
	}
	if l, r := find(speakerLeft), find(speakerRight); l >= 0 && r >= 0 {
		left, right = l, r
	}
	if channels == 1 {
		routes[left], routes[right] = 0, 0
		return routes, nil
	}
	mono := left == right
	routes[left] = 0
	if !mono {
		routes[right] = 1
	}
	if channels == 2 && !mono {
		return routes, nil
	}
	speakers := streamSpeakers[channels]
	mix := &downmix{left: make([]float32, channels), right: make([]float32, channels)}
	mix.left[0], mix.right[1] = 1, 1
	missing := false
	const half = 0.70710678 // -3 dB
	for i, label := range speakers[2:] {
		i += 2
		to := find(label)
		if other := twin(label); to < 0 && !slices.Contains(speakers, other) {
			to = find(other)
		}
		if to >= 0 && routes[to] < 0 {
			routes[to] = int32(i)
			continue
		}
		missing = true
		switch label {
		case speakerCenter:
			mix.left[i], mix.right[i] = half, half
		case speakerBackCenter:
			mix.left[i], mix.right[i] = 0.5, 0.5
		case speakerSideLeft, speakerBackLeft:
			mix.left[i] = half
		case speakerSideRight, speakerBackRight:
			mix.right[i] = half
		}
	}
	if mono {
		for i := range mix.left {
			mix.left[i] = (mix.left[i] + mix.right[i]) / 2
			mix.right[i] = 0
		}
	} else if !missing {
		mix = nil
	}
	return routes, mix
}

// twin is the other pair of surround speakers: a layout with one pair calls
// them sides or backs.
func twin(label uint32) uint32 {
	switch label {
	case speakerBackLeft:
		return speakerSideLeft
	case speakerBackRight:
		return speakerSideRight
	case speakerSideLeft:
		return speakerBackLeft
	case speakerSideRight:
		return speakerBackRight
	}
	return 0
}

// inputRoutes says which channel of the device each channel of the stream
// gets: one microphone goes to all.
func inputRoutes(channels int, h *hardware) []int32 {
	routes := make([]int32, channels)
	for i := range routes {
		switch {
		case h.channels <= 1:
			routes[i] = 0
		case i < h.channels:
			routes[i] = int32(i)
		default:
			routes[i] = -1
		}
	}
	return routes
}
