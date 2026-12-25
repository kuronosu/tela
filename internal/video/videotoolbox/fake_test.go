package videotoolbox

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// fake is a macOS whose sessions decode on goroutines, a packet each, which end in any
// order. It counts who holds what.
type fake struct {
	mu   sync.Mutex
	last ref
	held map[ref]*object
	bad  []string // uses of what nobody holds

	noOpen  int32           // what the next sessions fail with
	fail    map[int]int32   // what the nth packet fails with, once
	always  []byte          // the packet that always fails
	silent  bool            // it never calls out
	forgets map[int]bool    // the packets that it does not call out for
	accept  bool            // a session goes on with another description
	coded   bool            // the pictures come with what the stream leaves out
	stray   uint32          // the pixels of the pictures, if they are not those asked for
	streams []sysdec.Stream // that were described
	opened  int
	packets int

	old        bool                 // it has no decoders to register
	registered int                  // how many times it was asked for them
	parts      map[media.Codec]bool // what the hardware decodes
	sizes      map[int][2]int       // of the pictures of the nth packet, if they are others
	data       [][]byte             // the packets
	// stuck, if there is one, is what the end of a session waits for that forgot a
	// packet, as that of VP9 on Macs with Intel does.
	stuck chan struct{}
	// slow is how long the end of a session takes, in which no other one may be opened.
	slow   time.Duration
	ending int
}

type object struct {
	kind   string
	n      int // how many hold it
	stream sysdec.Stream
	pixels uint32
	id     uintptr
	light  byte
	lost   bool // a session that forgot a packet
}

func (f *fake) register() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registered++
	return !f.old, nil
}

func (f *fake) hardware(c media.Codec) bool { return f.parts[c] }

func (f *fake) add(o *object) ref {
	if f.held == nil {
		f.held = map[ref]*object{}
	}
	f.last++
	o.n = 1
	f.held[f.last] = o
	return f.last
}

func (f *fake) use(r ref, kind string) *object {
	o := f.held[r]
	if o == nil || o.kind != kind {
		f.bad = append(f.bad, fmt.Sprintf("%s %d", kind, r))
		return &object{}
	}
	return o
}

func (f *fake) describe(s sysdec.Stream) (ref, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streams = append(f.streams, s)
	return f.add(&object{kind: "description", stream: s}), nil
}

func (f *fake) open(format ref, pixels uint32, id uintptr) (ref, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.use(format, "description")
	if f.noOpen != 0 {
		return 0, &status{"open", f.noOpen}
	}
	if f.opened++; f.ending > 0 {
		f.bad = append(f.bad, "open while another session ends")
	}
	return f.add(&object{kind: "session", stream: o.stream, pixels: pixels, id: id}), nil
}

func (f *fake) accepts(session, format ref) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.use(session, "session")
	f.use(format, "description")
	return f.accept
}

func (f *fake) decode(session, format ref, n uintptr, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.use(session, "session")
	stream := f.use(format, "description").stream
	f.packets++
	f.data = append(f.data, bytes.Clone(data))
	if size, ok := f.sizes[f.packets]; ok {
		stream.Width, stream.Height = size[0], size[1]
	}
	code := f.fail[f.packets]
	if f.always != nil && bytes.Equal(data, f.always) {
		code = badData
	}
	if f.silent || f.forgets[f.packets] {
		s.lost = true
		return nil
	}
	if code != 0 && f.packets%2 == 0 {
		return &status{"decode", code}
	}
	pixels := s.pixels
	if f.stray != 0 {
		pixels = f.stray
	}
	light := byte(f.packets)
	go func() {
		time.Sleep(time.Duration(n*7%4) * time.Millisecond / 4)
		if code != 0 {
			came(s.id, n, 0, code)
			return
		}
		f.mu.Lock()
		image := f.add(&object{kind: "picture", stream: stream, pixels: pixels, light: light})
		f.mu.Unlock()
		came(s.id, n, image, 0)
		f.release(image)
	}()
	return nil
}

func (f *fake) finish(session ref) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.use(session, "session")
}

func (f *fake) invalidate(session ref) {
	f.mu.Lock()
	lost := f.use(session, "session").lost
	f.ending++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.ending--
		f.mu.Unlock()
	}()
	time.Sleep(f.slow)
	if lost && f.stuck != nil {
		<-f.stuck
	}
}

// read gives a picture whose samples are its number and, in the last row and column that
// are seen, 200.
func (f *fake) read(picture ref, use func(pixels) error) error {
	f.mu.Lock()
	o := f.use(picture, "picture")
	f.mu.Unlock()
	s := o.stream
	p := pixels{format: o.pixels, width: s.Width, height: s.Height}
	if f.coded {
		p.width, p.height = p.width+2, p.height+2
	}
	size := 1
	if o.pixels == video10 || o.pixels == full10 {
		size = 2
	}
	p.stride = [2]int{size*p.width + 32, size*(p.width+1) + 32}
	p.planes[0] = make([]byte, p.stride[0]*p.height)
	p.planes[1] = make([]byte, p.stride[1]*((p.height+1)/2))
	for y := range p.height {
		for x := range p.width {
			v := o.light
			if x == s.Width-1 && y == s.Height-1 {
				v = 200
			}
			if size == 2 {
				p.planes[0][y*p.stride[0]+2*x+1] = v
			} else {
				p.planes[0][y*p.stride[0]+x] = v
			}
		}
	}
	return use(p)
}

func (f *fake) hold(r ref) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o := f.held[r]; o != nil {
		o.n++
	} else {
		f.bad = append(f.bad, fmt.Sprintf("hold %d", r))
	}
}

func (f *fake) release(r ref) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.held[r]
	if o == nil {
		f.bad = append(f.bad, fmt.Sprintf("release %d", r))
		return
	}
	if o.n--; o.n == 0 {
		delete(f.held, r)
	}
}

// isFree waits until the fake has nothing on its way, and then nobody holds anything.
func (f *fake) isFree(t *testing.T) {
	t.Helper()
	left := 0
	for range 500 {
		f.mu.Lock()
		left = len(f.held)
		f.mu.Unlock()
		if left == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for r, o := range f.held {
		t.Errorf("the %s %d is held %d times", o.kind, r, o.n)
	}
	if len(f.bad) > 0 {
		t.Errorf("used and not held: %v", f.bad)
	}
}
