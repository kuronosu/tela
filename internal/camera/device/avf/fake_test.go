package avf

import (
	"bytes"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

// fakeSystem is a Mac with cameras of a test.
type fakeSystem struct {
	cams     []*fakeCam
	err      error     // of allow
	question chan bool // to the user, open until they answer, if there is one
	followed chan func()
}

func (s *fakeSystem) allow() error {
	if s.question != nil {
		<-s.question
	}
	return s.err
}

func (s *fakeSystem) cameras() (list []camera, err error) {
	for _, c := range s.cams {
		list = append(list, c.camera)
	}
	return list, nil
}

func (s *fakeSystem) follow(changed func()) { s.followed <- changed }

func (s *fakeSystem) open(id string) (source, error) {
	for _, c := range s.cams {
		if c.ID == id {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.errOpen == nil {
				c.open++
				return c, nil
			}
			return nil, c.errOpen
		}
	}
	return nil, device.ErrNoCamera
}

// fakeCam is a camera, and its own source: it is opened once at a time.
type fakeCam struct {
	camera
	list     []format
	errOpen  error
	errStart error
	early    error         // told while it starts, instead of starting
	slow     chan struct{} // stop waits for it, if there is one

	mu     sync.Mutex
	open   int
	starts int
	on     bool
	to     sink
	chosen choice
}

var usual = []rates{{1, 30}}

func webcam(name string) *fakeCam {
	return &fakeCam{camera: camera{Info: device.Info{ID: "id of " + name, Name: name}}, list: []format{
		{twoVuy, 640, 480, usual}, {twoVuy, 64, 16, usual},
		{twoVuy, 1280, 720, []rates{{10, 10}}}, {'d'<<24 | 'm'<<16 | 'b'<<8 | '1', 1280, 720, usual},
	}}
}

func (c *fakeCam) formats() []format { return c.list }

func (c *fakeCam) start(how choice, to sink) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chosen, c.to = how, to
	if c.early != nil {
		to.failed(c.early)
		return errSilent
	}
	if c.errStart == nil {
		c.on = true
		c.starts++
	}
	return c.errStart
}

func (c *fakeCam) stop() {
	if c.slow != nil {
		<-c.slow
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on = false
	c.open--
}

func (c *fakeCam) isOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.on
}

// shoot gives a picture of one color, also when the camera is off: one may be on its way.
func (c *fakeCam) shoot(w, h int, y byte) {
	c.mu.Lock()
	to := c.to
	c.mu.Unlock()
	to.picture(&convert.Picture{Format: convert.UYVY, Width: w, Height: h,
		Planes: [3][]byte{bytes.Repeat([]byte{1, y, 2, y}, w*h/2)}, Stride: [3]int{2 * w}}, nil)
}

func (c *fakeCam) isFree(t *testing.T) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open != 0 || c.on {
		t.Errorf("open %d times, on: %v", c.open, c.on)
	}
}
