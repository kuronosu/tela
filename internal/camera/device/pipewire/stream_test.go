//go:build linux

package pipewire

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/media"
)

// on opens the only camera of a server, which links it with f and gives it the first
// picture with first.
func on(t *testing.T, c *cam, link, first func(*app)) (*app, *shots, device.Stream) {
	t.Helper()
	apps := make(chan *app, 1)
	s := newServer(t, map[uint32]*cam{40: c})
	s.link = func(a *app) {
		link(a)
		apps <- a
	}
	got := newShots()
	type opened struct {
		s   device.Stream
		err error
	}
	done := make(chan opened, 1)
	go func() {
		st, err := New(noNodes).Open(context.Background(), got.config())
		done <- opened{st, err}
	}()
	var a *app
	select {
	case a = <-apps:
	case o := <-done:
		t.Fatalf("it opened before the link: %v", o.err)
	case <-time.After(5 * time.Second):
		t.Fatal("no stream")
	}
	first(a)
	o := <-done
	if o.err != nil {
		t.Fatal(o.err)
	}
	t.Cleanup(o.s.Close)
	return a, got, o.s
}

// linked is a link in a format, with buffers.
func linked(format []byte, sizes ...int) func(*app) {
	return func(a *app) {
		a.graph()
		a.format(format)
		a.buffers(4, sizes...)
		a.command(commandStart)
	}
}

func TestStreamFormats(t *testing.T) {
	photo := image.NewYCbCr(image.Rect(0, 0, 16, 8), image.YCbCrSubsampleRatio420)
	fill(photo.Y, 90)
	fill(photo.Cb, 100)
	fill(photo.Cr, 140)
	var file bytes.Buffer
	if err := jpeg.Encode(&file, photo, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		code    uint32
		colors  []uint32
		sizes   []int
		strides []int
		paint   func(parts [][]byte)
		matrix  media.Matrix
		full    bool
		rgb     bool
	}{
		{"NV12", 23, []uint32{formatColorRange, 1, formatColorMatrix, 3}, []int{16*8 + 16*4}, []int{16}, func(p [][]byte) {
			fill(p[0][:16*8], 90)
			fill(p[0][16*8:], 100, 140)
		}, media.MatrixBT709, true, false},
		{"NV12 in two parts, with padding", 23, nil, []int{32 * 8, 32 * 4}, []int{32, 32}, func(p [][]byte) {
			fill(p[0], 90)
			fill(p[1], 100, 140)
		}, media.MatrixBT601, false, false},
		{"I420 in three parts", 2, []uint32{formatColorRange, 2}, []int{16 * 8, 8 * 4, 8 * 4}, []int{16, 16, 16}, func(p [][]byte) {
			fill(p[0], 90)
			fill(p[1], 100)
			fill(p[2], 140)
		}, media.MatrixBT601, false, false},
		{"YUY2", 4, []uint32{formatColorMatrix, 6}, []int{40 * 8}, []int{40}, func(p [][]byte) { fill(p[0], 90, 100, 90, 140) }, media.MatrixBT2020, false, false},
		{"UYVY without a stride", 5, nil, []int{32 * 8}, []int{0}, func(p [][]byte) { fill(p[0], 100, 90, 140, 90) }, media.MatrixBT601, false, false},
		{"RGBx", 7, nil, []int{64 * 8}, []int{64}, func(p [][]byte) { fill(p[0], 10, 20, 30, 0) }, 0, false, true},
		{"BGRA", 12, nil, []int{80 * 8}, []int{80}, func(p [][]byte) { fill(p[0], 30, 20, 10, 7) }, 0, false, true},
		{"MJPG", 0, nil, []int{file.Len()}, []int{0}, func(p [][]byte) { copy(p[0], file.Bytes()) }, media.MatrixBT601, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, got, s := on(t, front(is(paramEnumFormat, c.code, 16, 8)),
				linked(is(paramFormat, c.code, 16, 8, c.colors...), c.sizes...),
				func(a *app) {
					a.started()
					c.paint(a.parts[2])
					a.shoot(2, 0, c.strides...)
				})
			if i := s.Info(); i.ID != "pipewire:cam" || i.Name != "A camera" || i.Side != device.Front {
				t.Errorf("the camera %+v", i)
			}
			if a.props["target.object"] != "77" || a.props["media.role"] != "Camera" || a.props["node.autoconnect"] != "true" {
				t.Errorf("the stream has %v", a.props)
			}
			f := got.next(t)
			if w, h := f.Size(); w != 16 || h != 8 {
				t.Fatalf("a picture of %dx%d", w, h)
			}
			if c.rgb {
				if want := (color.RGBA{10, 20, 30, 255}); f.RGBA == nil || f.RGBA.RGBAAt(0, 0) != want || f.RGBA.RGBAAt(15, 7) != want {
					t.Errorf("%+v", f)
				}
			} else {
				near := func(b []byte, v int) bool {
					return !slices.ContainsFunc(b, func(b byte) bool { return int(b) < v-1 || int(b) > v+1 })
				}
				if !near(f.Planes[0], 90) || !near(f.Planes[1], 100) || !near(f.Planes[2], 140) {
					t.Errorf("the planes %v", f.Planes)
				}
				if f.Matrix != c.matrix || f.FullRange != c.full {
					t.Errorf("the matrix %v, full %v", f.Matrix, f.FullRange)
				}
			}
			f.Done()
		})
	}
}

var small = is(paramFormat, 7, 2, 2)

func shot0(a *app) {
	a.started()
	a.shoot(0, 0, 8)
}

func TestStreamGoesOn(t *testing.T) {
	a, got, s := on(t, front(), linked(small, 16), shot0)
	got.next(t).Done()
	if len(a.offers) != 2 {
		t.Errorf("a camera that says no formats was offered %v", a.offers)
	}

	// A turn without a picture, and one of an inactive node, which does not answer.
	n := got.n.Load()
	if !a.turn() {
		t.Error("a turn without a picture did not end")
	}

	// Another format, while it is on.
	a.command(commandPause)
	waitFor(t, "the node to stop", func() bool { return word(a.act, activationStatus).Load() == statusInactive })
	if got.n.Load() != n {
		t.Error("a picture that is not there was given")
	}
	a.format(nil)
	a.format(is(paramFormat, 8, 4, 4))
	a.buffers(3, 64)
	a.command(commandStart)
	a.started()
	fill(a.parts[1][0], 3, 2, 1, 0)
	copy(a.parts[1][0], []byte{6, 5, 4, 0})
	word(a.regions[1], 32).Store(1) // the sensor is a quarter off
	a.shoot(1, 0, 16)
	f := got.next(t)
	if w, h := f.Size(); w != 4 || h != 4 || f.RGBA.RGBAAt(3, 3) != (color.RGBA{1, 2, 3, 255}) || f.RGBA.RGBAAt(3, 0) != (color.RGBA{4, 5, 6, 255}) {
		t.Errorf("a picture of %dx%d, %v", w, h, f.RGBA)
	}
	f.Done()

	// A number that no buffer has.
	word(a.io, 4).Store(77)
	word(a.io, 0).Store(ioHaveData)
	if !a.turn() {
		t.Error("a turn with a wrong buffer did not end")
	}

	// It leaves while the camera waits for it.
	word(a.lead, activationPending).Store(1)
	word(a.lead, activationStatus).Store(statusNotTriggered)
	word(a.act, activationStatus).Store(statusTriggered)
	s.Close()
	s.Close()
	if !a.woken() {
		t.Error("the camera waits for a node that left")
	}
	if got := word(a.act, activationStatus).Load(); got != statusInactive {
		t.Errorf("the status of the node that left is %d", got)
	}
	select {
	case err := <-got.failed:
		t.Errorf("Close is no failure: %v", err)
	default:
	}
}

// TestUpright undoes what each value says that was done: mirrored, and then turned by
// quarters that are not clockwise.
func TestUpright(t *testing.T) {
	for i, undo := range upright {
		done := orient.Turn{FlipX: i >= 4}
		for range i % 4 {
			done = done.Then(orient.Turn{Swap: true, FlipY: true})
		}
		if got := done.Then(undo); got != (orient.Turn{}) {
			t.Errorf("%d: %v and then %v is %v", i, done, undo, got)
		}
	}
}

func TestStreamEnds(t *testing.T) {
	raise := func(id uint32, e unix.Errno) func(a *app) {
		return func(a *app) {
			if id == none {
				id = a.node
			}
			a.send(idCore, coreError, func(w *builder) {
				w.int(id, 0, uint32(-int32(e)))
				w.string("an error")
			})
		}
	}
	bad := func(args ...uint32) func(a *app) {
		return func(a *app) {
			a.send(a.node, clientNodePortUseBuffers, func(w *builder) { w.int(args...) })
		}
	}
	for _, c := range []struct {
		name string
		do   func(*app)
		want error // nil for any
		says string
	}{
		{"the camera is unplugged", func(a *app) { a.s.remove(40) }, device.ErrNoCamera, "unplugged"},
		{"another program has it", func(a *app) { a.info(40, stateError, "start error: Device or resource busy") }, device.ErrInUse, "busy"},
		{"no permission", raise(none, unix.EACCES), device.ErrPermission, "A camera"},
		{"no target", raise(none, unix.ENOENT), device.ErrNoCamera, "A camera"},
		{"an error of the server", raise(idCore, unix.EPROTO), nil, "an error"},
		{"the server dies", func(a *app) { a.nc.Close() }, nil, "ended"},
		{"the server dies in the middle of a message", func(a *app) {
			_, _ = a.nc.Write(packet(a.node, clientNodeCommand, 0, func(w *builder) { w.string("long") })[:20])
			a.nc.Close()
		}, nil, "ended"},
		{"too many buffers", bad(0, 0, 0, 0, maxBuffers+1), nil, "buffers"},
		{"fewer buffers than it says", bad(0, 0, 0, 0, 2), nil, "cut"},
		{"another format", func(a *app) { a.format(is(paramFormat, 99, 2, 2)) }, device.ErrUnsupported, "format"},
		{"a format without a size", func(a *app) { a.format(is(paramFormat, 7, 0, 2)) }, device.ErrUnsupported, "format"},
		{"pictures that cannot be read", func(a *app) {
			for i := range device.MaxBad {
				a.shoot(i%4, chunkCorrupted, 8)
				waitFor(a.t, "the picture to be read", func() bool { // none is dropped for a newer one
					a.stream.mu.Lock()
					defer a.stream.mu.Unlock()
					return a.stream.shot.b == nil
				})
			}
		}, device.ErrUnsupported, "lost"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, got, s := on(t, front(), linked(small, 16), shot0)
			got.next(t).Done()
			a.stream = s.(*stream)
			c.do(a)
			err := got.end(t)
			if c.want != nil && !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the error %v", err)
			}
			t.Log(err)
			s.Close()
		})
	}
}

// TestStreamBadMemory gives buffers that are not where they say.
func TestStreamBadMemory(t *testing.T) {
	for name, edit := range map[string]func(region, part *[4]uint32){
		"a region of no memory":         func(r, _ *[4]uint32) { r[0] = 999 },
		"a region that is too long":     func(r, _ *[4]uint32) { r[2] = 1 << 20 },
		"a region that is too short":    func(r, _ *[4]uint32) { r[2] = 15 },
		"a region that is not aligned":  func(r, _ *[4]uint32) { r[1], r[2] = 4, 16 },
		"a part of no memory":           func(_, p *[4]uint32) { p[1] = 999 },
		"a part that is too long":       func(_, p *[4]uint32) { p[3] = 0xffffffff },
		"a part that is a pointer":      func(_, p *[4]uint32) { p[0] = 1 },
		"parts that are more than four": func(r, _ *[4]uint32) { r[3] = 5 },
	} {
		t.Run(name, func(t *testing.T) {
			a, got, _ := on(t, front(), linked(small, 16), shot0)
			got.next(t).Done()
			mem, _ := a.share(64)
			region, part := [4]uint32{mem, 0, 32, 1}, [4]uint32{dataMemID, mem, 0, 64}
			edit(&region, &part)
			a.send(a.node, clientNodePortUseBuffers, func(w *builder) {
				w.int(0, 0, 0, 0, 1)
				w.int(region[0], region[1], region[2], 0, region[3])
				for range region[3] {
					w.id(part[0])
					w.int(part[1], 1, part[2], part[3])
				}
			})
			t.Log(got.end(t))
		})
	}
}

func TestOpenFails(t *testing.T) {
	open := func(cfg device.Config, wait time.Duration) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		d := New(noNodes)
		d.silent = 100 * time.Millisecond
		cfg.Frame = func(f device.Frame) { f.Done() }
		cfg.Failed = func(err error) { t.Errorf("one that did not open failed: %v", err) }
		s, err := d.Open(ctx, cfg)
		if err == nil {
			s.Close()
		}
		return err
	}
	s := newServer(t, map[uint32]*cam{})
	if err := open(device.Config{}, 5*time.Second); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("without cameras: %v", err)
	}
	s.add(40, front(is(paramEnumFormat, 99, 640, 480)))
	if err := open(device.Config{}, 5*time.Second); !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("a format that is not read: %v", err)
	}
	if err := open(device.Config{Device: "pipewire:other"}, 5*time.Second); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("another camera: %v", err)
	}
	s.add(40, front())
	var advice device.Advice
	if err := open(device.Config{}, 5*time.Second); !errors.As(err, &advice) || !strings.Contains(err.Error(), "wireplumber") {
		t.Errorf("without a session manager: %v", err)
	}
	s.mu.Lock()
	s.link = linked(small, 16)
	s.mu.Unlock()
	if err := open(device.Config{}, 5*time.Second); !errors.As(err, &advice) || !strings.Contains(err.Error(), "no pictures") {
		t.Errorf("a camera that gives nothing: %v", err)
	}
	if err := open(device.Config{}, 20*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("one that nobody waits for: %v", err)
	}
	s.mu.Lock()
	s.link = func(a *app) { a.nc.Close() }
	s.mu.Unlock()
	if err := open(device.Config{}, 5*time.Second); err == nil || !strings.Contains(err.Error(), "ended") {
		t.Errorf("a server that dies: %v", err)
	}
	waitFor(t, "the apps to leave", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.clients) == 0
	})
}
