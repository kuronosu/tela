package webaudio

// The layouts that a browser mixes down for the speakers there are: 1, 2, 4
// (quad) and 6 channels (5.1), in the order of package pcm. It drops the
// channels of the others that the speakers do not have.

// places is the number of channels of the layout that n channels are played
// in.
func places(n int) int {
	switch n {
	case 1, 2, 4:
		return n
	}
	return 6
}

const half = 0.70710678 // of the power, on each of two speakers

// put is where a channel goes, and how loud.
type put struct {
	to   int
	gain float32
}

// moves are the channels of the layouts that change: L R C LFE BL BR.
var moves = map[int][][]put{
	3: {{{0, 1}}, {{1, 1}}, {{2, 1}}},
	5: {{{0, 1}}, {{1, 1}}, {{2, 1}}, {{4, 1}}, {{5, 1}}},
	7: {{{0, 1}}, {{1, 1}}, {{2, 1}}, {{3, 1}}, {{4, half}, {5, half}}, {{4, 1}}, {{5, 1}}},
	8: {{{0, 1}}, {{1, 1}}, {{2, 1}}, {{3, 1}}, {{4, 1}}, {{5, 1}}, {{4, 1}}, {{5, 1}}},
}

// spread writes the interleaved samples of ch channels to dst, one channel of
// the layout after another.
func spread(dst, samples []float32, ch int) {
	n := len(samples) / ch
	m := moves[ch]
	if m == nil {
		for c := range ch {
			d := dst[c*n : (c+1)*n]
			for i := range d {
				d[i] = samples[i*ch+c]
			}
		}
		return
	}
	clear(dst)
	for c, puts := range m {
		for _, p := range puts {
			d := dst[p.to*n : (p.to+1)*n]
			for i := range d {
				d[i] += samples[i*ch+c] * p.gain
			}
		}
	}
}
