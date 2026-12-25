//go:build linux

package v4l2

import (
	"bytes"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// fakeSystem is a kernel with cameras of a test.
type fakeSystem struct {
	mu      sync.Mutex
	cams    map[string]*fakeCam
	changed func()
	watches int
	box     string
}

func newFake(cams map[string]*fakeCam) *fakeSystem {
	for _, c := range cams {
		c.cond = sync.NewCond(&c.mu)
	}
	return &fakeSystem{cams: cams}
}

func (s *fakeSystem) nodes() (names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n := range s.cams {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func (s *fakeSystem) cam(node string) *fakeCam {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cams[node]
}

func (s *fakeSystem) identity(node string) (id, index string) {
	if c := s.cam(node); c != nil {
		return c.usb, c.index
	}
	return "", ""
}

func (s *fakeSystem) sandbox() string { return s.box }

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

func (s *fakeSystem) open(node string) (file, error) {
	c := s.cam(node)
	if c == nil {
		return nil, unix.ENOENT
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.errs["open"]; err != nil {
		return nil, err
	}
	c.open++
	return &fakeFile{c: c}, nil
}

// fakeFormat is a format of a camera, with the rates of each of its sizes: "640x480"
// at 30 and 15.
type fakeFormat struct {
	code  string
	sizes []fakeSize
	// The range of a camera that has any size and rate from one to another.
	stepwise *frmSize
	fastest  uint32
}

type fakeSize struct {
	w, h  uint32
	rates []uint32
}

// fakeCam is a node. It checks what the driver asks, in the way of videobuf2.
type fakeCam struct {
	caps, all          uint32 // of the node, and of its device
	card, bus          string
	usb, index         string
	formats            []fakeFormat
	errs               map[string]error // what an operation fails with
	bytesPerLine       uint32
	colorspace, matrix uint32
	quantization       uint32
	slow               chan bool // STREAMON waits for it, if there is one

	mu       sync.Mutex
	cond     *sync.Cond
	open     int
	owner    *fakeFile // the one that set a format; the others get EBUSY until it is closed
	gone     bool
	broken   bool // poll says an error and nothing else does
	on       bool
	starts   int
	stops    int
	set      pixFormat
	interval fract
	mem      [][]byte
	mapped   int
	queued   []uint32
	ready    []buffer
	seen     int // frames that the driver took
}

const cameraCaps = capCapture | capStreaming

// webcam is a camera as those of USB 2 are: large pictures come fast as MJPEG
// only.
func webcam(name string) *fakeCam {
	return &fakeCam{caps: cameraCaps, all: cameraCaps | 0x00800000 | capDeviceCaps, card: name, bus: "usb-0000:00:14.0-7", usb: "usb-046d:094c-SERIAL-00", index: "0",
		formats: []fakeFormat{
			{code: "YUYV", sizes: []fakeSize{{640, 480, []uint32{30, 15, 5}}, {64, 16, []uint32{30}}, {1280, 720, []uint32{10, 5}}, {1920, 1080, []uint32{5}}}},
			{code: "MJPG", sizes: []fakeSize{{640, 480, []uint32{30, 15}}, {1280, 720, []uint32{60, 30, 15}}, {1920, 1080, []uint32{30}}}},
		}}
}

type fakeFile struct {
	c     *fakeCam
	woken bool
	shut  bool
}

func put(b []byte, s string) { copy(b[:len(b)-1], s) }

func (f *fakeFile) ioctl(req uintptr, arg unsafe.Pointer) error {
	c := f.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if f.shut {
		return unix.EBADF
	}
	if c.gone {
		return unix.ENODEV
	}
	name := map[uintptr]string{vidiocSFmt: "S_FMT", vidiocReqBufs: "REQBUFS", vidiocQueryBuf: "QUERYBUF", vidiocQBuf: "QBUF",
		vidiocDQBuf: "DQBUF", vidiocStreamOn: "STREAMON", vidiocSParm: "S_PARM", vidiocEnumFrameSizes: "SIZES", vidiocEnumFrameIntervals: "INTERVALS"}[req]
	if err := c.errs[name]; err != nil {
		if name == "STREAMON" {
			c.starts++
		}
		return err
	}
	switch req {
	case vidiocSFmt, vidiocSParm, vidiocReqBufs, vidiocStreamOn:
		if c.owner == nil {
			c.owner = f
		}
		if c.owner != f {
			return unix.EBUSY
		}
	}
	if req == vidiocStreamOn && c.slow != nil {
		c.mu.Unlock()
		<-c.slow
		c.mu.Lock()
	}
	find := func(code uint32) *fakeFormat {
		for i := range c.formats {
			if fourCC(c.formats[i].code) == code {
				return &c.formats[i]
			}
		}
		return nil
	}
	switch req {
	case vidiocQueryCap:
		q := (*capability)(arg)
		put(q.Card[:], c.card)
		put(q.BusInfo[:], c.bus)
		q.Capabilities, q.DeviceCaps = c.all, c.caps
	case vidiocEnumFmt:
		d := (*fmtDesc)(arg)
		if d.Type != bufCapture || int(d.Index) >= len(c.formats) {
			return unix.EINVAL
		}
		d.PixelFormat = fourCC(c.formats[d.Index].code)
	case vidiocEnumFrameSizes:
		s := (*frmSize)(arg)
		m := find(s.PixelFormat)
		switch {
		case m == nil:
			return unix.EINVAL
		case m.stepwise != nil && s.Index == 0:
			index, code := s.Index, s.PixelFormat
			*s = *m.stepwise
			s.Index, s.PixelFormat, s.Type = index, code, 3
		case int(s.Index) < len(m.sizes):
			s.Type, s.MinWidth, s.MaxWidth = discrete, m.sizes[s.Index].w, m.sizes[s.Index].h
		default:
			return unix.EINVAL
		}
	case vidiocEnumFrameIntervals:
		v := (*frmInterval)(arg)
		m := find(v.PixelFormat)
		if m == nil {
			return unix.EINVAL
		}
		if m.stepwise != nil {
			if v.Index > 0 {
				return unix.EINVAL
			}
			v.Type, v.Min, v.Max = 2, fract{1, m.fastest}, fract{1, 1}
			return nil
		}
		for _, s := range m.sizes {
			if s.w == v.Width && s.h == v.Height && int(v.Index) < len(s.rates) {
				v.Type, v.Min = discrete, fract{1, s.rates[v.Index]}
				return nil
			}
		}
		return unix.EINVAL
	case vidiocSFmt:
		p := &(*format)(arg).Pix
		m := find(p.PixelFormat)
		if m == nil {
			p.PixelFormat = fourCC(c.formats[0].code) // drivers answer what they have
		}
		if p.BytesPerLine = c.bytesPerLine; p.BytesPerLine == 0 && p.PixelFormat != fourCC("MJPG") {
			p.BytesPerLine = 2 * p.Width
		}
		p.SizeImage = max(2*p.Width, p.BytesPerLine) * p.Height
		p.Colorspace, p.YcbcrEnc, p.Quantization = c.colorspace, c.matrix, c.quantization
		c.set = *p
	case vidiocSParm:
		c.interval = (*streamParm)(arg).TimePerFrame
	case vidiocReqBufs:
		r := (*requestBuffers)(arg)
		if r.Memory != memoryMmap || r.Type != bufCapture || c.on {
			return unix.EINVAL
		}
		r.Count = min(r.Count, 3) // it may give fewer
		c.mem = make([][]byte, r.Count)
		for i := range c.mem {
			c.mem[i] = make([]byte, c.set.SizeImage)
		}
	case vidiocQueryBuf:
		b := (*buffer)(arg)
		if int(b.Index) >= len(c.mem) {
			return unix.EINVAL
		}
		b.Length = c.set.SizeImage
		*(*uint32)(unsafe.Pointer(&b.Offset)) = b.Index << 12
	case vidiocQBuf:
		b := (*buffer)(arg)
		if int(b.Index) >= len(c.mem) || slices.Contains(c.queued, b.Index) || b.Type != bufCapture || b.Memory != memoryMmap {
			return unix.EINVAL
		}
		c.queued = append(c.queued, b.Index)
		c.cond.Broadcast()
	case vidiocDQBuf:
		if !c.on {
			return unix.EINVAL
		}
		if len(c.ready) == 0 {
			return unix.EAGAIN
		}
		*(*buffer)(arg) = c.ready[0]
		c.ready = c.ready[1:]
		c.seen++
		c.cond.Broadcast()
	case vidiocStreamOn, vidiocStreamOff:
		if *(*int32)(arg) != bufCapture {
			return unix.EINVAL
		}
		if c.on = req == vidiocStreamOn; c.on {
			c.starts++
		} else {
			c.stops++
			c.queued, c.ready = nil, nil
		}
		c.cond.Broadcast()
	default:
		return unix.ENOTTY
	}
	return nil
}

func (f *fakeFile) mmap(offset int64, length int) ([]byte, error) {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	if err := f.c.errs["mmap"]; err != nil {
		return nil, err
	}
	f.c.mapped++
	return f.c.mem[offset>>12][:length], nil
}

// munmap writes over the memory, which the race detector sees if something reads it.
func (f *fakeFile) munmap(b []byte) error {
	clear(b)
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	f.c.mapped--
	return nil
}

func (f *fakeFile) wait(d time.Duration) (int16, error) {
	c := f.c
	late := false
	defer time.AfterFunc(d, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		late = true
		c.cond.Broadcast()
	}).Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		switch {
		case f.shut:
			return unix.POLLNVAL, nil
		case c.gone:
			return unix.POLLERR | unix.POLLHUP, nil
		case c.broken:
			return unix.POLLERR, nil
		case f.woken:
			f.woken = false
			return 0, nil
		case len(c.ready) > 0:
			return unix.POLLIN, nil
		case late:
			return 0, nil
		}
		c.cond.Wait()
	}
}

func (f *fakeFile) wake() {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	f.woken = true
	f.c.cond.Broadcast()
}

func (f *fakeFile) close() {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	if !f.shut {
		f.shut = true
		f.c.open--
		if f.c.owner == f {
			f.c.owner = nil
		}
	}
	f.c.cond.Broadcast()
}

// shoot gives the driver a frame, once there is a buffer for it. It reports false
// if the camera is off or gone.
func (c *fakeCam) shoot(data []byte, flags uint32) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.queued) == 0 && c.on && !c.gone {
		c.cond.Wait()
	}
	if !c.on || c.gone {
		return false
	}
	i := c.queued[0]
	c.queued = c.queued[1:]
	b := buffer{Index: i, Type: bufCapture, Memory: memoryMmap, Flags: flags}
	b.BytesUsed = uint32(copy(c.mem[i], data))
	c.ready = append(c.ready, b)
	c.cond.Broadcast()
	return true
}

// unplug takes the camera away.
func (c *fakeCam) unplug() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone = true
	c.cond.Broadcast()
}

// free fails the test if the driver has anything of the camera.
func (c *fakeCam) free(t *testing.T) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open != 0 || c.mapped != 0 || c.on && !c.gone {
		t.Errorf("%d files open, %d buffers mapped, on: %v", c.open, c.mapped, c.on)
	}
}

// gray is a picture in YUYV of one lightness, whose colors are 1 and 2.
func gray(w, h int, y byte) []byte { return bytes.Repeat([]byte{y, 1, y, 2}, w*h/2) }

func has(err error, parts ...string) bool {
	for _, p := range parts {
		if err == nil || !strings.Contains(err.Error(), p) {
			return false
		}
	}
	return true
}
