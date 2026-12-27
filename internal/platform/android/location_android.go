//go:build android && cgobindings

package android

import "C"

import (
	"strconv"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The position is the LocationManager's (Locate.java), which every Android has,
// and not Google's services, which some lack: since Android 12 it has a provider
// that uses all the others, and it is Google's own where there is one.

// locations are the requests that go on, by number.
var locations struct {
	sync.Mutex
	last int32
	all  map[int32]func(platform.Location, error)
}

// FollowLocation: see platform.Locator. f runs on Android's main thread.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	s := &locations
	s.Lock()
	if s.all == nil {
		s.all = map[int32]func(platform.Location, error){}
	}
	s.last++
	id := s.last
	s.all[id] = f
	s.Unlock()
	how := "0"
	if precise {
		how = "1"
	}
	host.request(request("locate", strconv.Itoa(int(id)), how))
	return func() {
		s.Lock()
		_, on := s.all[id]
		delete(s.all, id)
		s.Unlock()
		if on {
			host.request(request("unlocate", strconv.Itoa(int(id))))
		}
	}
}

// Java_dev_telaui_Shim_located is an answer to the request id.
//
//export Java_dev_telaui_Shim_located
func Java_dev_telaui_Shim_located(env, class unsafe.Pointer, id, how int32, ms int64, has int32,
	latitude, longitude, altitude float64, accuracy, heading, speed float32) {
	l, last, err := located(how, fix{time: ms, has: has, latitude: latitude, longitude: longitude, altitude: altitude,
		accuracy: accuracy, heading: heading, speed: speed})
	s := &locations
	s.Lock()
	f := s.all[id]
	if last {
		delete(s.all, id)
	}
	s.Unlock()
	if f != nil {
		f(l, err)
	}
}
