//go:build linux

package v4l2

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

const (
	// buffers is how many the camera fills in turn: one is read while the others
	// take what comes.
	buffers = 4
	// maxBad is how many pictures that cannot be read come one after another
	// before the stream fails. The first ones of many cameras cannot.
	maxBad = 100
	// silent is how long a camera may give nothing before the stream fails: that of
	// Chromium (v4l2_capture_delegate.cc).
	silent = 10 * time.Second
)

// stream is a camera that is on. A goroutine of its own waits for the frames and
// converts them, and frees the camera at its end.
type stream struct {
	cfg  device.Config
	info device.Info
	file file
	done chan struct{} // closed when the camera is free

	// Of the goroutine.
	picture convert.Picture
	stride  int
	pool    convert.Pool
	bad     int    // the pictures that could not be read since the last that could
	arg     buffer // of the ioctls of each frame

	mu       sync.Mutex
	memory   [][]byte // the kernel's; changed only by the goroutine
	on       bool
	closing  bool
	released bool
}

// start turns the camera on, with the light.
func (s *stream) start() error {
	wish := convert.Wish(s.cfg.Width, s.cfg.Height, s.cfg.Rate)
	w, h, rate := wish.Width, wish.Height, wish.Rate
	m, ok := best(modes(s.file, w, h, rate), w, h, rate)
	if !ok {
		return fmt.Errorf("%w: no format that Tela reads", device.ErrUnsupported)
	}
	f := format{Type: bufCapture, Pix: pixFormat{Width: uint32(m.width), Height: uint32(m.height), PixelFormat: m.code, Field: fieldNone}}
	if err := s.file.ioctl(vidiocSFmt, unsafe.Pointer(&f)); err != nil {
		return err
	}
	// The driver answers what it gives, which may be something else.
	got, ok := formatOf(f.Pix.PixelFormat)
	if !ok || f.Pix.Width == 0 || f.Pix.Height == 0 {
		return fmt.Errorf("%w: it gives %dx%d in the format %#x", device.ErrUnsupported, f.Pix.Width, f.Pix.Height, f.Pix.PixelFormat)
	}
	s.picture = convert.Picture{Format: got, Width: int(f.Pix.Width), Height: int(f.Pix.Height)}
	s.picture.Matrix, s.picture.FullRange = colors(&f.Pix)
	s.stride = int(f.Pix.BytesPerLine)
	p := streamParm{Type: bufCapture, TimePerFrame: m.interval}
	if m.interval.Den == 0 {
		p.TimePerFrame = fract{1000, uint32(1000 * rate)}
	}
	_ = s.file.ioctl(vidiocSParm, unsafe.Pointer(&p)) // some have one rate only

	r := requestBuffers{Count: buffers, Type: bufCapture, Memory: memoryMmap}
	if err := s.file.ioctl(vidiocReqBufs, unsafe.Pointer(&r)); err != nil {
		return err
	}
	if r.Count == 0 {
		return unix.ENOMEM
	}
	for i := range r.Count {
		b := buffer{Index: i, Type: bufCapture, Memory: memoryMmap}
		if err := s.file.ioctl(vidiocQueryBuf, unsafe.Pointer(&b)); err != nil {
			return err
		}
		mem, err := s.file.mmap(b.offset(), int(b.Length))
		if err != nil {
			return err
		}
		s.memory = append(s.memory, mem)
		if err := s.queue(i); err != nil {
			return err
		}
	}
	s.on = true // also when it fails half way
	return s.switchTo(vidiocStreamOn)
}

func (s *stream) switchTo(req uintptr) error {
	kind := int32(bufCapture)
	return s.file.ioctl(req, unsafe.Pointer(&kind))
}

// queue gives a buffer to the camera.
func (s *stream) queue(i uint32) error {
	s.arg = buffer{Index: i, Type: bufCapture, Memory: memoryMmap}
	return s.file.ioctl(vidiocQBuf, unsafe.Pointer(&s.arg))
}

// newest takes the last picture that the camera finished, and gives the older ones
// back unseen. It returns nil if there is none. Those that lost a part count as bad.
func (s *stream) newest() (i uint32, picture []byte, err error) {
	for {
		s.arg = buffer{Type: bufCapture, Memory: memoryMmap}
		if err := s.file.ioctl(vidiocDQBuf, unsafe.Pointer(&s.arg)); err != nil {
			if err == unix.EAGAIN {
				err = nil
			}
			return i, picture, err
		}
		b := s.arg
		if int(b.Index) >= len(s.memory) {
			return 0, nil, fmt.Errorf("the buffer %d of %d", b.Index, len(s.memory))
		}
		drop := b.Index
		if b.Flags&bufFlagError != 0 { // it lost a part on its way
			s.bad++
		} else {
			older := picture != nil
			i, drop = b.Index, i
			mem := s.memory[i]
			picture = mem[:min(int(b.BytesUsed), len(mem))]
			if !older {
				continue
			}
		}
		if err := s.queue(drop); err != nil {
			return 0, nil, err
		}
	}
}

// run gives the pictures until Close, or until the camera fails.
func (s *stream) run() {
	err := s.pump()
	s.release()
	close(s.done)
	// After done, as Failed may call Close.
	if !s.isClosing() {
		s.cfg.Failed(err)
	}
}

func (s *stream) pump() error {
	why := errors.New("parts of them are lost on their way")
	for {
		events, err := s.file.wait(silent)
		if s.isClosing() {
			return nil
		}
		var i uint32
		var data []byte
		if err == nil {
			i, data, err = s.newest()
		}
		if err == nil && data == nil && events&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			err = unix.EIO // it would say so for ever
		}
		if err != nil {
			return s.gone(err)
		}
		if data == nil && events == 0 {
			return device.Advice{Err: fmt.Errorf("camera: %s gives no pictures", s.info.Name), Do: "connect it again, and open it again"}
		}
		if data != nil {
			s.picture.SetPlanes(data, s.stride)
			m, unread := s.pool.Frame(&s.picture)
			if err := s.queue(i); err != nil {
				m.Done()
				return s.gone(err)
			}
			if unread == nil {
				s.bad = 0
				if s.isClosing() {
					m.Done()
					return nil
				}
				s.cfg.Frame(device.Frame{Frame: m})
				continue
			}
			s.bad++
			why = unread
		}
		if s.bad >= maxBad {
			return fmt.Errorf("%w: the pictures of %s cannot be read: %w", device.ErrUnsupported, s.info.Name, why)
		}
	}
}

// gone is the error of a camera that ended by itself. The kernel says ENODEV for
// one that was unplugged, or EIO in the moment before.
func (s *stream) gone(err error) error {
	if errors.Is(err, unix.ENODEV) {
		return fmt.Errorf("%w: %s was unplugged", device.ErrNoCamera, s.info.Name)
	}
	return fmt.Errorf("%w: %s stopped: %w", device.ErrNoCamera, s.info.Name, err)
}

func (s *stream) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

// off turns the camera off, with the light. s.mu is held.
func (s *stream) off() {
	if s.on {
		s.on = false
		_ = s.switchTo(vidiocStreamOff) // one that is gone is off
	}
}

// release frees the camera, which nothing reads any more.
func (s *stream) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off()
	for _, m := range s.memory {
		_ = s.file.munmap(m)
	}
	s.memory = nil
	s.file.close()
	s.released = true
}

// Info implements device.Stream.
func (s *stream) Info() device.Info { return s.info }

// Close implements device.Stream. The light goes out at once; then it waits for
// the picture that is being converted, some milliseconds.
func (s *stream) Close() {
	s.mu.Lock()
	s.closing = true
	if !s.released { // else its descriptor may be another file's now
		s.off()
		s.file.wake()
	}
	s.mu.Unlock()
	<-s.done
}
