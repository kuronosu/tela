package gpu

// The parts of the Metal device (metal.go) that know nothing of Metal.

// Where the shaders find what they read (shaders/metal.sh): Metal numbers the
// buffers and the textures of a function apart, and has no descriptor sets.
const (
	mslInstances = 0 // buffers
	mslSegments  = 1
	mslTaps      = 5
	mslEdges     = 6
	mslTarget    = 7

	mslImage    = 0 // textures: these three are Batch.Image and Batch.Sources
	mslMask     = 1
	mslBackdrop = 2
	mslAtlas    = 3 // one for each atlas
	mslRamps    = 5
	mslTextures = 6
)

// staging is the memory that what the GPU reads or writes crosses in, shared
// by both: buffers cut into blocks from their start on. The buffers of a
// submission are the GPU's until it is done, and then used again.
type staging struct {
	// make makes a buffer, the caller's, and returns its memory; free gives
	// one up.
	make func(n int) (buf uintptr, mem []byte)
	free func(buf uintptr)

	used  []stagingBuffer // by what is not submitted yet; the last is cut on
	spare []stagingBuffer
}

type stagingBuffer struct {
	id  uintptr
	mem []byte
	n   int // the bytes in use
}

const (
	// stagingAlign is what a block starts at a multiple of: more than any
	// buffer a shader reads asks for.
	stagingAlign = 256
	// stagingSize is the size of the smallest buffer, and stagingSpare that
	// of the largest which is kept for later.
	stagingSize  = 256 << 10
	stagingSpare = 4 << 20
)

// block returns n bytes for the submission being made, and where they are in
// which buffer; ok is false when there is no memory.
func (s *staging) block(n int) (buf uintptr, at int, mem []byte, ok bool) {
	if len(s.used) > 0 {
		b := &s.used[len(s.used)-1]
		if at := (b.n + stagingAlign - 1) &^ (stagingAlign - 1); at+n <= len(b.mem) {
			b.n = at + n
			return b.id, at, b.mem[at:b.n:b.n], true
		}
	}
	var b stagingBuffer
	for i := range s.spare {
		if len(s.spare[i].mem) >= n {
			b = s.spare[i]
			s.spare = append(s.spare[:i], s.spare[i+1:]...)
			break
		}
	}
	if b.mem == nil {
		size := stagingSize
		for size < n && size < stagingSpare {
			size *= 2
		}
		if b.id, b.mem = s.make(max(size, n)); b.mem == nil {
			return 0, 0, nil, false
		}
	}
	b.n = n
	s.used = append(s.used, b)
	return b.id, 0, b.mem[:n:n], true
}

// take returns the buffers of the submission being made, and starts another.
func (s *staging) take() []stagingBuffer {
	b := s.used
	s.used = nil
	return b
}

// give brings back the buffers of a submission that is done.
func (s *staging) give(list []stagingBuffer) {
	for _, b := range list {
		if len(b.mem) > stagingSpare {
			s.free(b.id)
		} else {
			s.spare = append(s.spare, b)
		}
	}
}

// drop gives up the buffers that nothing uses.
func (s *staging) drop() {
	for _, b := range s.spare {
		s.free(b.id)
	}
	s.spare = nil
}
