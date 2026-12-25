package device

import (
	"fmt"
	"slices"
	"sync"
)

// What the drivers share.

// Watchers are the functions that Driver.Watch was given. Its zero value is ready.
type Watchers struct {
	mu   sync.Mutex
	all  map[*byte]func()
	stop func()
}

// Watch adds a function, until stop. If nothing follows the cameras yet it calls follow,
// which returns what ends that, for the last stop to call, or nil if nothing does.
func (w *Watchers) Watch(changed func(), follow func() (stop func())) (stop func()) {
	k := new(byte)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.all == nil {
		w.all = map[*byte]func(){}
	}
	w.all[k] = changed
	if w.stop == nil {
		w.stop = follow()
	}
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.all, k)
		if len(w.all) == 0 && w.stop != nil {
			w.stop()
			w.stop = nil
		}
	}
}

// Changed calls them.
func (w *Watchers) Changed() {
	w.mu.Lock()
	var all []func()
	for _, f := range w.all {
		all = append(all, f)
	}
	w.mu.Unlock()
	for _, f := range all {
		f()
	}
}

// Find returns the index of the camera that a Config asks for: the one of its ID, or
// else the first of its side, or else the first.
func Find(list []Info, cfg *Config) (int, error) {
	if cfg.Device != "" {
		i := slices.IndexFunc(list, func(c Info) bool { return c.ID == cfg.Device })
		if i < 0 {
			return 0, fmt.Errorf("%w: %q", ErrNoCamera, cfg.Device)
		}
		return i, nil
	}
	if len(list) == 0 {
		return 0, ErrNoCamera
	}
	if cfg.Side == AnySide {
		return 0, nil
	}
	return max(0, slices.IndexFunc(list, func(c Info) bool { return c.Side == cfg.Side })), nil
}

// MaxBad is how many pictures that cannot be read come one after another before a
// stream fails with Unreadable. The first ones of many cameras cannot.
const MaxBad = 100

// Unreadable is the error of a camera, by its name, whose pictures cannot be read.
func Unreadable(name string, why error) error {
	return fmt.Errorf("%w: the pictures of %s cannot be read: %w", ErrUnsupported, name, why)
}
