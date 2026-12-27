// Package network keeps what a backend knows of the network, for a system that
// tells it later (platform.NetworkDesktop). On a phone it also has the system
// answer the DNS queries of package net.
package network

import "slices"

// State is whether there is a network, and who wants to know. The zero State
// has one: it is online until the system says otherwise. UI thread.
type State struct {
	offline  bool
	watchers []*func(online bool)
}

// Online: see platform.NetworkDesktop.
func (s *State) Online() bool { return !s.offline }

// Watch: see platform.NetworkDesktop's WatchNetwork.
func (s *State) Watch(f func(online bool)) (stop func()) {
	w := &f
	s.watchers = append(s.watchers, w)
	return func() {
		s.watchers = slices.DeleteFunc(s.watchers, func(x *func(bool)) bool { return x == w })
	}
}

// Set has the watchers know, when it is news. Call it from a delivery pass.
func (s *State) Set(online bool) {
	if s.offline == !online {
		return
	}
	s.offline = !online
	for _, w := range slices.Clone(s.watchers) {
		if slices.Contains(s.watchers, w) { // another one may have stopped it
			(*w)(online)
		}
	}
}
