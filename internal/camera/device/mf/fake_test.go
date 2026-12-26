package mf

import (
	"cmp"
	"slices"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/mfapi"
)

// fakeSystem is a Windows with cameras of a test.
type fakeSystem struct {
	mu      sync.Mutex
	cams    []*fakeCam
	err     error
	changed func()
	watches int
}

func (s *fakeSystem) cameras() (list []device.Info, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.cams {
		list = append(list, c.info)
	}
	return list, s.err
}

func (s *fakeSystem) open(id string) (source, error) {
	s.mu.Lock()
	c := s.cams[slices.IndexFunc(s.cams, func(c *fakeCam) bool { return c.info.ID == id })]
	s.mu.Unlock()
	c.mu.Lock()
	c.asked++
	c.mu.Unlock()
	if c.question != nil {
		<-c.question
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.errs["open"]; err != nil {
		return nil, err
	}
	c.open++
	return &fakeSource{c: c, answers: make(chan answer, 1)}, nil
}

func (s *fakeSystem) watch(changed func()) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = changed
	s.watches++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.changed = nil
		s.watches--
	}
}

// fakeCam is a camera. It checks how the driver uses it.
type fakeCam struct {
	info     device.Info
	list     []convert.Mode
	errs     map[string]error // what an operation fails with
	question chan bool        // to the user, open until they answer, if there is one

	mu      sync.Mutex
	cond    *sync.Cond
	asked   int // times that it was asked for, also those that wait for the user
	open    int
	starts  int
	source  *fakeSource // that is on
	now     layout
	chosen  convert.Mode
	decoded int // rows of the pictures of its decoder, 0 for those of the mode
	held    int // pictures that were not given back
	read    int // pictures that were read
	wrong   []string
}

func webcam(name string) *fakeCam {
	c := &fakeCam{info: device.Info{ID: `\\?\usb#` + name, Name: name}, list: []convert.Mode{
		{Format: convert.YUYV, Width: 640, Height: 480, Rate: 30}, {Format: convert.YUYV, Width: 64, Height: 16, Rate: 30},
		{Format: convert.YUYV, Width: 1280, Height: 720, Rate: 10}, {Format: convert.MJPEG, Width: 1280, Height: 720, Rate: 30},
	}}
	c.cond = sync.NewCond(&c.mu)
	return c
}

// fakeSource is a camera that was opened. Its fields are under the lock of c.
type fakeSource struct {
	c       *fakeCam
	answers chan answer
	asked   bool
	off     bool
	freed   bool
}

// check notes what a driver must not do. c.mu is held.
func (c *fakeCam) check(ok bool, what string) {
	if !ok {
		c.wrong = append(c.wrong, what)
	}
}

func (s *fakeSource) modes() ([]convert.Mode, error) { return s.c.list, s.c.errs["modes"] }

func (s *fakeSource) choose(i int) (layout, error) {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chosen = c.list[i]
	c.now.Format, c.now.Width, c.now.Height = c.chosen.Format, c.chosen.Width, c.chosen.Height
	if c.now.Format == convert.MJPEG || c.now.Format == convert.H264 {
		c.now.Format, c.now.Height = convert.NV12, cmp.Or(c.decoded, c.now.Height)
	}
	return c.now, c.errs["choose"]
}

func (s *fakeSource) layout() (layout, error) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	return s.c.now, s.c.errs["layout"]
}

func (s *fakeSource) ask() error {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	c.check(!s.asked && !s.off, "ask")
	if err := c.errs["ask"]; err != nil {
		return err
	}
	if c.source == nil {
		c.source = s
		c.starts++
	}
	s.asked = true
	if err := c.errs["start"]; err != nil {
		s.answer(answer{err: err})
	}
	c.cond.Broadcast()
	return nil
}

func (s *fakeSource) arrived() <-chan answer { return s.answers }

// answer answers the ask there is. c.mu is held.
func (s *fakeSource) answer(a answer) {
	s.asked = false
	s.answers <- a
}

func (s *fakeSource) shut() {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	s.off = true
	s.c.source = nil
	s.c.cond.Broadcast()
}

func (s *fakeSource) free() {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case a := <-s.answers:
		if a.picture != nil {
			c.held--
		}
	default:
	}
	c.check(s.off && !s.freed && c.held == 0, "free")
	s.freed = true
	c.open--
}

// fakePicture is a picture of a camera.
type fakePicture struct {
	c      *fakeCam
	mem    []byte
	stride int
	err    error
	freed  bool
}

func (p *fakePicture) lock(l *layout) ([]byte, int, error) {
	p.c.mu.Lock()
	defer p.c.mu.Unlock()
	p.c.check(!p.freed, "lock")
	p.c.read++
	stride := p.stride
	if stride == 0 {
		stride = l.stride
	}
	return p.mem, stride, p.err
}

func (p *fakePicture) free() {
	p.c.mu.Lock()
	defer p.c.mu.Unlock()
	p.c.check(!p.freed, "free of a picture")
	p.freed = true
	p.c.held--
}

// tell answers the next ask of the driver, once the camera is on. It reports false if the camera is off.
func (c *fakeCam) tell(a answer) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.starts == 0 || c.source != nil && !c.source.asked {
		c.cond.Wait()
	}
	if c.source == nil {
		return false
	}
	if a.picture != nil {
		c.held++
	}
	c.source.answer(a)
	return true
}

// shoot gives a picture, with rows of stride bytes, 0 for those of the layout.
func (c *fakeCam) shoot(mem []byte, stride int) bool {
	return c.tell(answer{picture: &fakePicture{c: c, mem: mem, stride: stride}})
}

// taken waits until the driver asked again, so has what was given.
func (c *fakeCam) taken() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.source != nil && !c.source.asked {
		c.cond.Wait()
	}
}

// isFree checks that nothing of the camera is held, and that it was used well.
func (c *fakeCam) isFree(t *testing.T) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open != 0 || c.source != nil || c.held != 0 || len(c.wrong) != 0 {
		t.Errorf("open %d times, on: %v, with %d pictures held; what was wrong: %q", c.open, c.source != nil, c.held, c.wrong)
	}
}

// yuyv is a picture of one color.
func yuyv(w, h int, y byte) []byte {
	b := make([]byte, 2*w*h)
	for i := 0; i < len(b); i += 4 {
		copy(b[i:], []byte{y, 1, y, 2})
	}
	return b
}

var errOther error = mfapi.HRESULT(0x8000FFFF) // E_UNEXPECTED
