package device

import (
	"context"
	"fmt"
	"image"
	"slices"
	"sync"
)

// Fake is the cameras of an app under test. They take a picture when the test
// shows one, and when they are turned on.
type Fake struct {
	mu       sync.Mutex
	devices  []Info
	picture  *image.RGBA
	refuse   error
	granted  bool
	streams  []*fakeStream
	watchers map[*byte]func()
}

// NewFake returns fake cameras: a front one and a back one.
func NewFake() *Fake {
	return &Fake{
		devices:  []Info{{ID: "front", Name: "Front camera", Side: Front}, {ID: "back", Name: "Back camera", Side: Back}},
		picture:  gray(),
		watchers: map[*byte]func(){},
	}
}

// gray is what the cameras see before the test shows something.
func gray() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for i := range img.Pix {
		img.Pix[i] = 0x80
		if i%4 == 3 {
			img.Pix[i] = 0xff
		}
	}
	return img
}

// SetDevices replaces the cameras. A stream of one that is gone fails.
func (f *Fake) SetDevices(d []Info) {
	f.mu.Lock()
	f.devices = slices.Clone(d)
	var gone []*fakeStream
	for _, s := range f.streams {
		if !slices.ContainsFunc(d, func(i Info) bool { return i.ID == s.info.ID }) {
			gone = append(gone, s)
		}
	}
	f.mu.Unlock()
	for _, s := range gone {
		s.fail(fmt.Errorf("%w: %q was unplugged", ErrNoCamera, s.info.Name))
	}
	f.changed()
}

// List returns the cameras, with the names.
func (f *Fake) List() []Info {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.devices)
}

// Refuse makes Open fail with err, and nil not any more. A refusal of the
// permission takes it from the cameras that are on.
func (f *Fake) Refuse(err error) {
	f.mu.Lock()
	f.refuse = err
	var on []*fakeStream
	if err == ErrPermission {
		f.granted, on = false, slices.Clone(f.streams)
	}
	f.mu.Unlock()
	for _, s := range on {
		s.fail(err)
	}
	f.changed()
}

// Show gives the cameras a picture to see, which is not changed after it.
func (f *Fake) Show(img *image.RGBA) {
	f.mu.Lock()
	f.picture = img
	on := slices.Clone(f.streams)
	f.mu.Unlock()
	for _, s := range on {
		s.cfg.Frame(Frame{RGBA: img})
	}
}

// On returns the cameras whose light is on.
func (f *Fake) On() []Info {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Info
	for _, s := range f.streams {
		out = append(out, s.info)
	}
	return out
}

func (f *Fake) changed() {
	f.mu.Lock()
	var all []func()
	for _, w := range f.watchers {
		all = append(all, w)
	}
	f.mu.Unlock()
	for _, w := range all {
		w()
	}
}

// Devices implements Driver.
func (f *Fake) Devices() ([]Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.devices)
	if !f.granted {
		for i := range out {
			out[i] = Info{}
		}
	}
	return out, nil
}

// Watch implements Driver.
func (f *Fake) Watch(changed func()) (stop func()) {
	k := new(byte)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watchers[k] = changed
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.watchers, k)
	}
}

// Open implements Driver.
func (f *Fake) Open(ctx context.Context, cfg Config) (Stream, error) {
	f.mu.Lock()
	if f.refuse != nil {
		defer f.mu.Unlock()
		return nil, f.refuse
	}
	i := -1
	switch {
	case cfg.Device != "":
		i = slices.IndexFunc(f.devices, func(d Info) bool { return d.ID == cfg.Device })
	case len(f.devices) > 0:
		i = max(0, slices.IndexFunc(f.devices, func(d Info) bool { return d.Side == cfg.Side }))
	}
	if i < 0 {
		defer f.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", ErrNoCamera, cfg.Device)
	}
	if ctx.Err() != nil {
		defer f.mu.Unlock()
		return nil, ctx.Err()
	}
	s := &fakeStream{f: f, cfg: cfg, info: f.devices[i]}
	f.streams = append(f.streams, s)
	first := !f.granted
	f.granted = true
	img := f.picture
	f.mu.Unlock()
	if first {
		f.changed() // the cameras have names now
	}
	cfg.Frame(Frame{RGBA: img})
	return s, nil
}

type fakeStream struct {
	f    *Fake
	cfg  Config
	info Info
}

func (s *fakeStream) Info() Info { return s.info }

// drop takes the stream out, and reports whether it was in.
func (s *fakeStream) drop() bool {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	i := slices.Index(s.f.streams, s)
	if i >= 0 {
		s.f.streams = slices.Delete(s.f.streams, i, i+1)
	}
	return i >= 0
}

func (s *fakeStream) Close() { s.drop() }

func (s *fakeStream) fail(err error) {
	if s.drop() {
		s.cfg.Failed(err)
	}
}
