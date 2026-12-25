package audio

import (
	"fmt"
	"slices"
	"sync"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
)

// Device is a speaker or a microphone of the computer. Its ID is what
// [OutputDevice] and StreamOptions.Device take, the same the next time the app
// runs, to keep in the settings; Name is for people. Input tells a microphone,
// Default the one that is used when none is asked for, and Format is the
// device's own.
type Device = device.Info

// Devices returns the devices there are now, the default ones first. It may
// wait for the system for a moment: in a component, use [UseDevices].
func Devices() ([]Device, error) {
	sys, name, id := running()
	drv, err := sys.Acquire(name, id)
	if err != nil {
		return nil, fmt.Errorf("audio: Devices: %w", refine(err, false))
	}
	defer sys.Release()
	d, err := drv.Devices()
	if err != nil {
		return nil, fmt.Errorf("audio: Devices: %w", refine(err, false))
	}
	return d, nil
}

// UseDevices returns the devices of the computer, and builds the component
// again when one is plugged in or out or another becomes the default. It is
// empty in the first build, before the system answers, and while there is no
// sound in the computer, such as before the sound server of Linux starts.
//
//	for _, d := range audio.UseDevices() {
//	    if !d.Input {
//	        items = append(items, kit.SelectItem[string]{Value: d.ID, Label: d.Name})
//	    }
//	}
func UseDevices() []Device {
	list, setList := tela.UseState[[]Device](nil)
	owner := core.CurrentOwner()
	tela.UseEffect(func() func() {
		sys := systemOf(owner)
		if sys.Silent() {
			return nil
		}
		w := &watcher{sys: sys, owner: owner, set: setList.Set}
		w.worker = sys.Worker(w.work)
		w.worker.Poke()
		return w.end
	}, tela.Once)
	return list
}

// watcher follows the devices for a UseDevices. Its goroutine asks the system,
// which may take a while, when it starts and at each change.
type watcher struct {
	sys    *system.System
	owner  core.Owner
	worker *system.Worker
	set    func([]Device)

	// Of work only.
	drv   device.Driver
	stop  func()
	await func() // ends the wait for a sound server, nil without one
	last  []Device

	mu    sync.Mutex
	ended bool
}

func (w *watcher) end() {
	w.mu.Lock()
	w.ended = true
	w.mu.Unlock()
	w.worker.Poke()
}

func (w *watcher) work() (stay bool) {
	w.mu.Lock()
	ended := w.ended
	w.mu.Unlock()
	if ended {
		w.endAwait()
		if w.stop != nil {
			w.stop()
			w.stop = nil
		}
		if w.drv != nil {
			w.sys.Release()
			w.drv = nil
		}
		return false
	}
	if w.drv == nil {
		drv, err := w.sys.Acquire(w.owner.App())
		if err != nil && w.await == nil && w.sys.Await != nil {
			if w.await = w.sys.Await(w.worker.Poke); w.await != nil {
				drv, err = w.sys.Acquire(w.owner.App()) // it may have come since
			}
		}
		if err != nil {
			return false
		}
		w.endAwait()
		w.drv = drv
		if w.stop, err = drv.Watch(w.worker.Poke); err != nil {
			w.stop = nil // a list that does not change is better than none
		}
	}
	list, err := w.drv.Devices()
	if err == nil && !slices.Equal(list, w.last) {
		w.last = list
		w.set(list)
	}
	return false
}

func (w *watcher) endAwait() {
	if w.await != nil {
		w.await()
		w.await = nil
	}
}
